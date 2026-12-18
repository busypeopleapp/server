package workspaces_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_MarkInvited(t *testing.T) {
	membership := []string{
		"user",
		"workspace",
		"active",
		"added_on",
		"is_admin",
		"invited_at",
		"position",
		"picture",
		"picture_color",
	}

	t.Run("records the invitation", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectQuery("-- name: MarkUserWorkspaceInvited").
			WithArgs(userID, wsID, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"invited_at"}).AddRow(db.FromTime(time.Now())))

		require.NoError(t, i.MarkInvited(t.Context(), wsID, userID))
	})

	t.Run("too soon tells when the next one can be sent", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		last := time.Now().Add(-20 * time.Minute).Truncate(time.Second)
		m.write.ExpectQuery("-- name: MarkUserWorkspaceInvited").
			WithArgs(userID, wsID, pgxmock.AnyArg()).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, wsID).
			WillReturnRows(pgxmock.NewRows(membership).AddRow(userID, wsID, true, time.Now(), false, db.FromTime(last), pgtype.Text{}, nil, nil))

		err := i.MarkInvited(t.Context(), wsID, userID)
		require.ErrorIs(t, err, workspaces.ErrInvitationTooSoon)
		var tooSoon *workspaces.InvitationTooSoonError
		require.ErrorAs(t, err, &tooSoon)
		assert.Equal(t, last.Add(workspaces.InvitationInterval), tooSoon.Next)
	})

	t.Run("a removed member is not a member", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectQuery("-- name: MarkUserWorkspaceInvited").
			WithArgs(userID, wsID, pgxmock.AnyArg()).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, wsID).
			WillReturnRows(pgxmock.NewRows(membership).
				AddRow(userID, wsID, false, time.Now(), false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil))

		require.ErrorIs(t, i.MarkInvited(t.Context(), wsID, userID), workspaces.ErrNotMember)
	})
}
