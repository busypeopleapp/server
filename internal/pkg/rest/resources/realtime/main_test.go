package realtime_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/realtime"
	rtMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/realtime"
)

type mocks struct {
	origins    *rtMocks.OriginChecker
	realtime   *rtMocks.Realtime
	workspaces *rtMocks.Workspaces
}

func getInstance(t testing.TB) (*realtime.Resources, *mocks) {
	t.Helper()
	m := &mocks{
		origins:    rtMocks.NewOriginChecker(t),
		realtime:   rtMocks.NewRealtime(t),
		workspaces: rtMocks.NewWorkspaces(t),
	}
	return realtime.New(m.realtime, m.workspaces, m.origins, zap.NewNop()), m
}
