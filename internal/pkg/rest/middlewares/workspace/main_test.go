package workspace_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/workspace"
)

type mocks struct {
	ws         *wsMocks.WS
	wsSettings *wsMocks.Settings
	mfa        *wsMocks.MFA
	conns      *wsMocks.Connections
}

func getInstance(t testing.TB) (*workspace.Middleware, *mocks) {
	t.Helper()

	ws := wsMocks.NewWS(t)
	wsSettings := wsMocks.NewSettings(t)
	mf := wsMocks.NewMFA(t)
	// No workspace requires a second factor unless a test says otherwise.
	mf.On("Required", mock.Anything, mock.Anything).Return(false, nil).Maybe()

	conns := wsMocks.NewConnections(t)
	m := workspace.New(ws, wsSettings, mf, conns, nil, zap.NewNop())

	return m, &mocks{
		ws:         ws,
		wsSettings: wsSettings,
		mfa:        mf,
		conns:      conns,
	}
}

func requestWithWorkspaceHeader(value string) *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(workspace.Header, value)
	return req
}
