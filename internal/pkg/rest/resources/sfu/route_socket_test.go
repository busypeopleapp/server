package sfu_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest/resources/sfu"
	mocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/sfu"
)

func TestResources_HandleSocket(t *testing.T) {
	m := mocks.NewSFU(t)
	m.EXPECT().Handler().Return(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	rec := httptest.NewRecorder()
	sfu.New(m).HandleSocket(rec, httptest.NewRequest(http.MethodGet, "/sfu", nil))
	assert.Equal(t, http.StatusTeapot, rec.Code)
}
