package sessions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
)

// An app too old for the instance still signs out, but opens no session:
// the sign-in trade (POST /sessions with code) refuses it.
func TestResources_AppVersions(t *testing.T) {
	r, _ := getInstance(t)
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	r.RegisterDeleteRoute(s)
	r.RegisterPostRoute(s)

	anyVersion := map[string]bool{}
	for _, opts := range s.Routes() {
		anyVersion[opts.Method] = opts.AnyAppVersion
	}
	require.Len(t, anyVersion, 2)
	assert.True(t, anyVersion[http.MethodDelete], "DELETE /sessions refuses old apps")
	assert.False(t, anyVersion[http.MethodPost], "POST /sessions takes old apps")
}
