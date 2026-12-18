package saas_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

func Test_Resources_HandleGetSlug(t *testing.T) {
	r, m := getInstance(t)
	m.saas.On("CheckSlug", mock.Anything, "acme").Return(saasPkg.SlugTaken, nil).Once()
	resp, err := r.HandleGetSlug(t.Context(), saas.SlugInput{Slug: "acme"})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, saas.SlugOutput{Slug: "acme", Status: "taken"}, resp.Response)

	m.saas.On("CheckSlug", mock.Anything, "acme").Return(saasPkg.SlugStatus(""), assert.AnError).Once()
	_, err = r.HandleGetSlug(t.Context(), saas.SlugInput{Slug: "acme"})
	require.ErrorIs(t, err, assert.AnError)
}
