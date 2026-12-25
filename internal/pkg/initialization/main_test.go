package initialization_test

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/initialization"
	"busypeople.tech/server/testhelpers"
	initMocks "busypeople.tech/server/testhelpers/mocks/internals/initialization"
)

type mocks struct {
	auth       *initMocks.Auth
	callNodes  *initMocks.CallNodes
	mailing    *initMocks.Mailing
	read       pgxmock.PgxConnIface
	settings   *initMocks.Settings
	storage    *initMocks.Storage
	users      *initMocks.Users
	workspaces *initMocks.Workspaces
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB, stdin string) (*initialization.I, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	authMock := initMocks.NewAuth(t)
	callNodesMock := initMocks.NewCallNodes(t)
	mailingMock := initMocks.NewMailing(t)
	settingsMock := initMocks.NewSettings(t)
	storageMock := initMocks.NewStorage(t)
	usersMock := initMocks.NewUsers(t)
	workspacesMock := initMocks.NewWorkspaces(t)

	t.Cleanup(func() {
		settingsMock.AssertExpectations(t)
		workspacesMock.AssertExpectations(t)
	})

	instance := &initialization.I{
		Auth:       authMock,
		CallNodes:  callNodesMock,
		DB:         dbDriver,
		Logger:     zap.NewNop(),
		Mailing:    mailingMock,
		Settings:   settingsMock,
		Storage:    storageMock,
		Users:      usersMock,
		Workspaces: workspacesMock,
		Reader:     bufio.NewReader(strings.NewReader(stdin)),
		Writer:     io.Discard,
		PromptPassword: func(_ int) ([]byte, error) {
			return []byte("testpassword123!"), nil
		},
	}

	return instance, &mocks{
		auth:       authMock,
		callNodes:  callNodesMock,
		mailing:    mailingMock,
		read:       readMock,
		settings:   settingsMock,
		storage:    storageMock,
		users:      usersMock,
		workspaces: workspacesMock,
		write:      writeMock,
	}
}
