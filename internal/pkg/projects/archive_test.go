package projects_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_SetArchived(t *testing.T) {
	archivedRow := func(m mocks, pid, wsID types.IDV7, at pgtype.Timestamptz) {
		now := time.Now().UTC()
		m.write.ExpectQuery("-- name: SetProjectArchived").
			WithArgs(pid, at.Valid).
			WillReturnRows(m.write.NewRows(testhelpers.ProjectColumns).
				AddRow(pid, "P", pgtype.Text{}, wsID, now, now, pgtype.Text{}, false, "p", false, false,
					pgtype.Int2{}, pgtype.Int4{}, pgtype.Date{}, int32(1), at, nil, false))
	}

	for name, archived := range map[string]bool{"archives": true, "unarchives": false} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			pid, wsID, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
			at := pgtype.Timestamptz{}
			if archived {
				at = db.FromTime(time.Now())
			}

			member := types.NewIDV7Random()
			m.write.ExpectBegin()
			archivedRow(m, pid, wsID, at)
			m.write.ExpectQuery("-- name: SelectProjectMemberIDs").WithArgs(pid).
				WillReturnRows(m.write.NewRows([]string{"user"}).AddRow(member))
			if archived {
				m.write.ExpectExec("-- name: DeleteProjectFavorites").WithArgs(pid).
					WillReturnResult(pgxmock.NewResult("DELETE", 2))
			}
			expectBrokerProjectUpdated(t, m, pid, wsID)
			expectAdminLogProjectUpdated(t, m, pid, &actor)
			m.write.ExpectCommit()
			m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", pid.String())).Return().Once()
			// The member's cached project list shows the archived state.
			m.store.On("Delete", mock.Anything, fmt.Sprintf("user_projects:%s:%s", member, wsID)).Return().Once()
			testhelpers.ExpectCacheGetProject(t, m.store, m.read, pid)

			count := testhelpers.WatchMetric(t, "bp_projects_projects_archived_total")
			p, err := i.SetArchived(t.Context(), pid, archived, &actor)
			require.NoError(t, err)
			assert.Equal(t, pid, p.ID())
			if archived {
				count(1)
			} else {
				count(0)
			}
		})
	}

	t.Run("unknown project", func(t *testing.T) {
		i, m := getInstance(t)
		pid := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetProjectArchived").WithArgs(pid, true).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.SetArchived(t.Context(), pid, true, nil)
		require.ErrorIs(t, err, projects.ErrNoSuchProject)
	})
}
