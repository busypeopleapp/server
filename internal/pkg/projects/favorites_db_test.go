package projects_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const favoritesMigration = "20261216103505_create_projects_favorites.sql"

func Test_Instance_AddFavorite_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, favoritesMigration)
	s := newTasksSeed(t, tx)
	me, other := s.user(), s.user()
	i, m := getInstance(t)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil)

	group := types.NewIDV7Random()
	s.exec(
		`INSERT INTO projects_groups (id, workspace, name, slug) VALUES ($1, $2, 'G', $3)`,
		group,
		s.ws,
		group.String(),
	)
	// A member through the group only.
	s.exec(`INSERT INTO projects_groups_members ("group", "user") VALUES ($1, $2)`, group, me)
	// Names are unique in a workspace.
	project := func(members ...types.IDV7) types.IDV7 {
		return s.project(types.NewIDV7Random().String(), 0, false, members...)
	}
	grouped := func() types.IDV7 {
		id := project()
		s.exec(`UPDATE projects SET project_group = $1 WHERE id = $2`, group, id)
		return id
	}
	add := func(p, user types.IDV7) error { return i.AddFavorite(t.Context(), p, user, tx) }
	isFavorite := func(p, user types.IDV7) bool {
		var n int
		require.NoError(t, tx.QueryRow(context.Background(),
			`SELECT COUNT(1) FROM projects_favorites WHERE project = $1 AND "user" = $2`, p, user).Scan(&n))
		return n == 1
	}

	var inGroup []types.IDV7
	for range projects.MaxFavoritesPerGroup {
		p := grouped()
		require.NoError(t, add(p, me))
		inGroup = append(inGroup, p)
	}
	sixth := grouped()
	require.ErrorIs(t, add(sixth, me), projects.ErrFavoritesLimitReached)
	require.NoError(t, add(inGroup[0], me), "a favorite again, in a full group")

	// The projects in no group are counted apart, and per user.
	var alone []types.IDV7
	for range projects.MaxFavoritesPerGroup {
		p := project(me, other)
		require.NoError(t, add(p, me))
		alone = append(alone, p)
	}
	seventh := project(me, other)
	require.ErrorIs(t, add(seventh, me), projects.ErrFavoritesLimitReached)
	require.NoError(t, add(seventh, other))

	// A favorite moved into a full group stays; new ones are still refused.
	s.exec(`UPDATE projects SET project_group = $1 WHERE id = $2`, group, alone[0])
	assert.True(t, isFavorite(alone[0], me))
	require.ErrorIs(t, add(sixth, me), projects.ErrFavoritesLimitReached)
	require.NoError(t, add(seventh, me), "the move left room among the projects in no group")

	// A favorite of a project they left does not count.
	s.exec(`DELETE FROM users_projects WHERE project = $1 AND "user" = $2`, alone[1], me)
	require.NoError(t, add(project(me), me))
	require.ErrorIs(t, add(alone[1], me), projects.ErrNotProjectMember)

	// Removing one makes room.
	require.NoError(t, i.RemoveFavorite(t.Context(), inGroup[0], me, tx))
	require.NoError(t, i.RemoveFavorite(t.Context(), inGroup[1], me, tx))
	assert.False(t, isFavorite(inGroup[0], me))
	require.NoError(t, add(sixth, me))

	// Archiving deletes everyone's favorites, of that project only.
	require.NoError(t, repository.New(tx).DeleteProjectFavorites(t.Context(), seventh))
	assert.False(t, isFavorite(seventh, me))
	assert.False(t, isFavorite(seventh, other))
	assert.True(t, isFavorite(sixth, me))
}

func Test_Repository_SelectProjectsFavoriteActivity_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, favoritesMigration)
	s := newTasksSeed(t, tx)
	me, other := s.user(), s.user()
	changed := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	quiet, active, edited := s.project("Quiet", 0, false, me), s.project("Active", 0, false, me),
		s.project("Edited", 0, false, me)
	s.exec(`UPDATE projects SET updated_at = $1 WHERE workspace = $2`, changed, s.ws)
	activity := func(p types.IDV7, at time.Time) {
		s.exec(`INSERT INTO projects_activities ("user", project, subject, subject_id, action, created_at)
			VALUES ($1, $2, 'task', $2, 'create', $3)`, me, p, at)
	}
	activity(active, changed.Add(time.Hour))
	activity(active, changed.Add(3*time.Hour))
	activity(active, changed.Add(2*time.Hour))
	activity(edited, changed.Add(-time.Hour))
	s.exec(`INSERT INTO projects_favorites ("user", project) VALUES ($1, $2), ($3, $4)`, me, quiet, other, active)

	rows, err := repository.New(tx).SelectProjectsFavoriteActivity(t.Context(),
		&repository.SelectProjectsFavoriteActivityParams{UserID: me, Ids: []types.IDV7{quiet, active, edited}})
	require.NoError(t, err)
	require.Len(t, rows, 3)
	for _, r := range rows {
		want := changed
		if r.ID == active {
			want = changed.Add(3 * time.Hour)
		}
		assert.True(t, want.Equal(r.ActiveAt), "%s", r.ActiveAt)
		// Someone else's favorite is not mine.
		assert.Equal(t, r.ID == quiet, r.Favorite)
	}
}
