package oauth_test

import (
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest/resources/oauth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandleGetClientLogo(t *testing.T) {
	client := types.NewIDV7Random()
	logo := module.Logo{
		Image: []byte("\x89PNG..."), ContentType: "image/png", Hash: "0123456789abcdef0123456789abcdef",
	}

	t.Run("serves the logo, cacheable and inert", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("ClientLogo", mock.Anything, client, 64).Return(logo, nil).Once()
		resp, err := r.HandleGetClientLogo(t.Context(), oauth.ClientLogoInput{ID: client, Size: 64})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "image/png", resp.ContentType)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, logo.Image, body)
		assert.Equal(t, "public, max-age=86400", resp.Headers.Get("Cache-Control"))
		assert.Equal(t, `"0123456789abcdef-64"`, resp.Headers.Get("ETag"))
		assert.Equal(t, "nosniff", resp.Headers.Get("X-Content-Type-Options"))
		assert.Equal(t, "default-src 'none'; sandbox", resp.Headers.Get("Content-Security-Policy"))
		assert.Equal(t, "cross-origin", resp.Headers.Get("Cross-Origin-Resource-Policy"))
	})

	t.Run("not modified when the browser has it", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("ClientLogo", mock.Anything, client, 0).Return(logo, nil).Once()
		resp, err := r.HandleGetClientLogo(t.Context(), oauth.ClientLogoInput{
			ID: client, IfNoneMatch: `W/"other", "0123456789abcdef-0"`,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotModified, resp.StatusCode)
		assert.Nil(t, resp.Body)
		assert.Equal(t, `"0123456789abcdef-0"`, resp.Headers.Get("ETag"))
	})

	t.Run("404 without a logo", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("ClientLogo", mock.Anything, client, 0).Return(module.Logo{}, module.ErrNoLogo).Once()
		_, err := r.HandleGetClientLogo(t.Context(), oauth.ClientLogoInput{ID: client})
		assertRESTError(t, err, resterrors.NotFound)
	})

	t.Run("another error", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("ClientLogo", mock.Anything, client, 0).Return(module.Logo{}, errors.New("boom")).Once()
		_, err := r.HandleGetClientLogo(t.Context(), oauth.ClientLogoInput{ID: client})
		require.Error(t, err)
		var restErr *resterrors.Error
		assert.NotErrorAs(t, err, &restErr)
	})
}
