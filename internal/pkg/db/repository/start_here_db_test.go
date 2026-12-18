package repository_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestStartHere_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261201180000_create_documents_start_here.sql")
	s := seed{t, tx}
	admin, me := s.user(), s.user()
	ws := s.workspace(admin, me)
	q := repository.New(tx)
	// page adds a page, shared with the workspace's members unless
	// restricted.
	page := func(name string, restricted bool) types.IDV7 {
		id := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, created_by)
			VALUES ($1, $2, $3, 'page', $4, $5)`, id, name, ws, restricted, admin)
		if !restricted {
			s.exec(`INSERT INTO documents_acl (workspace, document, principal, level)
				VALUES ($1, $2, 'workspace_members', 'view')`, ws, id)
		}
		return id
	}
	pin := func(id types.IDV7, limit int32) bool {
		t.Helper()
		pinned, err := q.PinStartHere(t.Context(), &repository.PinStartHereParams{
			Workspace: ws, Document: id, PinnedBy: types.NewNullIDV7FromIDV7(&admin), Max: limit,
		})
		require.NoError(t, err)
		return pinned.Bool
	}
	list := func(all bool) []string {
		t.Helper()
		rows, err := q.SelectStartHere(t.Context(), &repository.SelectStartHereParams{
			Workspace: ws, Viewer: me, AllVisible: all,
		})
		require.NoError(t, err)
		names := make([]string, 0, len(rows))
		for _, r := range rows {
			names = append(names, r.Name)
		}
		return names
	}

	welcome, handbook, secret := page("Welcome", false), page("Handbook", false), page("Secret", true)
	require.True(t, pin(welcome, 50))
	require.True(t, pin(secret, 50))
	require.True(t, pin(handbook, 50))
	require.True(t, pin(welcome, 50), "pinned already: stays where it is")

	t.Run("in pin order, a restricted page hidden from those without access", func(t *testing.T) {
		assert.Equal(t, []string{"Welcome", "Handbook"}, list(false))
		assert.Equal(t, []string{"Welcome", "Secret", "Handbook"}, list(true), "a workspace admin sees it")
	})

	t.Run("a trashed page leaves the list, and comes back when restored", func(t *testing.T) {
		s.exec(`UPDATE documents SET trashed_at = $1 WHERE id = $2`, time.Now(), welcome)
		assert.Equal(t, []string{"Handbook"}, list(false))
		s.exec(`UPDATE documents SET trashed_at = NULL WHERE id = $1`, welcome)
		assert.Equal(t, []string{"Welcome", "Handbook"}, list(false))
	})

	t.Run("reordered", func(t *testing.T) {
		require.NoError(t, q.SetStartHereOrder(t.Context(), &repository.SetStartHereOrderParams{
			Workspace: ws, Documents: []types.IDV7{handbook, secret, welcome},
		}))
		assert.Equal(t, []string{"Handbook", "Welcome"}, list(false))
	})

	t.Run("the limit refuses a new page, not one pinned already", func(t *testing.T) {
		extra := page("Extra", false)
		assert.False(t, pin(extra, 3))
		assert.True(t, pin(handbook, 3))
	})
}
