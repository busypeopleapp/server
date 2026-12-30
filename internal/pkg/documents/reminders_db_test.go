package documents_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const reminderDescriptionMigration = "20261230093749_add_reminders_description.sql"

// seedReminderOwner adds a workspace and a user for reminders, and returns
// both.
func seedReminderOwner(t *testing.T, tx pgx.Tx) (types.IDV7, types.IDV7) {
	t.Helper()
	workspace, user := types.NewIDV7Random(), types.NewIDV7Random()
	_, err := tx.Exec(t.Context(), `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`,
		workspace, workspace.String())
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		user, user.String()+"@busy.test")
	require.NoError(t, err)
	return workspace, user
}

func Test_ReminderDescriptionMigration_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ws, user := seedReminderOwner(t, tx)
	insert := func(note string) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		_, err := tx.Exec(t.Context(), `INSERT INTO documents_reminders
			(id, workspace, "user", mention_key, remind_date, source, note, created_by)
			VALUES ($1, $2, $3, '', '2099-01-04', 'note', $4, $3)`, id, ws, user, note)
		require.NoError(t, err)
		return id
	}
	notes := longNotes()
	ids := make([]types.IDV7, len(notes))
	for n, l := range notes {
		ids[n] = insert(l.raw)
	}
	short := insert("Call Bob\nand Ann")
	if !testhelpers.RunMigration(t, tx, reminderDescriptionMigration) {
		t.Skip("the migration is applied: it is tested while it is not")
	}
	read := func(id types.IDV7) (string, *string) {
		t.Helper()
		var note string
		var description *string
		require.NoError(t, tx.QueryRow(t.Context(),
			`SELECT note, description FROM documents_reminders WHERE id = $1`, id).Scan(&note, &description))
		return note, description
	}
	for n, l := range notes {
		note, description := read(ids[n])
		assert.Equal(t, l.note, note, l.name)
		require.NotNil(t, description, l.name)
		assert.Equal(t, l.description, *description, l.name)
	}
	note, description := read(short)
	assert.Equal(t, "Call Bob\nand Ann", note)
	assert.Nil(t, description)

	// The server of the version before still writes its longer notes.
	insert(notes[0].raw)

	testhelpers.RunMigrationDown(t, tx, reminderDescriptionMigration)
	require.NoError(
		t,
		tx.QueryRow(t.Context(), `SELECT note FROM documents_reminders WHERE id = $1`, ids[2]).Scan(&note),
	)
	assert.Equal(t, notes[2].raw, note, "a cut note is whole again")
}

func Test_ReminderQueries_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, reminderDescriptionMigration)
	q := repository.New(tx)
	ws, user := seedReminderOwner(t, tx)
	_, other := seedReminderOwner(t, tx)
	day := time.Date(2099, 1, 4, 0, 0, 0, 0, time.UTC)
	id, err := q.InsertSetReminder(t.Context(), &repository.InsertSetReminderParams{
		Workspace: ws, User: user, RemindDate: db.FromDate(day), Zone: db.FromString("Europe/Paris"),
		Source: repository.DocumentReminderSourceNote, Note: db.FromString("Call Bob"),
		Description: db.FromString("About\nthe launch"), CreatedBy: types.NewNullIDV7FromIDV7(&user),
	})
	require.NoError(t, err)
	read := func(viewer types.IDV7) (*repository.SelectReachableReminderRow, error) {
		return q.SelectReachableReminder(t.Context(), &repository.SelectReachableReminderParams{
			ID: id, Workspace: ws, Viewer: viewer, WorkspaceZone: "UTC",
		})
	}
	_, err = read(other)
	require.True(t, db.IsErrNotFound(err), "another member's")

	change := func(p repository.UpdateSetReminderParams) int64 {
		t.Helper()
		p.ID, p.Workspace = id, ws
		n, errChange := q.UpdateSetReminder(t.Context(), &p)
		require.NoError(t, errChange)
		return n
	}
	assert.Zero(t, change(repository.UpdateSetReminderParams{User: other, Note: db.FromString("x")}))
	assert.Equal(
		t,
		int64(1),
		change(repository.UpdateSetReminderParams{User: user, RemindDate: db.FromDate(day.AddDate(0, 0, 1))}),
	)
	r, err := read(user)
	require.NoError(t, err)
	assert.Equal(t, "Call Bob", r.Note.String, "what is not given stays")
	assert.Equal(t, "About\nthe launch", r.Description.String)
	assert.Equal(t, "Europe/Paris", r.Zone.String)
	assert.Equal(t, 5, r.RemindDate.Time.Day())

	empty := db.FromStringPTR(new(""))
	assert.Equal(t, int64(1), change(repository.UpdateSetReminderParams{User: user, Description: empty, Zone: empty}))
	r, err = read(user)
	require.NoError(t, err)
	assert.False(t, r.Description.Valid)
	assert.False(t, r.Zone.Valid)

	require.NoError(t, q.MarkReminderSent(t.Context(), id))
	assert.Zero(t, change(repository.UpdateSetReminderParams{User: user, Note: db.FromString("x")}), "once sent")
}
