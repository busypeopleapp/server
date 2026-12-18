package memberpictures_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/memberpictures"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Set(t *testing.T) {
	ws, member, admin := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	file, old := types.NewIDV7Random(), types.NewIDV7Random()
	stored := &files.ProfilePicture{File: files.FromDB(&repository.File{ID: file}), Color: "#336699"}

	t.Run("a member sets their own: the old one is deleted, nobody is notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("MemberPicturesUsed", mock.Anything, ws).Return(true, nil)
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(true, nil)
		m.files.On("CreateProfilePicture", mock.Anything, ws, member, mock.Anything).Return(stored, nil)
		m.write.ExpectBegin()
		m.workspaces.On("SetMemberPicture", mock.Anything, ws, member, file, "#336699", mock.Anything).
			Return(&old, nil)
		m.write.ExpectCommit()
		m.files.On("DeleteFiles", mock.Anything, old).Return().Once()

		got, err := i.Set(t.Context(), ws, member, member, strings.NewReader("image"))
		require.NoError(t, err)
		assert.Equal(t, workspaces.MemberPicture{File: file, Color: "#336699"}, got)
	})

	t.Run("an admin sets it: the member is notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("MemberPicturesUsed", mock.Anything, ws).Return(true, nil)
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(true, nil)
		m.files.On("CreateProfilePicture", mock.Anything, ws, admin, mock.Anything).Return(stored, nil)
		m.write.ExpectBegin()
		m.workspaces.On("SetMemberPicture", mock.Anything, ws, member, file, "#336699", mock.Anything).
			Return(nil, nil)
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Kind == memberpictures.NotificationPictureSet && *p.Actor == admin &&
				len(p.Users) == 1 && p.Users[0] == member
		})).
			Return([]types.IDV7{member}, nil).
			Once()
		m.write.ExpectCommit()

		_, err := i.Set(t.Context(), ws, member, admin, strings.NewReader("image"))
		require.NoError(t, err)
	})

	t.Run("the new file is deleted when setting it fails", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("MemberPicturesUsed", mock.Anything, ws).Return(true, nil)
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(true, nil)
		m.files.On("CreateProfilePicture", mock.Anything, ws, member, mock.Anything).Return(stored, nil)
		m.write.ExpectBegin()
		m.workspaces.On("SetMemberPicture", mock.Anything, ws, member, file, "#336699", mock.Anything).
			Return(nil, errors.New("boom"))
		m.write.ExpectRollback()
		m.files.On("DeleteFiles", mock.Anything, file).Return().Once()

		_, err := i.Set(t.Context(), ws, member, member, strings.NewReader("image"))
		require.Error(t, err)
	})

	t.Run("refused before storing when pictures are off", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("MemberPicturesUsed", mock.Anything, ws).Return(false, nil)

		_, err := i.Set(t.Context(), ws, member, member, strings.NewReader("image"))
		require.ErrorIs(t, err, workspaces.ErrPicturesDisabled)
	})

	t.Run("refused before storing for someone not a member", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("MemberPicturesUsed", mock.Anything, ws).Return(true, nil)
		m.workspaces.On("IsMember", mock.Anything, ws, member).Return(false, nil)

		_, err := i.Set(t.Context(), ws, member, admin, strings.NewReader("image"))
		require.ErrorIs(t, err, workspaces.ErrNotMember)
	})
}

func Test_Instance_Remove(t *testing.T) {
	ws, member, admin, old := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an admin removes it: deleted, the member notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.workspaces.On("RemoveMemberPicture", mock.Anything, ws, member, mock.Anything).Return(&old, nil)
		m.notifications.On("Notify", mock.Anything, mock.Anything, mock.MatchedBy(func(p notifications.NotifyParams) bool {
			return p.Kind == memberpictures.NotificationPictureRemoved && *p.Actor == admin
		})).
			Return([]types.IDV7{member}, nil).
			Once()
		m.write.ExpectCommit()
		m.files.On("DeleteFiles", mock.Anything, old).Return().Once()

		require.NoError(t, i.Remove(t.Context(), ws, member, admin))
	})

	t.Run("without a picture, nobody is notified", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.workspaces.On("RemoveMemberPicture", mock.Anything, ws, member, mock.Anything).Return(nil, nil)
		m.write.ExpectCommit()

		require.NoError(t, i.Remove(t.Context(), ws, member, admin))
	})
}
