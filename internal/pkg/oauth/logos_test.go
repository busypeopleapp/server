package oauth_test

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

// logoServer is an https server on loopback, and a fetcher that may reach
// it: the server's own address (127.0.0.1), and public ones. Any other
// address stays refused, so the tests still see private addresses refused.
func logoServer(t *testing.T, routes map[string]http.HandlerFunc) (*httptest.Server, *oauth.HTTPFetcher) {
	t.Helper()
	mux := http.NewServeMux()
	for path, h := range routes {
		mux.HandleFunc(path, h)
	}
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	server := netip.MustParseAddr("127.0.0.1")
	return srv, oauth.NewHTTPFetcherFor(func(ip netip.Addr) bool {
		return ip == server || oauth.IsPublicAddress(ip)
	}, roots)
}

// serve answers bytes.
func serve(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) }
}

// redirect answers a redirect.
func redirect(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }
}

// pngImage is a PNG of a size.
func pngImage(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 0x80, A: 0xff})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// icoFile is an ICO file of images: PNG ones, or bitmaps.
func icoFile(sides []int, images ...[]byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, []uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for k, img := range images {
		side := byte(sides[k] % 256)
		buf.Write([]byte{side, side, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, []uint16{1, 32})
		_ = binary.Write(&buf, binary.LittleEndian, []uint32{uint32(len(img)), uint32(offset)})
		offset += len(img)
	}
	for _, img := range images {
		buf.Write(img)
	}
	return buf.Bytes()
}

// iconBitmap is the 32-bit bitmap of an ICO entry, all of one colour,
// with no alpha of its own and its AND mask making the left column
// transparent.
func iconBitmap(side int, c color.NRGBA) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, []uint32{40, uint32(side), uint32(2 * side)})
	_ = binary.Write(&buf, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&buf, binary.LittleEndian, []uint32{0, 0, 0, 0, 0, 0})
	for range side * side {
		buf.Write([]byte{c.B, c.G, c.R, 0})
	}
	maskStride := (side + 31) / 32 * 4
	for range side {
		row := make([]byte, maskStride)
		row[0] = 0x80
		buf.Write(row)
	}
	return buf.Bytes()
}

// decodePNG decodes a kept logo.
func decodePNG(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	require.NoError(t, err)
	return img
}

func Test_HTTPFetcher_FetchAsset(t *testing.T) {
	logo := pngImage(t, 4, 4)
	srv, f := logoServer(t, map[string]http.HandlerFunc{
		"/logo.png":  serve(logo),
		"/large.png": serve(bytes.Repeat([]byte{1}, oauth.MaxAssetSize+10)),
		"/r1":        redirect("/r2"),
		"/r2":        redirect("/r3"),
		"/r3":        redirect("/logo.png"),
		"/r0":        redirect("/r1"),
		"/private":   redirect("https://10.0.0.1/logo.png"),
		"/metadata":  redirect("https://169.254.169.254/latest/meta-data"),
		"/plain":     redirect("http://example.com/logo.png"),
	})

	t.Run("reads an image", func(t *testing.T) {
		a, err := f.FetchAsset(t.Context(), srv.URL+"/logo.png")
		require.NoError(t, err)
		assert.True(t, a.Complete)
		assert.Equal(t, logo, a.Body)
	})

	t.Run("follows 3 redirects", func(t *testing.T) {
		a, err := f.FetchAsset(t.Context(), srv.URL+"/r1")
		require.NoError(t, err)
		assert.Equal(t, logo, a.Body)
		assert.Equal(t, srv.URL+"/logo.png", a.URL)
	})

	t.Run("stops reading past the limit", func(t *testing.T) {
		a, err := f.FetchAsset(t.Context(), srv.URL+"/large.png")
		require.NoError(t, err)
		assert.False(t, a.Complete)
		assert.Len(t, a.Body, oauth.MaxAssetSize)
	})

	for name, tc := range map[string]struct{ path, why string }{
		"a fourth redirect":                   {"/r0", "more than 3 redirects"},
		"a redirect to a private address":     {"/private", "address not allowed: 10.0.0.1"},
		"a redirect to the metadata endpoint": {"/metadata", "address not allowed: 169.254.169.254"},
		"a redirect to http":                  {"/plain", "another scheme than https"},
		"a missing file":                      {"/missing.png", "answered 404"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := f.FetchAsset(t.Context(), srv.URL+tc.path)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.why)
		})
	}

	t.Run("refuses private addresses, after name resolution", func(t *testing.T) {
		port := srv.URL[strings.LastIndex(srv.URL, ":"):]
		for _, u := range []string{srv.URL + "/logo.png", "https://localhost" + port + "/logo.png"} {
			_, err := oauth.NewHTTPFetcher().FetchAsset(t.Context(), u)
			require.Error(t, err, u)
			assert.Contains(t, err.Error(), "address not allowed", u)
		}
	})

	t.Run("refuses http", func(t *testing.T) {
		_, err := f.FetchAsset(t.Context(), "http://example.com/logo.png")
		assert.Error(t, err)
	})

	t.Run("a local fetcher reads http on a loopback address", func(t *testing.T) {
		plain := httptest.NewServer(serve([]byte(`{"name":"local"}`)))
		t.Cleanup(plain.Close)
		local := oauth.NewLocalHTTPFetcher()
		b, err := local.Fetch(t.Context(), plain.URL+"/manifest.json")
		require.NoError(t, err)
		assert.JSONEq(t, `{"name":"local"}`, string(b))
		a, err := local.FetchAsset(t.Context(), plain.URL+"/logo.png")
		require.NoError(t, err)
		assert.True(t, a.Complete)

		_, err = oauth.NewHTTPFetcher().Fetch(t.Context(), plain.URL+"/manifest.json")
		assert.Error(t, err, "the default fetcher stays https and public only")
	})
}

func Test_NormalizeLogo(t *testing.T) {
	t.Run("scales a large PNG down to 256 px", func(t *testing.T) {
		b, err := oauth.NormalizeLogo(pngImage(t, 512, 300))
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 256, 150), decodePNG(t, b).Bounds())
	})

	t.Run("keeps a small one at its size", func(t *testing.T) {
		b, err := oauth.NormalizeLogo(pngImage(t, 32, 32))
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 32, 32), decodePNG(t, b).Bounds())
	})

	t.Run("an ICO, its largest PNG", func(t *testing.T) {
		b, err := oauth.NormalizeLogo(icoFile([]int{16, 48}, pngImage(t, 16, 16), pngImage(t, 48, 48)))
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 48, 48), decodePNG(t, b).Bounds())
	})

	t.Run("an ICO bitmap, with its mask", func(t *testing.T) {
		b, err := oauth.NormalizeLogo(icoFile([]int{16}, iconBitmap(16, color.NRGBA{R: 200, G: 10, B: 20})))
		require.NoError(t, err)
		img := decodePNG(t, b)
		assert.Equal(t, image.Rect(0, 0, 16, 16), img.Bounds())
		_, _, _, a := img.At(0, 5).RGBA()
		assert.Zero(t, a, "the mask makes the left column transparent")
		r, g, _, a := img.At(5, 5).RGBA()
		assert.Equal(t, uint32(0xffff), a)
		assert.Equal(t, []uint32{200, 10}, []uint32{r >> 8, g >> 8})
	})

	for name, b := range map[string][]byte{
		"SVG":            []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"HTML":           []byte(`<!doctype html><title>x</title>`),
		"a broken PNG":   append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0),
		"an empty ICO":   icoFile(nil),
		"a BMP":          []byte("BM\x00\x00"),
		"nothing at all": nil,
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := oauth.NormalizeLogo(b)
			assert.Error(t, err)
		})
	}
}

func Test_ScaleLogo(t *testing.T) {
	b, err := oauth.NormalizeLogo(pngImage(t, 300, 300))
	require.NoError(t, err)
	small, err := oauth.ScaleLogo(b, 64)
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 64, 64), decodePNG(t, small).Bounds())
	same, err := oauth.ScaleLogo(b, 256)
	require.NoError(t, err)
	assert.Equal(t, b, same)
}

func Test_Instance_RefreshLogo(t *testing.T) {
	id := types.NewIDV7Random()
	// expectClient answers the client, with its URIs.
	expectClient := func(m *mocks, uri, logoURI any) {
		m.read.ExpectQuery("-- name: SelectOAuthClient").WithArgs(id).
			WillReturnRows(pgxmock.NewRows(clientColumns).AddRow(
				id, "c", false, oauth.AuthNone, nil, "Notes app", uri, logoURI,
				[]string{"https://app.example/cb"}, nil, time.Now(),
			))
	}
	// expectState answers what is kept of the logo: nothing without
	// source.
	expectState := func(m *mocks, source string, fetchedAt time.Time) {
		rows := pgxmock.NewRows([]string{"source", "image_hash", "fetched_at"})
		if source != "" {
			rows.AddRow(source, "abc", fetchedAt)
		}
		m.read.ExpectQuery("-- name: SelectOAuthClientLogoState").WithArgs(id).WillReturnRows(rows)
	}
	// expectKept expects a logo kept, and returns it.
	expectKept := func(m *mocks, source string) *[]byte {
		var kept []byte
		m.write.ExpectExec("-- name: UpsertOAuthClientLogo").
			WithArgs(id, source, captureBytes(&kept), "image/png", pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		return &kept
	}
	// expectFailed expects a failed fetch recorded.
	expectFailed := func(m *mocks, source string) {
		m.write.ExpectExec("-- name: MarkOAuthClientLogoFailed").WithArgs(id, source).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	srv, f := logoServer(t, map[string]http.HandlerFunc{
		"/logo.png":            serve(pngImage(t, 512, 512)),
		"/logo.svg":            serve(svg),
		"/large.png":           serve(bytes.Repeat([]byte{0x89}, oauth.MaxAssetSize+1)),
		"/to-private":          redirect("https://192.168.1.1/logo.png"),
		"/site/icons/icon.png": serve(pngImage(t, 64, 64)),
		"/{$}": serve([]byte(`<!doctype html><html><head>
			<link rel="icon" type="image/svg+xml" href="/icon.svg">
			<link rel="shortcut icon" sizes="64x64" href="/site/icons/icon.png">
			</head><body><link rel="icon" href="/never.png"></body></html>`)),
	})

	t.Run("keeps a registered PNG, scaled down", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		source := srv.URL + "/logo.png"
		expectClient(m, nil, source)
		expectState(m, "", time.Time{})
		kept := expectKept(m, source)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
		assert.Equal(t, image.Rect(0, 0, 256, 256), decodePNG(t, *kept).Bounds())
	})

	for name, path := range map[string]string{
		"an SVG":                          "/logo.svg",
		"a file too large":                "/large.png",
		"a redirect to a private address": "/to-private",
		"a missing file":                  "/missing.png",
	} {
		t.Run("refuses "+name+", keeping the logo it had", func(t *testing.T) {
			i, m := getInstanceWith(t, f)
			source := srv.URL + path
			expectClient(m, nil, source)
			expectState(m, srv.URL+"/logo.png", time.Now().Add(-25*time.Hour))
			expectFailed(m, source)
			require.NoError(t, i.RefreshLogo(t.Context(), id))
		})
	}

	t.Run("refuses a private address", func(t *testing.T) {
		i, m := getInstanceWith(t, oauth.NewHTTPFetcher())
		source := srv.URL + "/logo.png"
		expectClient(m, nil, source)
		expectState(m, "", time.Time{})
		expectFailed(m, source)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})

	t.Run("falls back on the favicon its home page names", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		source := srv.URL + "/about"
		expectClient(m, source, nil)
		expectState(m, "", time.Time{})
		kept := expectKept(m, source)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
		assert.Equal(t, image.Rect(0, 0, 64, 64), decodePNG(t, *kept).Bounds())
	})

	t.Run("falls back on /favicon.ico", func(t *testing.T) {
		icoSrv, icoFetcher := logoServer(t, map[string]http.HandlerFunc{
			"/favicon.ico": serve(icoFile([]int{32}, pngImage(t, 32, 32))),
		})
		i, m := getInstanceWith(t, icoFetcher)
		expectClient(m, icoSrv.URL, nil)
		expectState(m, "", time.Time{})
		kept := expectKept(m, icoSrv.URL)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
		assert.Equal(t, image.Rect(0, 0, 32, 32), decodePNG(t, *kept).Bounds())
	})

	t.Run("nothing usable on the site", func(t *testing.T) {
		emptySrv, emptyFetcher := logoServer(t, map[string]http.HandlerFunc{
			"/{$}": serve([]byte(`<html><head><title>no icon</title></head></html>`)),
		})
		i, m := getInstanceWith(t, emptyFetcher)
		expectClient(m, emptySrv.URL, nil)
		expectState(m, "", time.Time{})
		expectFailed(m, emptySrv.URL)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})

	t.Run("not again within a day", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		source := srv.URL + "/logo.png"
		expectClient(m, nil, source)
		expectState(m, source, time.Now().Add(-time.Hour))
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})

	t.Run("again when the registration changed", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		source := srv.URL + "/logo.png"
		expectClient(m, nil, source)
		expectState(m, "https://old.example/logo.png", time.Now().Add(-time.Hour))
		expectKept(m, source)
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})

	t.Run("forgets the logo of a client with nothing to fetch it from", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		expectClient(m, nil, nil)
		expectState(m, "https://old.example/logo.png", time.Now())
		m.write.ExpectExec("-- name: DeleteOAuthClientLogo").WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})

	t.Run("nothing to do without either URI", func(t *testing.T) {
		i, m := getInstanceWith(t, f)
		expectClient(m, nil, nil)
		expectState(m, "", time.Time{})
		require.NoError(t, i.RefreshLogo(t.Context(), id))
	})
}

func Test_Instance_ClientLogo(t *testing.T) {
	id := types.NewIDV7Random()
	logo, normErr := oauth.NormalizeLogo(pngImage(t, 256, 256))
	require.NoError(t, normErr)
	sum := sha256.Sum256(logo)
	hash := hex.EncodeToString(sum[:])
	expectLogo := func(m *mocks) {
		m.read.ExpectQuery("-- name: SelectOAuthClientLogo").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"image", "content_type", "image_hash"}).AddRow(logo, "image/png", hash))
	}

	t.Run("the kept logo", func(t *testing.T) {
		i, m := getInstance(t)
		expectLogo(m)
		got, err := i.ClientLogo(t.Context(), id, 0)
		require.NoError(t, err)
		assert.Equal(t, logo, got.Image)
		assert.Equal(t, "image/png", got.ContentType)
		assert.Equal(t, hash, got.Hash)
	})

	t.Run("smaller", func(t *testing.T) {
		i, m := getInstance(t)
		expectLogo(m)
		got, err := i.ClientLogo(t.Context(), id, 128)
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 128, 128), decodePNG(t, got.Image).Bounds())
		assert.Equal(t, hash, got.Hash)
	})

	t.Run("none", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectOAuthClientLogo").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"image", "content_type", "image_hash"}))
		_, err := i.ClientLogo(t.Context(), id, 0)
		assert.ErrorIs(t, err, oauth.ErrNoLogo)
	})
}

func Test_Instance_Request_LogoHash(t *testing.T) {
	f := newFlow(t)
	r := f.authorize(t)
	f.expectRequest(t)
	f.m.read.ExpectQuery("-- name: SelectOAuthClientLogoState").WithArgs(f.client).
		WillReturnRows(pgxmock.NewRows([]string{"source", "image_hash", "fetched_at"}).
			AddRow("https://app.example/logo.png", "abc", time.Now()))
	_, c, err := f.i.Request(t.Context(), r.ID)
	require.NoError(t, err)
	assert.Empty(t, c.LogoHash, "the client has no logo_uri nor client_uri any more")
}
