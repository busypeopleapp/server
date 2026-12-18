package handlers_test

import (
	"testing"

	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/mailing/handlers"
	handlersMocks "busypeople.tech/server/testhelpers/mocks/internals/mailing/handlers"
)

type mocks struct {
	broker     *handlersMocks.Broker
	lc         *fxtest.Lifecycle
	mailing    *handlersMocks.Mailing
	projects   *handlersMocks.Projects
	users      *handlersMocks.Users
	workspaces *handlersMocks.Workspaces
}

func getInstance(t testing.TB) *mocks {
	t.Helper()

	m := &mocks{
		broker:     handlersMocks.NewBroker(t),
		lc:         fxtest.NewLifecycle(t),
		mailing:    handlersMocks.NewMailing(t),
		projects:   handlersMocks.NewProjects(t),
		users:      handlersMocks.NewUsers(t),
		workspaces: handlersMocks.NewWorkspaces(t),
	}

	i := handlers.New(
		m.broker,
		m.mailing,
		m.projects,
		m.users,
		m.workspaces,
		zap.NewNop(),
	)
	handlers.RegisterHooks(m.lc, i)

	return m
}
