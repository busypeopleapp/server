package integrations_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

const logoURL = "https://bot.example/logo.png"

// logoPNG is a PNG of a size.
func logoPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))))
	return buf.Bytes()
}

// previewWithLogo previews a manifest whose logo is at a URL. It succeeds,
// with the manifest's digest, whatever its logo.
func previewWithLogo(t *testing.T, i *integrations.Instance, m *mocks, url string) integrations.Preview {
	t.Helper()
	ws := types.NewIDV7Random()
	manifest := testManifest()
	manifest.LogoURL = url
	m.expectAddable(m.read, ws, nil)
	m.expectFetch(manifest)
	p, err := i.Preview(t.Context(), ws, manifestURL)
	require.NoError(t, err)
	assert.Equal(t, manifest, p.Manifest)
	assert.Equal(t, manifest.Digest(), p.Digest)
	return p
}

func Test_Instance_Preview_Logo(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		wantW, wantH  int
	}{
		{"scaled down", 400, 200, 128, 64},
		{"small already", 40, 20, 40, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i, m := getInstance(t)
			m.fetcher.On("FetchAsset", mock.Anything, logoURL, false).
				Return(oauth.Asset{Body: logoPNG(t, tc.width, tc.height), Complete: true}, nil).Once()
			p := previewWithLogo(t, i, m, logoURL)
			cfg, err := png.DecodeConfig(bytes.NewReader(p.Logo))
			require.NoError(t, err)
			assert.Equal(t, []int{tc.wantW, tc.wantH}, []int{cfg.Width, cfg.Height})
		})
	}

	t.Run("none", func(t *testing.T) {
		i, m := getInstance(t)
		assert.Nil(t, previewWithLogo(t, i, m, "").Logo)
	})

	t.Run("unreachable", func(t *testing.T) {
		i, m := getInstance(t)
		m.fetcher.On("FetchAsset", mock.Anything, logoURL, false).
			Return(oauth.Asset{}, errors.New("refused")).Once()
		assert.Nil(t, previewWithLogo(t, i, m, logoURL).Logo)
	})

	t.Run("not an image", func(t *testing.T) {
		i, m := getInstance(t)
		m.fetcher.On("FetchAsset", mock.Anything, logoURL, false).
			Return(oauth.Asset{Body: []byte("<svg/>"), Complete: true}, nil).Once()
		assert.Nil(t, previewWithLogo(t, i, m, logoURL).Logo)
	})

	t.Run("too slow", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			i, m := getInstance(t)
			m.fetcher.On("FetchAsset", mock.Anything, logoURL, false).
				Return(func(ctx context.Context, _ string, _ bool) (oauth.Asset, error) {
					<-ctx.Done()
					return oauth.Asset{}, ctx.Err()
				}).Once()
			start := time.Now()
			assert.Nil(t, previewWithLogo(t, i, m, logoURL).Logo)
			assert.Equal(t, 3*time.Second, time.Since(start))
		})
	})
}

// Test_Instance_Preview_LogoAddress previews a logo on a private address,
// with the real fetcher.
func Test_Instance_Preview_LogoAddress(t *testing.T) {
	var asked atomic.Int32
	logo := logoPNG(t, 64, 64)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write(logo)
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fetcher := integrations.NewManifestFetcher(
		oauth.NewHTTPFetcherFor(oauth.IsPublicAddress, roots),
		oauth.NewHTTPFetcherFor(func(netip.Addr) bool { return true }, roots),
	)

	for _, tc := range []struct {
		name  string
		local bool
		asked int32
	}{
		{"local integrations off: not fetched", false, 0},
		{"local integrations on", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked.Store(0)
			i, m := getInstance(t)
			m.settings.ExpectedCalls = nil
			m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowLocal).
				Return(tc.local, nil)
			m.fetcher.On("FetchAsset", mock.Anything, srv.URL, tc.local).Return(fetcher.FetchAsset).Once()
			ws := types.NewIDV7Random()
			manifest := testManifest()
			manifest.LogoURL = srv.URL
			m.expectAddable(m.read, ws, nil)
			m.fetcher.On("Fetch", mock.Anything, manifestURL, tc.local).Return(manifest.JSON(), nil).Once()
			p, err := i.Preview(t.Context(), ws, manifestURL)
			require.NoError(t, err)
			assert.Equal(t, tc.local, p.Logo != nil)
			assert.Equal(t, tc.asked, asked.Load())
		})
	}
}

// Test_Instance_Preview_LogoEndless previews a logo that never ends: its
// download stops at the fetcher's limit.
func Test_Instance_Preview_LogoEndless(t *testing.T) {
	stopped := make(chan struct{})
	logo := logoPNG(t, 64, 64)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		defer close(stopped)
		w.Header().Set("Content-Length", "10000000000")
		// The start of an image, then noise until the connection closes.
		_, err := w.Write(logo[:len(logo)-20])
		for chunk := make([]byte, 32<<10); err == nil; {
			_, err = w.Write(chunk)
		}
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fetcher := oauth.NewHTTPFetcherFor(func(netip.Addr) bool { return true }, roots)

	i, m := getInstance(t)
	var read int
	m.fetcher.On("FetchAsset", mock.Anything, srv.URL, false).
		Return(func(ctx context.Context, url string, _ bool) (oauth.Asset, error) {
			a, err := fetcher.FetchAsset(ctx, url)
			read = len(a.Body)
			return a, err
		}).Once()
	assert.Nil(t, previewWithLogo(t, i, m, srv.URL).Logo)
	assert.Equal(t, oauth.MaxAssetSize, read)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Error("the download goes on")
	}
}
