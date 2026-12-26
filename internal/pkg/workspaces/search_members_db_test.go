package workspaces_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// membersSearchMigration holds the functions member searches use.
const membersSearchMigration = "20261201140000_add_members_search.sql"

// positionMigration adds the members' positions, which member reads
// return.
const positionMigration = "20261202090000_add_users_workspaces_position.sql"

// seededMember is a user seeded by seedMembers.
type seededMember struct {
	email, first, last, nickname string
	// outside leaves them out of the workspace.
	outside bool
}

// seedMembers creates a workspace and its members (instance-level names),
// and returns the workspace and the users by email.
func seedMembers(t *testing.T, tx pgx.Tx, members ...seededMember) (types.IDV7, map[string]types.IDV7) {
	t.Helper()
	ctx := context.Background()
	ws := types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Search', $2)`, ws, ws.String())
	require.NoError(t, err)
	users := map[string]types.IDV7{}
	for _, m := range members {
		id := types.NewIDV7Random()
		users[m.email] = id
		_, err = tx.Exec(ctx, `INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
			id, m.email)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `INSERT INTO users_names ("user", first_name, last_name, nickname)
			VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, ''))`, id, m.first, m.last, m.nickname)
		require.NoError(t, err)
		if !m.outside {
			_, err = tx.Exec(ctx, `INSERT INTO users_workspaces ("user", workspace, active) VALUES ($1, $2, TRUE)`,
				id, ws)
			require.NoError(t, err)
		}
	}
	return ws, users
}

func Test_Instance_SearchMembers_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, membersSearchMigration, positionMigration, picturesMigration)
	ws, _ := seedMembers(t, tx,
		seededMember{email: "julien@busy.test", first: "Julien", last: "Crouzet"},
		seededMember{email: "jerome@xq.test", first: "Jérôme", last: "Martin", nickname: "Jéjé"},
		seededMember{email: "anne@busy.test", first: "Anne", last: "Abcrou"},
		seededMember{email: "paul@busy.test", first: "Paul", last: "De Crousaz"},
		seededMember{email: "other@busy.test", first: "Julien", last: "Crouzet-Outside", outside: true},
	)
	i, _ := getInstance(t)
	search := func(t *testing.T, text string, order workspaces.MembersOrder) []string {
		t.Helper()
		out, _, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
			Workspace: ws, Text: &text, Order: order, Limit: 20,
		}, tx)
		require.NoError(t, err)
		emails := make([]string, 0, len(out))
		for _, m := range out {
			emails = append(emails, m.Email)
		}
		return emails
	}

	t.Run("each field matches alone", func(t *testing.T) {
		assert.Equal(t, []string{"julien@busy.test"}, search(t, "julien", ""), "first name")
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "martin", ""), "last name")
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "jeje", ""), "nickname")
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "xq.", ""), "email, at 3 characters")
	})

	t.Run("two words matched across two fields, in any order", func(t *testing.T) {
		assert.Equal(t, []string{"julien@busy.test"}, search(t, "julien crou", ""))
		assert.Equal(t, []string{"julien@busy.test"}, search(t, "crou julien", ""))
		assert.Empty(t, search(t, "julien martin", ""))
	})

	t.Run("accents and case are ignored", func(t *testing.T) {
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "JÉRÔME", ""))
		assert.Equal(t, []string{"jerome@xq.test"}, search(t, "Jérô", ""))
	})

	t.Run("a word starting a field, or a word within it, comes first", func(t *testing.T) {
		assert.Equal(t, []string{"julien@busy.test", "paul@busy.test", "anne@busy.test"}, search(t, "crou", ""))
	})

	t.Run("an explicit order wins", func(t *testing.T) {
		assert.Equal(t, []string{"anne@busy.test", "julien@busy.test", "paul@busy.test"},
			search(t, "crou", workspaces.MembersOrderName))
	})
}

func Test_Instance_SearchCallBots_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, membersSearchMigration, positionMigration, picturesMigration)
	const asks = `{"name": "Bot", "scopes": ["calls:read"], "events": ["call.invited"]}`
	bots := []struct {
		email, state, secret, manifest string
		removed                        bool
	}{
		{"joins@bot.test", "active", "s", asks, false},
		{"removed@bot.test", "active", "s", asks, true},
		{"pending@bot.test", "setup_pending", "", asks, false},
		{"deaf@bot.test", "active", "s", `{"name": "Bot", "scopes": ["calls:read"], "events": []}`, false},
		{"unscoped@bot.test", "active", "s", `{"name": "Bot", "scopes": ["tasks:read"], "events": ["call.invited"]}`,
			false},
	}
	members := []seededMember{{email: "ada@busy.test", first: "Ada"}}
	for _, b := range bots {
		members = append(members, seededMember{email: b.email})
	}
	ws, users := seedMembers(t, tx, members...)
	for _, b := range bots {
		_, err := tx.Exec(t.Context(), `UPDATE users SET kind = 'bot' WHERE id = $1`, users[b.email])
		require.NoError(t, err)
		_, err = tx.Exec(
			t.Context(),
			`INSERT INTO integrations (workspace, bot, manifest_url, handle, manifest,
			manifest_digest, state, secret_hash, removed_at)
			VALUES ($1, $2, $3, $4, $5, 'x', $6, NULLIF($7::TEXT, '')::BYTEA, CASE WHEN $8 THEN NOW() END)`,
			ws,
			users[b.email],
			"https://bot.example.com/"+b.email,
			b.email[:4],
			b.manifest,
			b.state,
			b.secret,
			b.removed,
		)
		require.NoError(t, err, b.email)
	}
	i, _ := getInstance(t)
	out, total, err := i.SearchMembers(t.Context(), workspaces.SearchMembersParams{
		Workspace: ws, CallBots: true, Limit: 20,
	}, tx)
	require.NoError(t, err)
	require.Len(t, out, 1)
	assert.Equal(t, int64(1), total)
	assert.Equal(t, users["joins@bot.test"], out[0].UserID)
}

func Test_Instance_MemberPosition_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, membersSearchMigration, positionMigration, picturesMigration)
	ws, users := seedMembers(t, tx,
		seededMember{email: "camille@busy.test", first: "Camille", last: "Durand"},
		seededMember{email: "paul@busy.test", first: "Paul", last: "Martin"},
	)
	camille := users["camille@busy.test"]
	q := repository.New(tx)

	n, err := q.SetUserWorkspacePosition(t.Context(), &repository.SetUserWorkspacePositionParams{
		Position: db.FromString("Head of sales"), UserID: camille, Workspace: ws,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	i, _ := getInstance(t)
	text := "sales"
	out, _, err := i.SearchMembers(
		t.Context(),
		workspaces.SearchMembersParams{Workspace: ws, Text: &text, Limit: 20},
		tx,
	)
	require.NoError(t, err)
	require.Len(t, out, 1, "the position matches the search")
	assert.Equal(t, camille, out[0].UserID)
	assert.Equal(t, "Head of sales", *out[0].Position)

	t.Run("a position on several lines or padded is refused", func(t *testing.T) {
		for _, bad := range []string{"Head\nof sales", " Designer", ""} {
			_, errExec := tx.Exec(t.Context(), `SAVEPOINT s`)
			require.NoError(t, errExec)
			_, errExec = tx.Exec(
				t.Context(),
				`UPDATE users_workspaces SET position = $1 WHERE "user" = $2`,
				bad,
				camille,
			)
			require.Error(t, errExec, bad)
			_, errExec = tx.Exec(t.Context(), `ROLLBACK TO SAVEPOINT s`)
			require.NoError(t, errExec)
		}
	})
}

// picturesMigration adds the members' pictures, which member reads
// select.
const picturesMigration = "20261203142450_add_member_pictures.sql"

func Test_Instance_MemberPicture_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, membersSearchMigration, positionMigration, picturesMigration)
	ws, users := seedMembers(t, tx, seededMember{email: "camille@busy.test", first: "Camille", last: "Durand"})
	camille := users["camille@busy.test"]
	q := repository.New(tx)

	file := func(t *testing.T) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		_, err := tx.Exec(t.Context(), `INSERT INTO storages (id, "type", name) VALUES ($1, 'local', $2)
			ON CONFLICT DO NOTHING`, ws, ws.String())
		require.NoError(t, err)
		_, err = tx.Exec(
			t.Context(),
			`INSERT INTO files (id, workspace, storage, name, mime_type, "path", profile_picture)
			VALUES ($1, $2, $3, 'p.jpg', 'image/jpeg', $4, TRUE)`,
			id,
			ws,
			ws,
			id.String(),
		)
		require.NoError(t, err)
		return id
	}
	first, second := file(t), file(t)

	previous, err := q.SetUserWorkspacePicture(t.Context(), &repository.SetUserWorkspacePictureParams{
		Picture: types.NewNullIDV7FromIDV7(
			&first,
		),
		PictureColor: db.FromString("#336699"),
		UserID:       camille,
		Workspace:    ws,
	})
	require.NoError(t, err)
	assert.False(t, previous.Valid, "no picture before")

	previous, err = q.SetUserWorkspacePicture(t.Context(), &repository.SetUserWorkspacePictureParams{
		Picture: types.NewNullIDV7FromIDV7(
			&second,
		),
		PictureColor: db.FromString("#aabbcc"),
		UserID:       camille,
		Workspace:    ws,
	})
	require.NoError(t, err)
	assert.Equal(t, first, previous.IDV7, "the picture replaced")

	row, err := q.SelectWorkspaceMember(
		t.Context(),
		&repository.SelectWorkspaceMemberParams{ID: camille, Workspace: ws},
	)
	require.NoError(t, err)
	assert.Equal(t, second, row.Picture.IDV7)
	assert.Equal(t, "#aabbcc", row.PictureColor.String)

	_, err = tx.Exec(t.Context(), `DELETE FROM files WHERE id = $1`, second)
	require.NoError(t, err)
	row, err = q.SelectWorkspaceMember(t.Context(), &repository.SelectWorkspaceMemberParams{ID: camille, Workspace: ws})
	require.NoError(t, err)
	assert.False(t, row.Picture.Valid, "deleting the file clears the picture")

	_, err = q.SetUserWorkspacePicture(t.Context(), &repository.SetUserWorkspacePictureParams{
		UserID: types.NewIDV7Random(), Workspace: ws,
	})
	require.ErrorIs(t, err, pgx.ErrNoRows, "not a member")
}
