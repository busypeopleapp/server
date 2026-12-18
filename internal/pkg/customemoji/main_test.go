package customemoji_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/testhelpers"
	emojiMocks "busypeople.tech/server/testhelpers/mocks/internals/customemoji"
)

var emojiColumns = []string{
	"id", "workspace", "shortcode", "file", "created_by", "created_at", "deleted_at", "deleted_by",
}

type mocks struct {
	files         *emojiMocks.Files
	workspaces    *emojiMocks.Workspaces
	settings      *emojiMocks.Settings
	broker        *emojiMocks.Broker
	notifications *emojiMocks.Notifications
	chats         *emojiMocks.Reactions
	comments      *emojiMocks.Reactions
	read          pgxmock.PgxConnIface
	write         pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*customemoji.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		files:         emojiMocks.NewFiles(t),
		workspaces:    emojiMocks.NewWorkspaces(t),
		settings:      emojiMocks.NewSettings(t),
		broker:        emojiMocks.NewBroker(t),
		notifications: emojiMocks.NewNotifications(t),
		chats:         emojiMocks.NewReactions(t),
		comments:      emojiMocks.NewReactions(t),
		read:          read,
		write:         write,
	}
	t.Cleanup(func() {
		if err := read.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		if err := write.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	return customemoji.New(
		m.files, m.workspaces, m.settings, m.broker, m.notifications, m.chats, m.comments, dbDriver, zap.NewNop(),
	), m
}

// emojiRows returns the rows of emoji.
func emojiRows(rows ...*repository.WorkspacesEmoji) *pgxmock.Rows {
	r := pgxmock.NewRows(emojiColumns)
	for _, e := range rows {
		r.AddRow(e.ID, e.Workspace, e.Shortcode, e.File, e.CreatedBy, e.CreatedAt, e.DeletedAt, e.DeletedBy)
	}
	return r
}

// testNow is the creation date of the test emoji.
var testNow = time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)

// testDeletedAt is the deletion date of a test tombstone.
func testDeletedAt() pgtype.Timestamptz {
	return db.FromTime(testNow.Add(time.Hour))
}
