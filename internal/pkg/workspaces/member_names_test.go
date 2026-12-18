package workspaces_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_UpdateMember(t *testing.T) {
	t.Run("sets, clears and leaves names", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := testhelpers.GetTestDBWorkspace(t).ID
		userID := types.NewIDV7Random()
		wsNullID := types.NewNullIDV7FromIDV7(&wsID)

		testhelpers.ExpectCacheGetWorkspace(t, m.store, m.read, wsID)
		m.read.ExpectQuery("-- name: SelectUserWorkspaceInfos").
			WithArgs(userID, wsID).
			WillReturnRows(pgxmock.NewRows([]string{"user", "workspace", "active", "added_on", "is_admin", "invited_at", "position", "picture", "picture_color"}).
				AddRow(userID, wsID, true, pgtype.Timestamptz{}.Time, false, pgtype.Timestamptz{}, pgtype.Text{}, nil, nil),
			)
		expectCacheMemberInfos(t, m.store, userID, wsID, nil)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpsertUserNames").
			WithArgs(
				userID, wsNullID,
				db.FromString("Dr"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{},
				pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, pgtype.Bool{}, db.FromBool(true),
			).
			WillReturnRows(pgxmock.NewRows([]string{
				"user", "workspace", "title", "first_name", "middle_name", "last_name", "nickname",
			}).AddRow(userID, wsNullID, db.FromString("Dr"), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}))
		m.store.On("Delete", mock.Anything, fmt.Sprintf("user:user_names:%s:%s", userID.String(), wsID.String())).
			Return().Once()
		m.write.ExpectExec("-- name: SetUserWorkspacePosition").
			WithArgs(db.FromString("Head of sales"), userID, wsID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: SelectWorkspaceMember :one").WithArgs(userID, wsID).
			WillReturnRows(m.write.NewRows(memberSingleColumns).AddRow(userID, "a@x.test", pgtype.Text{}, false,
				time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson, false, time.Now(), true,
				db.FromString("Dr"), db.FromString("Ada"), pgtype.Text{}, db.FromString("Lovelace"), pgtype.Text{},
				db.FromString("Head of sales"), nil, nil))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat, mock.MatchedBy(func(msg *messages.WorkspaceMemberUpdated) bool {
			return msg.UserID == userID && msg.Title == "Dr" && *msg.Position == "Head of sales"
		}), mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).
			Once()
		m.write.ExpectCommit()

		err := i.UpdateMember(t.Context(), wsID, userID, workspaces.MemberUpdate{
			Names:    workspaces.MemberNames{Title: new(" Dr "), NickName: new("")},
			Position: new("  Head of\nsales "),
		})
		require.NoError(t, err)
	})

	t.Run("a position too long names the field", func(t *testing.T) {
		i, _ := getInstance(t)
		err := i.UpdateMember(t.Context(), types.NewIDV7Random(), types.NewIDV7Random(), workspaces.MemberUpdate{
			Position: new(strings.Repeat("é", workspaces.MaxMemberPositionLength+1)),
		})
		var nameErr *workspaces.MemberNameError
		require.ErrorAs(t, err, &nameErr)
		require.Equal(t, "position", nameErr.Field)
	})

	t.Run("first and last names cannot be cleared", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, names := range []workspaces.MemberNames{{FirstName: new("")}, {LastName: new(" ")}} {
			err := i.UpdateMember(t.Context(), types.NewIDV7Random(), types.NewIDV7Random(),
				workspaces.MemberUpdate{Names: names})
			require.ErrorIs(t, err, workspaces.ErrInvalidMemberName)
		}
	})
}

func Test_Instance_UpdateMember_NamesNotUsed(t *testing.T) {
	t.Run("a nickname the workspace does not use is refused, before any write", func(t *testing.T) {
		i, m := getInstance(t)
		ws, user := types.NewIDV7Random(), types.NewIDV7Random()
		m.wsSettings.ExpectedCalls = nil
		m.wsSettings.On("DisabledNameField", mock.Anything, ws, (*string)(nil), mock.Anything).
			Return("nickname", nil).Once()
		err := i.UpdateMember(t.Context(), ws, user, workspaces.MemberUpdate{
			Names: workspaces.MemberNames{NickName: new("Juju")},
		})
		var nameErr *workspaces.MemberNameError
		require.ErrorAs(t, err, &nameErr)
		require.Equal(t, "nickname", nameErr.Field)
		require.True(t, nameErr.Disabled)
	})

	t.Run("the settings are read with the names being set", func(t *testing.T) {
		i, m := getInstance(t)
		ws, user := types.NewIDV7Random(), types.NewIDV7Random()
		m.wsSettings.ExpectedCalls = nil
		m.wsSettings.On("DisabledNameField", mock.Anything, ws,
			mock.MatchedBy(func(s *string) bool { return s != nil && *s == "Dr" }), (*string)(nil)).
			Return("title", nil).Once()
		err := i.AddMember(t.Context(), workspaces.AddMemberParams{
			Workspace: ws, User: user,
			Names: workspaces.MemberNames{Title: new("Dr"), FirstName: new("Ada"), LastName: new("Lovelace")},
		})
		require.ErrorIs(t, err, workspaces.ErrInvalidMemberName)
	})
}
