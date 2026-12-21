package rest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/settings"
)

// docsSettings answers the documentation settings.
type docsSettings struct{ specs, swagger bool }

func (d docsSettings) GetBool(_ context.Context, _, key settings.Key, _ ...bool) (bool, error) {
	if key == rest.SettingSpecsEnabled {
		return d.specs, nil
	}
	return d.swagger, nil
}

func TestServer_ReloadDocs(t *testing.T) {
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	status := func(path string) int {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return rec.Code
	}

	assert.Equal(t, http.StatusNotFound, status(rest.OpenAPISpecsPath), "off until the settings are read")
	assert.Equal(t, http.StatusNotFound, status(rest.SwaggerPath))

	require.NoError(t, s.ReloadDocs(t.Context(), docsSettings{specs: true}))
	assert.Equal(t, http.StatusOK, status(rest.OpenAPISpecsPath), "the specifications without Swagger")
	assert.Equal(t, http.StatusNotFound, status(rest.SwaggerPath))

	require.NoError(t, s.ReloadDocs(t.Context(), docsSettings{specs: true, swagger: true}))
	assert.Equal(t, http.StatusOK, status(rest.SwaggerPath))
	assert.Equal(t, http.StatusOK, status(rest.SwaggerPath+"/swagger-ui-bundle.js"))
	assert.Equal(
		t,
		http.StatusNotFound,
		status(rest.SwaggerPath+"/swagger-ui-bundle.js.map"),
		"only the loaded files are embedded",
	)

	require.NoError(t, s.ReloadDocs(t.Context(), docsSettings{swagger: true}))
	assert.Equal(t, http.StatusNotFound, status(rest.SwaggerPath), "Swagger is never served without the specifications")
	assert.Equal(t, http.StatusNotFound, status(rest.OpenAPISpecsPath))
}
