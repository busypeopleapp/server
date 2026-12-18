package workspaces_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePutMyPicture(t *testing.T) {
	wsID, userID, file := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T) workspaces.PutMyPictureInput {
		return workspaces.PutMyPictureInput{AuthenticatedWorkspaceUser: pictureUser(t, wsID, userID)}
	}
	request := func(_ *testing.T) *http.Request {
		return httptest.NewRequest(http.MethodPut, "/workspaces/members/me/picture", strings.NewReader("image"))
	}

	t.Run("sets it from the body and returns the member with it", func(t *testing.T) {
		r, m := getInstance(t)
		m.pictures.On("Set", mock.Anything, wsID, userID, userID, mock.Anything).
			Return(wsPkg.MemberPicture{File: file, Color: "#336699"}, nil).Once()
		m.ws.On("GetMember", mock.Anything, wsID, userID).Return(wsPkg.WorkspaceMember{
			UserID: userID, HasPassword: true, Active: true,
			Picture: &wsPkg.MemberPicture{File: file, Color: "#336699"},
		}, nil).Once()

		resp, err := r.HandlePutMyPicture(route.WithRequest(t.Context(), request(t)), input(t))
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceMemberOutput)
		require.True(t, ok)
		assert.Equal(t, &workspaces.MemberPictureOutput{ID: file, Color: "#336699"}, out.Picture)
	})

	cases := []struct {
		name  string
		err   error
		typ   resterrors.ErrorType
		field bool
	}{
		{
			"a refused image names the picture field",
			&files.PictureError{Problem: files.PictureNotSquare},
			resterrors.InvalidRequest,
			true,
		},
		{"pictures off is forbidden", wsPkg.ErrPicturesDisabled, resterrors.Forbidden, false},
		{"not a member is not found", wsPkg.ErrNotMember, resterrors.NotFound, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			m.pictures.On("Set", mock.Anything, wsID, userID, userID, mock.Anything).
				Return(wsPkg.MemberPicture{}, tc.err).Once()

			_, err := r.HandlePutMyPicture(route.WithRequest(t.Context(), request(t)), input(t))
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.typ, restErr.Type)
			if tc.field {
				assert.NotEmpty(t, restErr.Fields["picture"])
			}
		})
	}
}

func Test_Resource_HandlePutMemberPicture(t *testing.T) {
	wsID, admin, member := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("an admin sets a member's picture as themselves", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, member)
		in := workspaces.PutMemberPictureInput{
			AuthenticatedWorkspaceAdmin: pictureAdmin(t, wsID, admin),
			UserID:                      member,
		}
		m.pictures.On("Set", mock.Anything, wsID, member, admin, mock.Anything).
			Return(wsPkg.MemberPicture{}, nil).Once()
		m.ws.On("GetMember", mock.Anything, wsID, member).
			Return(wsPkg.WorkspaceMember{UserID: member, HasPassword: true, Active: true}, nil).Once()

		req := httptest.NewRequest(http.MethodPut, "/x", strings.NewReader("image"))
		_, err := r.HandlePutMemberPicture(route.WithRequest(t.Context(), req), in)
		require.NoError(t, err)
	})
}

func Test_Resource_HandleDeletePicture(t *testing.T) {
	wsID, admin, member := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a member removes their own", func(t *testing.T) {
		r, m := getInstance(t)
		in := workspaces.DeleteMyPictureInput{AuthenticatedWorkspaceUser: pictureUser(t, wsID, member)}
		m.pictures.On("Remove", mock.Anything, wsID, member, member).Return(nil).Once()

		_, err := r.HandleDeleteMyPicture(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an admin removes a member's", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, member)
		in := workspaces.DeleteMemberPictureInput{
			AuthenticatedWorkspaceAdmin: pictureAdmin(t, wsID, admin),
			UserID:                      member,
		}
		m.pictures.On("Remove", mock.Anything, wsID, member, admin).Return(wsPkg.ErrNotMember).Once()

		_, err := r.HandleDeleteMemberPicture(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}

// pictureUser is the auth state of a request by a member of a workspace.
func pictureUser(t *testing.T, ws, user types.IDV7) workspace.AuthenticatedWorkspaceUser {
	t.Helper()
	//nolint:modernize // eliding these type names does not compile for struct fields
	return workspace.AuthenticatedWorkspaceUser{
		ValidWorkspace: workspace.ValidWorkspace{WorkspaceID: ws},
		AuthenticatedUser: auth.AuthenticatedUser{
			MaybeAuthenticatedUser: auth.MaybeAuthenticatedUser{User: testhelpers.GetTestUser(t, user)},
		},
	}
}

// pictureAdmin is the auth state of a request by a workspace admin.
func pictureAdmin(t *testing.T, ws, user types.IDV7) workspace.AuthenticatedWorkspaceAdmin {
	t.Helper()
	return workspace.AuthenticatedWorkspaceAdmin{AuthenticatedWorkspaceUser: pictureUser(t, ws, user)}
}
