package realtime_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/realtime"
	rtMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/realtime"
)

type mocks struct {
	changes    *rtMocks.Changes
	origins    *rtMocks.OriginChecker
	realtime   *rtMocks.Realtime
	workspaces *rtMocks.Workspaces
}

func getInstance(t testing.TB) (*realtime.Resources, *mocks) {
	t.Helper()
	m := &mocks{
		changes:    rtMocks.NewChanges(t),
		origins:    rtMocks.NewOriginChecker(t),
		realtime:   rtMocks.NewRealtime(t),
		workspaces: rtMocks.NewWorkspaces(t),
	}
	return realtime.New(m.realtime, m.changes, m.workspaces, m.origins, zap.NewNop()), m
}
