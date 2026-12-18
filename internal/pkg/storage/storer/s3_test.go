package storer_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

const testBucket = "test-bucket"

// fakeS3 is an in-process stand-in for S3 / MinIO. It exposes just enough
// of the wire protocol for the operations the driver exercises:
// HEAD / GET / PUT / DELETE on `/<bucket>/<key>` (path-style), with a tiny
// XML error body on GET so the SDK decodes a typed *NoSuchKey, plus the
// multipart-upload calls (create, upload part, complete, abort).
//
// It is served over plain HTTP, like a local MinIO, which is the setup
// where the SDK refuses unseekable request bodies.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	// uploads holds the parts of in-progress multipart uploads, by upload id.
	uploads map[string]map[int][]byte
	// aborted lists the upload ids that were aborted.
	aborted []string
	nextID  int
}

const noSuchKeyBody = `<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>`

func newFakeS3(t *testing.T) *httptest.Server {
	t.Helper()
	srv, _ := newFakeS3WithState(t)
	return srv
}

// newFakeS3WithState is newFakeS3 that also hands back the fake, so a test
// can inspect multipart bookkeeping.
func newFakeS3WithState(t *testing.T) (*httptest.Server, *fakeS3) {
	t.Helper()
	f := &fakeS3{objects: map[string][]byte{}, uploads: map[string]map[int][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(srv.Close)
	return srv, f
}

func (f *fakeS3) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	// Path-style URL: /<bucket>/<key>. Reject anything else so a config
	// regression (virtual-hosted) shows up as a test failure.
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parts) < 2 || parts[0] != testBucket {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	key := parts[1]

	if f.serveMultipart(w, r, key) {
		return
	}

	switch r.Method {
	case http.MethodHead:
		if _, ok := f.objects[key]; ok {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	case http.MethodGet:
		body, ok := f.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(noSuchKeyBody))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f.objects[key] = body
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// serveMultipart handles the multipart-upload calls and reports whether
// the request was one of them.
func (f *fakeS3) serveMultipart(w http.ResponseWriter, r *http.Request, key string) bool {
	q := r.URL.Query()
	uploadID := q.Get("uploadId")

	switch {
	case r.Method == http.MethodPost && q.Has("uploads"):
		f.nextID++
		id := "upload-" + strconv.Itoa(f.nextID)
		f.uploads[id] = map[int][]byte{}
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<InitiateMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><UploadId>%s</UploadId></InitiateMultipartUploadResult>`,
			testBucket, key, id)
	case r.Method == http.MethodPut && uploadID != "":
		partNumber, err := strconv.Atoi(q.Get("partNumber"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return true
		}
		f.uploads[uploadID][partNumber] = body
		w.Header().Set("ETag", `"etag-`+strconv.Itoa(partNumber)+`"`)
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && uploadID != "":
		uploaded := f.uploads[uploadID]
		var assembled []byte
		for n := 1; n <= len(uploaded); n++ {
			assembled = append(assembled, uploaded[n]...)
		}
		f.objects[key] = assembled
		delete(f.uploads, uploadID)
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<CompleteMultipartUploadResult><Bucket>%s</Bucket><Key>%s</Key><ETag>"done"</ETag></CompleteMultipartUploadResult>`,
			testBucket, key)
	case r.Method == http.MethodDelete && uploadID != "":
		delete(f.uploads, uploadID)
		f.aborted = append(f.aborted, uploadID)
		w.WriteHeader(http.StatusNoContent)
	default:
		return false
	}
	return true
}

// unseekable hides any [io.Seeker] implementation of the wrapped reader, the
// way an HTTP request body does.
type unseekable struct{ io.Reader }

// failingReader yields `data` and then fails with `err`.
type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

// s3Settings builds a marshalled Settings blob with the bucket, the
// caller-supplied endpoint, and the credentials / path-style flags the
// fake server expects. Callers can override any field via extra.
func s3Settings(t *testing.T, endpoint string, extra ...map[string]any) []byte {
	t.Helper()
	m := map[string]any{
		"bucket":         testBucket,
		"region":         "us-east-1",
		"endpoint":       endpoint,
		"access_key":     "AKIATEST",
		"secret_key":     "secret",
		"use_path_style": true,
	}
	for _, ov := range extra {
		maps.Copy(m, ov)
	}
	return mustMarshalJSON(t, m)
}

// newS3 returns a driver pointing at the given fake S3 endpoint.
func newS3(t *testing.T, endpoint string) *storer.S3 {
	t.Helper()
	s, err := storer.NewS3(t.Context(), storer.DriverConfig{
		Type:     repository.StorageTypeS3,
		Settings: s3Settings(t, endpoint),
	})
	require.NoError(t, err)
	return s
}

func TestNewS3(t *testing.T) {
	t.Run("rejects wrong driver type", func(t *testing.T) {
		_, err := storer.NewS3(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeLocal,
			Settings: []byte(`{"bucket": "test-bucket"}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expected driver type")
	})

	t.Run("requires bucket", func(t *testing.T) {
		_, err := storer.NewS3(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeS3,
			Settings: []byte(`{}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bucket is required")
	})

	t.Run("region defaults when empty", func(t *testing.T) {
		// No region set — should not return "region is required". Endpoint
		// is needed because NewS3 now performs a startup put/delete probe.
		srv := newFakeS3(t)
		_, err := storer.NewS3(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeS3,
			Settings: s3Settings(t, srv.URL, map[string]any{"region": ""}),
		})
		require.NoError(t, err)
	})

	t.Run("rejects non-bool use_path_style", func(t *testing.T) {
		// use_path_style is a JSON bool; a string makes the unmarshal fail
		// with a json type-mismatch error wrapped under "decode settings".
		_, err := storer.NewS3(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeS3,
			Settings: []byte(`{"bucket": "test-bucket", "use_path_style": "yesplease"}`),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "decode settings")
	})

	t.Run("startup check failure surfaces at NewS3", func(t *testing.T) {
		// 403 on every PUT mimics a credential / IAM misconfiguration the
		// operator should catch at boot time.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`<?xml version="1.0"?><Error><Code>AccessDenied</Code></Error>`))
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)

		_, err := storer.NewS3(t.Context(), storer.DriverConfig{
			Type:     repository.StorageTypeS3,
			Settings: s3Settings(t, srv.URL),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "startup check")
	})
}

func TestS3_Put_Get_RoundTrip(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	require.NoError(t, s.Put(t.Context(), "hello.txt", strings.NewReader("hello world")))

	rc, err := s.Get(t.Context(), "hello.txt")
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	assert.Equal(t, "hello world", string(got))
}

func TestS3_Put_Unseekable(t *testing.T) {
	get := func(t *testing.T, s *storer.S3, key string) []byte {
		t.Helper()
		rc, err := s.Get(t.Context(), key)
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })
		got, err := io.ReadAll(rc)
		require.NoError(t, err)
		return got
	}

	t.Run("small body is sent in one request", func(t *testing.T) {
		srv, f := newFakeS3WithState(t)
		s := newS3(t, srv.URL)

		require.NoError(t, s.Put(t.Context(), "small", unseekable{strings.NewReader("hello")}))

		assert.Equal(t, "hello", string(get(t, s, "small")))
		assert.Zero(t, f.nextID, "no multipart upload expected")
	})

	t.Run("empty body", func(t *testing.T) {
		srv := newFakeS3(t)
		s := newS3(t, srv.URL)

		require.NoError(t, s.Put(t.Context(), "empty", unseekable{strings.NewReader("")}))

		assert.Empty(t, get(t, s, "empty"))
	})

	t.Run("large body is sent as a multipart upload", func(t *testing.T) {
		srv, f := newFakeS3WithState(t)
		s := newS3(t, srv.URL)

		// Two full parts and a short tail.
		want := bytes.Repeat([]byte("0123456789abcdef"), (2*storer.S3PartSize+1024)/16)
		require.NoError(t, s.Put(t.Context(), "large", unseekable{bytes.NewReader(want)}))

		assert.Equal(t, want, get(t, s, "large"))
		assert.Equal(t, 1, f.nextID, "one multipart upload expected")
		assert.Empty(t, f.uploads, "upload must be completed")
	})

	t.Run("body of exactly one part", func(t *testing.T) {
		srv, f := newFakeS3WithState(t)
		s := newS3(t, srv.URL)

		want := bytes.Repeat([]byte{'x'}, storer.S3PartSize)
		require.NoError(t, s.Put(t.Context(), "one-part", unseekable{bytes.NewReader(want)}))

		assert.Equal(t, want, get(t, s, "one-part"))
		assert.Equal(t, 1, f.nextID, "a single full part goes through multipart")
	})

	t.Run("read failure aborts the multipart upload", func(t *testing.T) {
		srv, f := newFakeS3WithState(t)
		s := newS3(t, srv.URL)

		readErr := errors.New("client went away")
		body := &failingReader{data: bytes.Repeat([]byte{'x'}, storer.S3PartSize+10), err: readErr}
		err := s.Put(t.Context(), "broken", body)

		require.ErrorIs(t, err, readErr)
		assert.Len(t, f.aborted, 1, "upload must be aborted")
		assert.Empty(t, f.uploads)
		_, stored := f.objects["broken"]
		assert.False(t, stored)
	})
}

func TestS3_Put_Overwrites(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	require.NoError(t, s.Put(t.Context(), "k", strings.NewReader("v1")))
	require.NoError(t, s.Put(t.Context(), "k", strings.NewReader("v2")))

	rc, err := s.Get(t.Context(), "k")
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	assert.Equal(t, "v2", string(got))
}

func TestS3_Exists(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	t.Run("false for missing", func(t *testing.T) {
		ok, err := s.Exists(t.Context(), "missing")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("true after put", func(t *testing.T) {
		require.NoError(t, s.Put(t.Context(), "k", strings.NewReader("x")))
		ok, err := s.Exists(t.Context(), "k")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("false after delete", func(t *testing.T) {
		require.NoError(t, s.Put(t.Context(), "doomed", strings.NewReader("x")))
		require.NoError(t, s.Delete(t.Context(), "doomed"))

		ok, err := s.Exists(t.Context(), "doomed")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestS3_Get_Missing(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	_, err := s.Get(t.Context(), "missing")
	require.Error(t, err)
}

func TestS3_Delete_Idempotent(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	// Delete on a key that never existed: server returns 204, driver
	// returns nil. Repeating it must keep returning nil.
	require.NoError(t, s.Delete(t.Context(), "never"))
	require.NoError(t, s.Delete(t.Context(), "never"))
}

func TestS3_EmptyPath(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	t.Run("Put", func(t *testing.T) {
		err := s.Put(t.Context(), "", strings.NewReader("x"))
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Get", func(t *testing.T) {
		_, err := s.Get(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Exists", func(t *testing.T) {
		_, err := s.Exists(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})

	t.Run("Delete", func(t *testing.T) {
		err := s.Delete(t.Context(), "")
		require.ErrorIs(t, err, storer.ErrUnsafePath)
	})
}

func TestS3_CancelledContext(t *testing.T) {
	srv := newFakeS3(t)
	s := newS3(t, srv.URL)

	canceled := func() context.Context {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		return ctx
	}

	t.Run("Put", func(t *testing.T) {
		err := s.Put(canceled(), "k", strings.NewReader("x"))
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Get", func(t *testing.T) {
		_, err := s.Get(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Exists", func(t *testing.T) {
		_, err := s.Exists(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("Delete", func(t *testing.T) {
		err := s.Delete(canceled(), "k")
		require.ErrorIs(t, err, context.Canceled)
	})
}
