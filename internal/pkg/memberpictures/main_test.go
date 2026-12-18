package memberpictures_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/memberpictures"
	"busypeople.tech/server/testhelpers"
	picturesMocks "busypeople.tech/server/testhelpers/mocks/internals/memberpictures"
)

type mocks struct {
	files         *picturesMocks.Files
	workspaces    *picturesMocks.Workspaces
	notifications *picturesMocks.Notifications
	write         pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*memberpictures.Instance, *mocks) {
	t.Helper()
	dbDriver, _, write := testhelpers.GetTestDB(t)
	m := &mocks{
		files:         picturesMocks.NewFiles(t),
		workspaces:    picturesMocks.NewWorkspaces(t),
		notifications: picturesMocks.NewNotifications(t),
		write:         write,
	}
	return memberpictures.New(m.files, m.workspaces, m.notifications, dbDriver, zap.NewNop()), m
}
