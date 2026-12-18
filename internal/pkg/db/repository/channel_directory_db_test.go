package repository_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestChannelDirectoryByMembers_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	a, b, c := s.user(), s.user(), s.user()
	ws := s.workspace(a, b, c)
	q := repository.New(tx)
	channel := func(name string, isDefault bool, members ...types.IDV7) {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO chats (id, workspace, kind, visibility, name, is_default)
			VALUES ($1, $2, 'channel', 'public', $3, $4)`, id, ws, name, isDefault)
		for _, m := range members {
			s.exec(`INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, ws, id, m)
		}
	}
	s.exec(`DELETE FROM chats WHERE workspace = $1`, ws) // A trigger or backfill may have added General.
	channel("General", true, a)
	channel("busy", false, a, b, c)
	channel("Alpha", false, a, b)
	channel("beta", false, a, b)
	names := func(byMembers bool) []string {
		t.Helper()
		rows, err := q.SelectChannelDirectory(t.Context(), &repository.SelectChannelDirectoryParams{
			UserID: a, Workspace: ws, ByMembers: byMembers, MaxRows: 10,
		})
		require.NoError(t, err)
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Chat.Name.String)
		}
		return out
	}
	assert.Equal(t, []string{"General", "Alpha", "beta", "busy"}, names(false), "the default first, then by name")
	assert.Equal(t, []string{"busy", "Alpha", "beta", "General"}, names(true), "most members first, then by name")
}
