package workspaces_test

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
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_SetMemberPicture(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	file, old := types.NewIDV7Random(), types.NewIDV7Random()

	memberRow := func(m mocks, picture types.NullIDV7, color pgtype.Text) {
		m.write.ExpectQuery("-- name: SelectWorkspaceMember :one").WithArgs(userID, wsID).
			WillReturnRows(m.write.NewRows(memberSingleColumns).AddRow(userID, "a@x.test", pgtype.Text{}, false,
				time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson, false, time.Now(), true,
				pgtype.Text{}, db.FromString("Ada"), pgtype.Text{}, db.FromString("Lovelace"), pgtype.Text{},
				pgtype.Text{}, picture, color))
	}

	t.Run("sets it, returns the one replaced and tells the sockets", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("MemberPicturesUsed", mock.Anything, wsID).Return(true, nil)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetUserWorkspacePicture").
			WithArgs(types.NewNullIDV7FromIDV7(&file), db.FromString("#336699"), userID, wsID).
			WillReturnRows(pgxmock.NewRows([]string{"previous"}).AddRow(types.NewNullIDV7FromIDV7(&old)))
		memberRow(m, types.NewNullIDV7FromIDV7(&file), db.FromString("#336699"))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat,
			mock.MatchedBy(func(msg *messages.WorkspaceMemberUpdated) bool {
				return msg.Picture != nil && msg.Picture.ID == file && msg.Picture.Color == "#336699"
			}), mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		previous, err := i.SetMemberPicture(t.Context(), wsID, userID, file, "#336699")
		require.NoError(t, err)
		assert.Equal(t, &old, previous)
	})

	t.Run("refused when the workspace does not use pictures", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("MemberPicturesUsed", mock.Anything, wsID).Return(false, nil)

		_, err := i.SetMemberPicture(t.Context(), wsID, userID, file, "#336699")
		require.ErrorIs(t, err, workspaces.ErrPicturesDisabled)
	})

	t.Run("not an active member", func(t *testing.T) {
		i, m := getInstance(t)
		m.wsSettings.On("MemberPicturesUsed", mock.Anything, wsID).Return(true, nil)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetUserWorkspacePicture").
			WithArgs(types.NewNullIDV7FromIDV7(&file), db.FromString("#336699"), userID, wsID).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.SetMemberPicture(t.Context(), wsID, userID, file, "#336699")
		require.ErrorIs(t, err, workspaces.ErrNotMember)
	})
}

func Test_Instance_RemoveMemberPicture(t *testing.T) {
	wsID, userID, old := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("removes it and tells the sockets", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetUserWorkspacePicture").
			WithArgs(types.NullIDV7{}, pgtype.Text{}, userID, wsID).
			WillReturnRows(pgxmock.NewRows([]string{"previous"}).AddRow(types.NewNullIDV7FromIDV7(&old)))
		m.write.ExpectQuery("-- name: SelectWorkspaceMember :one").WithArgs(userID, wsID).
			WillReturnRows(m.write.NewRows(memberSingleColumns).AddRow(userID, "a@x.test", pgtype.Text{}, false,
				time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson, false, time.Now(), true,
				pgtype.Text{}, db.FromString("Ada"), pgtype.Text{}, db.FromString("Lovelace"), pgtype.Text{},
				pgtype.Text{}, nil, nil))
		m.broker.On("Publish", mock.Anything, broker.ChannelChat,
			mock.MatchedBy(func(msg *messages.WorkspaceMemberUpdated) bool { return msg.Picture == nil }),
			mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		m.write.ExpectCommit()

		previous, err := i.RemoveMemberPicture(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.Equal(t, &old, previous)
	})

	t.Run("without a picture, nothing changes", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetUserWorkspacePicture").
			WithArgs(types.NullIDV7{}, pgtype.Text{}, userID, wsID).
			WillReturnRows(pgxmock.NewRows([]string{"previous"}).AddRow(types.NullIDV7{}))
		m.write.ExpectRollback()

		previous, err := i.RemoveMemberPicture(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.Nil(t, previous)
	})
}

func Test_Instance_GetMember_picture(t *testing.T) {
	wsID, userID, file := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	row := func(m mocks) {
		m.read.ExpectQuery("-- name: SelectWorkspaceMember").WithArgs(userID, wsID).
			WillReturnRows(m.read.NewRows(memberSingleColumns).AddRow(userID, "a@x.test", pgtype.Text{}, false,
				time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson, false, time.Now(), true,
				pgtype.Text{}, db.FromString("Ada"), pgtype.Text{}, db.FromString("Lovelace"), pgtype.Text{},
				pgtype.Text{}, types.NewNullIDV7FromIDV7(&file), db.FromString("#336699")))
	}

	t.Run("shows the picture when the workspace uses them", func(t *testing.T) {
		i, m := getInstance(t)
		row(m)
		m.wsSettings.On("MemberPicturesUsed", mock.Anything, wsID).Return(true, nil)

		got, err := i.GetMember(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.Equal(t, &workspaces.MemberPicture{File: file, Color: "#336699"}, got.Picture)
	})

	t.Run("hides it otherwise", func(t *testing.T) {
		i, m := getInstance(t)
		row(m)
		m.wsSettings.On("MemberPicturesUsed", mock.Anything, wsID).Return(false, nil)

		got, err := i.GetMember(t.Context(), wsID, userID)
		require.NoError(t, err)
		assert.Nil(t, got.Picture)
	})
}
