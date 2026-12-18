package projects_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_SearchTasks(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the words as prefix queries, all and any, and a number", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SearchTasks ").
			WithArgs(int32(20), int32(40), "été:* | 2026:*", ws, "été:* & 2026:*", pgtype.Int8{}, true, true, user).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		found, total, err := i.SearchTasks(t.Context(), projects.Actor{User: user, Workspace: projects.Admin(true)},
			projects.SearchTasksParams{Workspace: ws, Query: "  Été, 2026!", OpenOnly: true, Limit: 20, Offset: 40})
		require.NoError(t, err)
		assert.Empty(t, found)
		assert.Zero(t, total)

		m.read.ExpectQuery("-- name: SearchTasks ").
			WithArgs(int32(5), int32(0), "123:*", ws, "123:*", pgtype.Int8{Int64: 123, Valid: true}, false, false, user).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		_, _, err = i.SearchTasks(t.Context(), projects.Actor{User: user},
			projects.SearchTasksParams{Workspace: ws, Query: "#123", Limit: 5})
		require.NoError(t, err)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("without a word, nothing is looked for", func(t *testing.T) {
		i, _ := getInstance(t)
		_, _, err := i.SearchTasks(t.Context(), projects.Actor{User: user},
			projects.SearchTasksParams{Workspace: ws, Query: " #, ! ", Limit: 5})
		assert.ErrorIs(t, err, projects.ErrInvalidSearch)
	})
}
