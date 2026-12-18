package workspaces_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatchMember(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	input := func() workspaces.PatchMemberInput {
		return workspaces.PatchMemberInput{
			WorkspaceID: wsID,
			UserID:      userID,
			Title:       new("Dr"),
			NickName:    new(""),
		}
	}
	update := wsPkg.MemberUpdate{Names: wsPkg.MemberNames{Title: new("Dr"), NickName: new("")}}

	t.Run("changes the names and returns the member", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, userID)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, update).Return(nil).Once()
		m.ws.On("GetMember", mock.Anything, wsID, userID).
			Return(wsPkg.WorkspaceMember{UserID: userID, Title: "Dr", HasPassword: true, Active: true}, nil).Once()

		resp, err := r.HandlePatchMember(t.Context(), input())
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
		require.True(t, ok)
		assert.Equal(t, "Dr", out.Title)
	})

	t.Run("not a member is a 404", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, userID)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, update).Return(wsPkg.ErrNotMember).Once()

		_, err := r.HandlePatchMember(t.Context(), input())
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("clearing a first name is refused", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, userID)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, update).
			Return(&wsPkg.MemberNameError{Field: "first_name"}).Once()

		_, err := r.HandlePatchMember(t.Context(), input())
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "first_name")
	})
}

func Test_Resource_HandlePatchMemberPosition(t *testing.T) {
	wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
	member := wsPkg.WorkspaceMember{UserID: userID, Position: new("Designer"), HasPassword: true, Active: true}

	t.Run("an admin sets a member's position, null and empty clear it", func(t *testing.T) {
		for _, c := range []struct {
			patch types.Patch[string]
			want  *string
		}{
			{types.Patch[string]{Set: true, Value: new("Designer")}, new("Designer")},
			{types.Patch[string]{Set: true}, new("")},
			{types.Patch[string]{}, nil},
		} {
			r, m := getInstance(t)
			expectPerson(t, m, userID)
			m.ws.On("UpdateMember", mock.Anything, wsID, userID, wsPkg.MemberUpdate{Position: c.want}).
				Return(nil).
				Once()
			m.ws.On("GetMember", mock.Anything, wsID, userID).Return(member, nil).Once()
			in := workspaces.PatchMemberInput{UserID: userID, Position: c.patch, WorkspaceID: wsID}
			resp, err := r.HandlePatchMember(t.Context(), in)
			require.NoError(t, err)
			out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
			require.True(t, ok)
			assert.Equal(t, "Designer", *out.Position)
		}
	})

	t.Run("a member sets their own position only", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID,
			wsPkg.MemberUpdate{Position: new("Head of sales")}).Return(nil).Once()
		m.ws.On("GetMember", mock.Anything, wsID, userID).Return(member, nil).Once()
		in := workspaces.PatchMyMemberInput{
			Position:    types.Patch[string]{Set: true, Value: new("Head of sales")},
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID),
		}
		resp, err := r.HandlePatchMyMember(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("a civility the workspace does not use is a 422 on title", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, userID)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, mock.Anything).
			Return(&wsPkg.MemberNameError{Field: "title", Disabled: true}).Once()
		in := workspaces.PatchMemberInput{UserID: userID, Title: new("Dr"), WorkspaceID: wsID}
		_, err := r.HandlePatchMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Contains(t, restErr.Fields, "title")
	})

	t.Run("a position too long names the field", func(t *testing.T) {
		r, m := getInstance(t)
		m.ws.On("UpdateMember", mock.Anything, wsID, userID, mock.Anything).
			Return(&wsPkg.MemberNameError{Field: "position", Max: wsPkg.MaxMemberPositionLength}).Once()
		in := workspaces.PatchMyMemberInput{
			Position:    types.Patch[string]{Set: true, Value: new("x")},
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID),
		}
		_, err := r.HandlePatchMyMember(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "position")
	})
}
