package workspaces_test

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

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// expectBotNameUpsert expects the bot's name written as its first name,
// and the names cache entry dropped.
func expectBotNameUpsert(m mocks, wsID, botID types.IDV7, name string) {
	wsNullID := types.NewNullIDV7FromIDV7(&wsID)
	m.write.ExpectQuery("-- name: UpsertUserNames").
		WithArgs(
			botID, wsNullID,
			pgtype.Text{}, db.FromString(name), pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
			pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{},
		).
		WillReturnRows(pgxmock.NewRows([]string{
			"user", "workspace", "title", "first_name", "middle_name", "last_name", "nickname",
		}).AddRow(botID, wsNullID, pgtype.Text{}, db.FromString(name), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}))
	m.store.On("Delete", mock.Anything, fmt.Sprintf("user:user_names:%s:%s", botID.String(), wsID.String())).
		Return().Once()
}

func Test_Instance_AddBot(t *testing.T) {
	t.Run("adds the bot, names it and logs it, without welcoming it", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, botID, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(botID, wsID, false, pgtype.Timestamptz{}).
			WillReturnRows(m.write.NewRows([]string{
				"user",
				"workspace",
				"active",
				"added_on",
				"is_admin",
				"invited_at",
				"position",
				"picture",
				"picture_color",
			}).AddRow(botID, wsID, true, time.Now(), false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil))
		expectBotNameUpsert(m, wsID, botID, "Helper")
		// Not a WorkspaceAddedMember, which welcomes a person.
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg *messages.WorkspaceAddedBot) bool {
			return msg.WorkspaceID == wsID && msg.UserID == botID
		}), mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
		expectAdminLogWorkspaceMember(t, m, wsID, botID, true, &actor)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("workspace_member_infos:%s:%s", botID.String(), wsID.String())).
			Return().Once()

		err := i.AddBot(t.Context(), workspaces.AddBotParams{
			Workspace: wsID, User: botID, Name: " Helper ", Actor: &actor,
		})
		require.NoError(t, err)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("nothing is added when the message cannot be published", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, botID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: AddUserWorkspace").
			WithArgs(botID, wsID, false, pgtype.Timestamptz{}).
			WillReturnError(pgx.ErrNoRows)
		expectBotNameUpsert(m, wsID, botID, "Helper")
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
			Return(types.IDV7{}, assert.AnError).
			Once()
		m.write.ExpectRollback()

		err := i.AddBot(t.Context(), workspaces.AddBotParams{Workspace: wsID, User: botID, Name: "Helper"})
		require.ErrorIs(t, err, assert.AnError)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("an empty name is refused before any write", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.AddBot(t.Context(), workspaces.AddBotParams{
			Workspace: types.NewIDV7Random(), User: types.NewIDV7Random(), Name: "  ",
		})
		var nameErr *workspaces.MemberNameError
		require.ErrorAs(t, err, &nameErr)
		require.Equal(t, "first_name", nameErr.Field)
		require.ErrorIs(t, err, workspaces.ErrInvalidMemberName)
	})
}

func Test_Instance_RenameBot(t *testing.T) {
	t.Run("renames the bot and tells the sockets", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, botID := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectBotNameUpsert(m, wsID, botID, "Helper")
		m.write.ExpectQuery("-- name: SelectWorkspaceMember :one").WithArgs(botID, wsID).
			WillReturnRows(m.write.NewRows(memberSingleColumns).AddRow(botID, "bot@x.test", pgtype.Text{}, false,
				time.Now(), time.Now(), true, nil, nil, repository.UserKindBot, false, time.Now(), true,
				pgtype.Text{}, db.FromString("Helper"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
				pgtype.Text{}, nil, nil))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg *messages.WorkspaceMemberUpdated) bool {
			return msg.WorkspaceID == wsID && msg.UserID == botID && msg.FirstName == "Helper"
		}), mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
		m.write.ExpectCommit()

		require.NoError(t, i.RenameBot(t.Context(), wsID, botID, "Helper"))
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}
