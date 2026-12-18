package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// expectFavoriteChecks expects the lock of the project and the read of the
// user's membership.
func expectFavoriteChecks(m mocks, ws, project, user types.IDV7, archivedAt pgtype.Timestamptz, member bool) {
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: LockProjectForFavorite").WithArgs(project).
		WillReturnRows(pgxmock.NewRows([]string{"workspace", "project_group", "archived_at"}).
			AddRow(ws, types.NullIDV7{}, archivedAt))
	membership := m.write.ExpectQuery("-- name: SelectUserProjectInfos").WithArgs(user, project)
	if !member {
		membership.WillReturnError(pgx.ErrNoRows)
		return
	}
	membership.WillReturnRows(
		memberInfosRow(m.write, project, user, time.Now(), projects.Membership{Direct: true}),
	)
}

// expectFavoriteRoom expects the user's lock and the count of their
// favorites in the project's group.
func expectFavoriteRoom(m mocks, ws, project, user types.IDV7, favorite bool, others int64) {
	m.write.ExpectExec("-- name: LockUserProjectFavorites").WithArgs(user).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	m.write.ExpectQuery("-- name: SelectProjectFavoriteRoom").
		WithArgs(project, user, ws, types.NullIDV7{}).
		WillReturnRows(pgxmock.NewRows([]string{"favorite", "others"}).AddRow(favorite, others))
}

// expectFavoritesChanged expects the message for the user's own sockets.
func expectFavoritesChanged(m mocks, ws, project, user types.IDV7, favorite bool) {
	m.broker.On("Publish", mock.Anything, broker.ChannelProjects, &messages.ProjectsFavoritesChanged{
		WorkspaceID: ws, UserID: user, ProjectID: project, Favorite: favorite,
	}, mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

func Test_Instance_AddFavorite(t *testing.T) {
	ws, project, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("adds it and tells the user's sockets", func(t *testing.T) {
		i, m := getInstance(t)
		expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, true)
		expectFavoriteRoom(m, ws, project, user, false, projects.MaxFavoritesPerGroup-1)
		m.write.ExpectExec("-- name: InsertProjectFavorite").WithArgs(user, project).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectFavoritesChanged(m, ws, project, user, true)
		m.write.ExpectCommit()
		require.NoError(t, i.AddFavorite(t.Context(), project, user))
	})

	t.Run("refused in a full group", func(t *testing.T) {
		i, m := getInstance(t)
		expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, true)
		expectFavoriteRoom(m, ws, project, user, false, projects.MaxFavoritesPerGroup)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddFavorite(t.Context(), project, user), projects.ErrFavoritesLimitReached)
	})

	t.Run("a favorite again does nothing, even in a full group", func(t *testing.T) {
		i, m := getInstance(t)
		expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, true)
		expectFavoriteRoom(m, ws, project, user, true, projects.MaxFavoritesPerGroup)
		m.write.ExpectRollback()
		require.NoError(t, i.AddFavorite(t.Context(), project, user))
	})

	t.Run("unknown project", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: LockProjectForFavorite").WithArgs(project).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddFavorite(t.Context(), project, user), projects.ErrNoSuchProject)
	})
}

func Test_Instance_Favorites_refused(t *testing.T) {
	ws, project, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	for name, remove := range map[string]bool{"add": false, "remove": true} {
		change := func(i *projects.Instance) error {
			if remove {
				return i.RemoveFavorite(t.Context(), project, user)
			}
			return i.AddFavorite(t.Context(), project, user)
		}
		t.Run(name+": not a member", func(t *testing.T) {
			i, m := getInstance(t)
			expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, false)
			m.write.ExpectRollback()
			require.ErrorIs(t, change(i), projects.ErrNotProjectMember)
		})
		t.Run(name+": archived", func(t *testing.T) {
			i, m := getInstance(t)
			expectFavoriteChecks(m, ws, project, user, db.FromTime(time.Now()), true)
			m.write.ExpectRollback()
			require.ErrorIs(t, change(i), projects.ErrProjectArchived)
		})
	}
}

func Test_Instance_RemoveFavorite(t *testing.T) {
	ws, project, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("removes it and tells the user's sockets", func(t *testing.T) {
		i, m := getInstance(t)
		expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, true)
		m.write.ExpectExec("-- name: DeleteProjectFavorite").WithArgs(user, project).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectFavoritesChanged(m, ws, project, user, false)
		m.write.ExpectCommit()
		require.NoError(t, i.RemoveFavorite(t.Context(), project, user))
	})

	t.Run("not a favorite does nothing", func(t *testing.T) {
		i, m := getInstance(t)
		expectFavoriteChecks(m, ws, project, user, pgtype.Timestamptz{}, true)
		m.write.ExpectExec("-- name: DeleteProjectFavorite").WithArgs(user, project).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectRollback()
		require.NoError(t, i.RemoveFavorite(t.Context(), project, user))
	})
}

func Test_Instance_MyProjects(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC().Truncate(time.Second)
	expectList := func(m mocks, ids ...types.IDV7) {
		rows := m.read.NewRows(append(append([]string{}, testhelpers.ProjectColumns...),
			"member_count", "admin_count", "opened_tasks_count"))
		for _, id := range ids {
			rows.AddRow(
				id,
				"P",
				pgtype.Text{},
				ws,
				now,
				now.Add(-24*time.Hour),
				pgtype.Text{},
				false,
				"p",
				false,
				false,
				pgtype.Int2{},
				pgtype.Int4{},
				pgtype.Date{},
				int32(1),
				nil,
				nil,
				false,
				int64(1),
				int64(1),
				int64(0),
			)
		}
		m.read.ExpectQuery("-- name: SelectUserProjectsInWorkspace").WithArgs(user, ws).WillReturnRows(rows)
	}

	t.Run("favorites first, then the latest active, then by id", func(t *testing.T) {
		i, m := getInstance(t)
		first, second := types.NewIDV7Random(), types.NewIDV7Random()
		if first.String() > second.String() {
			first, second = second, first
		}
		old, recent, oldFavorite, recentFavorite, deleted := types.NewIDV7Random(), types.NewIDV7Random(),
			types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		ids := []types.IDV7{second, old, deleted, oldFavorite, recent, first, recentFavorite}
		expectList(m, ids...)
		expectCacheUserProjects(t, m.store, user, ws, nil)
		m.read.ExpectQuery("-- name: SelectProjectsFavoriteActivity").WithArgs(user, ids).
			WillReturnRows(pgxmock.NewRows([]string{"id", "favorite", "active_at"}).
				AddRow(second, false, now.Add(-2*time.Hour)).
				AddRow(old, false, now.Add(-3*time.Hour)).
				AddRow(oldFavorite, true, now.Add(-9*time.Hour)).
				AddRow(recent, false, now).
				AddRow(first, false, now.Add(-2*time.Hour)).
				AddRow(recentFavorite, true, now.Add(-8*time.Hour)))

		list, err := i.MyProjects(t.Context(), user, ws)
		require.NoError(t, err)
		got := make([]types.IDV7, 0, len(list))
		for _, p := range list {
			got = append(got, p.ID())
			assert.Equal(t, p.ID() == oldFavorite || p.ID() == recentFavorite, p.Favorite)
		}
		// A project deleted since the list was cached keeps its last change.
		assert.Equal(t, []types.IDV7{recentFavorite, oldFavorite, recent, first, second, old, deleted}, got)
		assert.Equal(t, now, list[2].ActiveAt)
	})

	t.Run("no project reads nothing more", func(t *testing.T) {
		i, m := getInstance(t)
		expectList(m)
		expectCacheUserProjects(t, m.store, user, ws, nil)
		list, err := i.MyProjects(t.Context(), user, ws)
		require.NoError(t, err)
		assert.Empty(t, list)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		expectList(m, id)
		expectCacheUserProjects(t, m.store, user, ws, nil)
		m.read.ExpectQuery("-- name: SelectProjectsFavoriteActivity").WithArgs(user, []types.IDV7{id}).
			WillReturnError(assert.AnError)
		_, err := i.MyProjects(t.Context(), user, ws)
		require.ErrorIs(t, err, db.ErrDB)
	})
}
