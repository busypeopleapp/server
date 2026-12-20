package gotenberg_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/gotenberg"
	gotenbergMocks "busypeople.tech/server/testhelpers/mocks/internals/gotenberg"
)

// withURL is a gotenberg instance whose setting holds setting.
func withURL(t *testing.T, setting string) *gotenberg.Instance {
	t.Helper()
	s := gotenbergMocks.NewSettings(t)
	s.On("GetString", mock.Anything, gotenberg.SettingsCategory, gotenberg.SettingsURL).Return(setting, nil)
	s.On("GetDuration", mock.Anything, gotenberg.SettingsCategory, gotenberg.SettingsTimeout).
		Return(time.Second, nil).Maybe()
	return gotenberg.New(s, zap.NewNop())
}

func Test_Instance_HTMLToPDF(t *testing.T) {
	t.Run("without a URL, conversion is disabled", func(t *testing.T) {
		i := withURL(t, "")
		assert.False(t, i.Enabled(t.Context()))
		_, err := i.HTMLToPDF(t.Context(), []byte("<p>x</p>"), gotenberg.PaperA4)
		require.ErrorIs(t, err, gotenberg.ErrDisabled)
	})

	t.Run("the page is posted as index.html, the PDF read back", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/forms/chromium/convert/html", r.URL.Path)
			assert.NoError(t, r.ParseMultipartForm(1<<20))
			f, header, err := r.FormFile("files")
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, "index.html", header.Filename)
			page, _ := io.ReadAll(f)
			assert.Equal(t, "<p>x</p>", string(page))
			assert.Equal(t, "8.5", r.FormValue("paperWidth"))
			_, _ = w.Write([]byte("%PDF-1.7"))
		}))
		defer srv.Close()
		i := withURL(t, srv.URL+"/")
		pdf, err := i.HTMLToPDF(t.Context(), []byte("<p>x</p>"), gotenberg.PaperLetter)
		require.NoError(t, err)
		assert.Equal(t, "%PDF-1.7", string(pdf))
	})

	t.Run("a refused conversion fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
		}))
		defer srv.Close()
		i := withURL(t, srv.URL)
		assert.True(t, i.Enabled(t.Context()))
		_, err := i.HTMLToPDF(t.Context(), []byte("x"), gotenberg.PaperA4)
		require.Error(t, err)
	})
}

func Test_Instance_HTMLToPNG(t *testing.T) {
	t.Run("without a URL, screenshots are disabled", func(t *testing.T) {
		_, err := withURL(t, "").HTMLToPNG(t.Context(), []byte("<p>x</p>"), 800)
		require.ErrorIs(t, err, gotenberg.ErrDisabled)
	})

	t.Run("the page is screenshot whole, on a transparent background", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/forms/chromium/screenshot/html", r.URL.Path)
			assert.NoError(t, r.ParseMultipartForm(1<<20))
			_, header, err := r.FormFile("files")
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, "index.html", header.Filename)
			assert.Equal(t, "640", r.FormValue("width"))
			assert.Equal(t, "png", r.FormValue("format"))
			assert.Equal(t, "true", r.FormValue("omitBackground"))
			_, _ = w.Write([]byte("\x89PNG"))
		}))
		defer srv.Close()
		out, err := withURL(t, srv.URL).HTMLToPNG(t.Context(), []byte("<p>x</p>"), 640)
		require.NoError(t, err)
		assert.Equal(t, "\x89PNG", string(out))
	})
}
