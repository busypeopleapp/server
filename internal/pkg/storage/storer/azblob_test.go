package storer_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

const (
	testAzureAccount   = "devstoreaccount1"
	testAzureContainer = "test-container"
	// testAzureKey is Azurite's well-known devstoreaccount1 key.
	testAzureKey = "Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsu" +
		"Fq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw=="
)

// fakeAzureBlob is an in-process stand-in for the Blob service, path-style
// like Azurite: `/<account>/<container>/<blob>`. It handles Put Blob, Put
// Block, Put Block List, Get Blob, Get Blob Properties and Delete Blob,
// answering 404 BlobNotFound for a missing blob. It does not check the
// shared key signatures.
type fakeAzureBlob struct {
	mu    sync.Mutex
	blobs map[string][]byte
	// staged holds the uncommitted blocks, by blob then block id.
	staged map[string]map[string][]byte
	// singlePuts and blockLists count the Put Blob and Put Block List calls.
	singlePuts int
	blockLists int
}

func newFakeAzureBlob(t *testing.T) (*httptest.Server, *fakeAzureBlob) {
	t.Helper()
	f := &fakeAzureBlob{blobs: map[string][]byte{}, staged: map[string]map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(srv.Close)
	return srv, f
}

func (f *fakeAzureBlob) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) < 3 || parts[0] != testAzureAccount || parts[1] != testAzureContainer || parts[2] == "" {
		azureError(w, http.StatusBadRequest, "InvalidUri")
		return
	}
	name := parts[2]
	q := r.URL.Query()

	switch {
	case r.Method == http.MethodPut && q.Get("comp") == "block":
		f.putBlock(w, r, name, q.Get("blockid"))
	case r.Method == http.MethodPut && q.Get("comp") == "blocklist":
		f.putBlockList(w, r, name)
	case r.Method == http.MethodPut:
		if r.Header.Get("X-Ms-Blob-Type") != "BlockBlob" {
			azureError(w, http.StatusBadRequest, "InvalidHeaderValue")
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			azureError(w, http.StatusInternalServerError, "InternalError")
			return
		}
		f.singlePuts++
		f.blobs[name] = body
		delete(f.staged, name)
		azureWritten(w)
	case r.Method == http.MethodGet, r.Method == http.MethodHead:
		body, ok := f.blobs[name]
		if !ok {
			azureError(w, http.StatusNotFound, "BlobNotFound")
			return
		}
		h := w.Header()
		h.Set("X-Ms-Blob-Type", "BlockBlob")
		h.Set("Content-Length", strconv.Itoa(len(body)))
		h.Set("Content-Type", "application/octet-stream")
		h.Set("ETag", `"0x1"`)
		h.Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	case r.Method == http.MethodDelete:
		if _, ok := f.blobs[name]; !ok {
			azureError(w, http.StatusNotFound, "BlobNotFound")
			return
		}
		delete(f.blobs, name)
		w.WriteHeader(http.StatusAccepted)
	default:
		azureError(w, http.StatusMethodNotAllowed, "UnsupportedHttpVerb")
	}
}

func (f *fakeAzureBlob) putBlock(w http.ResponseWriter, r *http.Request, name, id string) {
	if id == "" {
		azureError(w, http.StatusBadRequest, "InvalidQueryParameterValue")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		azureError(w, http.StatusInternalServerError, "InternalError")
		return
	}
	if f.staged[name] == nil {
		f.staged[name] = map[string][]byte{}
	}
	f.staged[name][id] = body
	w.WriteHeader(http.StatusCreated)
}

func (f *fakeAzureBlob) putBlockList(w http.ResponseWriter, r *http.Request, name string) {
	ids, err := blockListIDs(r.Body)
	if err != nil {
		azureError(w, http.StatusBadRequest, "InvalidXmlDocument")
		return
	}
	var assembled []byte
	for _, id := range ids {
		block, ok := f.staged[name][id]
		if !ok {
			azureError(w, http.StatusBadRequest, "InvalidBlockList")
			return
		}
		assembled = append(assembled, block...)
	}
	f.blockLists++
	f.blobs[name] = assembled
	delete(f.staged, name)
	azureWritten(w)
}

// blockListIDs reads the block ids of a Put Block List body, in order:
// the text of its Latest and Uncommitted elements.
func blockListIDs(body io.Reader) ([]string, error) {
	var ids []string
	dec := xml.NewDecoder(body)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return ids, nil
		}
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || (start.Name.Local != "Latest" && start.Name.Local != "Uncommitted") {
			continue
		}
		var id string
		if err = dec.DecodeElement(&id, &start); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
}

func azureWritten(w http.ResponseWriter) {
	w.Header().Set("ETag", `"0x1"`)
	w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
	w.WriteHeader(http.StatusCreated)
}

func azureError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("X-Ms-Error-Code", code)
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(
		w,
		`<?xml version="1.0" encoding="utf-8"?><Error><Code>`+code+`</Code><Message>fake</Message></Error>`,
	)
}

// azureBlobSettings builds the settings of a driver on the fake server at
// srvURL; extra overrides fields.
func azureBlobSettings(t *testing.T, srvURL string, extra ...map[string]any) []byte {
	t.Helper()
	m := map[string]any{
		"account_url": srvURL + "/" + testAzureAccount,
		"container":   testAzureContainer,
		"account_key": testAzureKey,
	}
	for _, ov := range extra {
		maps.Copy(m, ov)
	}
	return mustMarshalJSON(t, m)
}

func newAzureBlob(t *testing.T, srvURL string) *storer.AzureBlob {
	t.Helper()
	a, err := storer.NewAzureBlob(t.Context(), storer.DriverConfig{
		Type:     repository.StorageTypeAzblob,
		Settings: azureBlobSettings(t, srvURL),
	})
	require.NoError(t, err)
	return a
}

func azureGet(t *testing.T, a *storer.AzureBlob, name string) []byte {
	t.Helper()
	rc, err := a.Get(t.Context(), name)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })
	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	return got
}

func TestNewAzureBlob(t *testing.T) {
	for name, tc := range map[string]struct {
		typ      repository.StorageType
		settings string
		want     string
	}{
		"rejects wrong driver type": {
			typ: repository.StorageTypeS3, settings: `{}`, want: "expected driver type",
		},
		"requires account_url": {
			typ: repository.StorageTypeAzblob, settings: `{"container": "c"}`, want: "account_url is required",
		},
		"requires an http(s) account_url": {
			typ:      repository.StorageTypeAzblob,
			settings: `{"account_url": "ftp://acme.blob.core.windows.net", "container": "c"}`,
			want:     "account_url must be an http(s) URL",
		},
		"refuses http without account_key": {
			typ:      repository.StorageTypeAzblob,
			settings: `{"account_url": "http://127.0.0.1:10000/devstoreaccount1", "container": "c"}`,
			want:     "account_url must be https without account_key",
		},
		"requires container": {
			typ:      repository.StorageTypeAzblob,
			settings: `{"account_url": "https://acme.blob.core.windows.net/", "container": "  "}`,
			want:     "container is required",
		},
		"rejects a non-string field": {
			typ: repository.StorageTypeAzblob, settings: `{"container": 3}`, want: "decode settings",
		},
		"needs the account name with a key": {
			typ:      repository.StorageTypeAzblob,
			settings: `{"account_url": "http://127.0.0.1:10000", "container": "c", "account_key": "a2V5"}`,
			want:     "cannot tell the account name",
		},
		"rejects a key that is not base64": {
			typ:      repository.StorageTypeAzblob,
			settings: `{"account_url": "https://acme.blob.core.windows.net/", "container": "c", "account_key": "%%%"}`,
			want:     "shared key",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := storer.NewAzureBlob(t.Context(), storer.DriverConfig{Type: tc.typ, Settings: []byte(tc.settings)})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("startup check leaves nothing behind", func(t *testing.T) {
		srv, f := newFakeAzureBlob(t)
		newAzureBlob(t, srv.URL)
		assert.Empty(t, f.blobs)
		assert.Equal(t, 1, f.singlePuts)
	})

	t.Run("startup check failure surfaces at NewAzureBlob", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			azureError(w, http.StatusForbidden, "AuthorizationPermissionMismatch")
		}))
		t.Cleanup(srv.Close)

		_, err := storer.NewAzureBlob(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeAzblob,
			Settings: azureBlobSettings(t, srv.URL),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "startup check")
		assert.Contains(t, err.Error(), "AuthorizationPermissionMismatch")
	})

	t.Run("storer.New dispatches azblob", func(t *testing.T) {
		srv, _ := newFakeAzureBlob(t)
		d, err := storer.New(t.Context(), &repository.Storage{
			Name:     "blobs",
			Type:     repository.StorageTypeAzblob,
			Settings: azureBlobSettings(t, srv.URL),
		})
		require.NoError(t, err)
		assert.IsType(t, &storer.AzureBlob{}, d)
	})
}

func TestAzureBlob_Put_Get_RoundTrip(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	require.NoError(t, a.Put(t.Context(), "dir/hello.txt", strings.NewReader("hello world")))
	assert.Equal(t, "hello world", string(azureGet(t, a, "dir/hello.txt")))
}

func TestAzureBlob_Put_Unseekable(t *testing.T) {
	t.Run("small body is sent in one request", func(t *testing.T) {
		srv, f := newFakeAzureBlob(t)
		a := newAzureBlob(t, srv.URL)

		require.NoError(t, a.Put(t.Context(), "small", unseekable{strings.NewReader("hello")}))

		assert.Equal(t, "hello", string(azureGet(t, a, "small")))
		assert.Zero(t, f.blockLists, "no block list expected")
	})

	t.Run("empty body", func(t *testing.T) {
		srv, _ := newFakeAzureBlob(t)
		a := newAzureBlob(t, srv.URL)

		require.NoError(t, a.Put(t.Context(), "empty", unseekable{strings.NewReader("")}))

		assert.Empty(t, azureGet(t, a, "empty"))
	})

	t.Run("large body is staged in blocks and assembled in order", func(t *testing.T) {
		srv, f := newFakeAzureBlob(t)
		a := newAzureBlob(t, srv.URL)

		// Two full blocks and a short tail, each byte telling its offset
		// so a block out of order shows.
		want := make([]byte, 2*storer.AzureBlobBlockSize+1<<20)
		for i := range want {
			want[i] = byte(i / 1021)
		}
		require.NoError(t, a.Put(t.Context(), "large", unseekable{bytes.NewReader(want)}))

		assert.Equal(t, want, azureGet(t, a, "large"))
		assert.Equal(t, 1, f.blockLists, "one block list expected")
		assert.Empty(t, f.staged, "blocks must be committed")
	})

	t.Run("read failure commits nothing", func(t *testing.T) {
		srv, f := newFakeAzureBlob(t)
		a := newAzureBlob(t, srv.URL)

		readErr := assert.AnError
		body := &failingReader{data: bytes.Repeat([]byte{'x'}, storer.AzureBlobBlockSize+10), err: readErr}
		err := a.Put(t.Context(), "broken", body)

		require.ErrorIs(t, err, readErr)
		_, stored := f.blobs["broken"]
		assert.False(t, stored)
	})
}

func TestAzureBlob_Put_Overwrites(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	require.NoError(t, a.Put(t.Context(), "k", strings.NewReader("v1")))
	require.NoError(t, a.Put(t.Context(), "k", strings.NewReader("v2")))

	assert.Equal(t, "v2", string(azureGet(t, a, "k")))
}

func TestAzureBlob_Exists(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	t.Run("false for missing", func(t *testing.T) {
		ok, err := a.Exists(t.Context(), "missing")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("true after put", func(t *testing.T) {
		require.NoError(t, a.Put(t.Context(), "k", strings.NewReader("x")))
		ok, err := a.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("false after delete", func(t *testing.T) {
		require.NoError(t, a.Put(t.Context(), "doomed", strings.NewReader("x")))
		require.NoError(t, a.Delete(t.Context(), "doomed"))

		ok, err := a.Exists(t.Context(), "doomed")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("other errors surface", func(t *testing.T) {
		deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				azureError(w, http.StatusForbidden, "AuthorizationFailure")
				return
			}
			srv.Config.Handler.ServeHTTP(w, r)
		}))
		t.Cleanup(deny.Close)
		d := newAzureBlob(t, deny.URL)

		_, err := d.Exists(t.Context(), "k")
		require.Error(t, err)
	})
}

func TestAzureBlob_Get_Missing(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	_, err := a.Get(t.Context(), "missing")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "BlobNotFound")
}

func TestAzureBlob_Delete_Idempotent(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	// The fake answers 404 BlobNotFound for a missing blob, as Azure does:
	// the driver must swallow it, every time.
	require.NoError(t, a.Delete(t.Context(), "never"))
	require.NoError(t, a.Delete(t.Context(), "never"))

	require.NoError(t, a.Put(t.Context(), "k", strings.NewReader("x")))
	require.NoError(t, a.Delete(t.Context(), "k"))
	require.NoError(t, a.Delete(t.Context(), "k"))
}

func TestAzureBlob_EmptyPath(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	t.Run("Put", func(t *testing.T) {
		err := a.Put(t.Context(), "", strings.NewReader("x"))
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Get", func(t *testing.T) {
		_, err := a.Get(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Exists", func(t *testing.T) {
		_, err := a.Exists(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Delete", func(t *testing.T) {
		err := a.Delete(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})
}

func TestAzureBlob_CancelledContext(t *testing.T) {
	srv, _ := newFakeAzureBlob(t)
	a := newAzureBlob(t, srv.URL)

	canceled := func() context.Context {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		return ctx
	}

	t.Run("Put", func(t *testing.T) {
		err := a.Put(canceled(), "k", strings.NewReader("x"))
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Get", func(t *testing.T) {
		_, err := a.Get(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Exists", func(t *testing.T) {
		_, err := a.Exists(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Delete", func(t *testing.T) {
		err := a.Delete(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})
}
