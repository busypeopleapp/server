package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	wsPkgMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandleDeleteMemberData(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(t *testing.T, confirm string) workspaces.MemberDataInput {
		w := wsPkgMocks.NewWorkspace(t)
		w.On("Slug").Return("acme").Maybe()
		in := workspaces.MemberDataInput{AuthenticatedWorkspaceUser: pictureUser(t, ws, me), Confirm: confirm}
		in.Workspace = w
		in.Session = repository.Session{User: me}
		return in
	}

	t.Run("the member confirming with the slug erases their data", func(t *testing.T) {
		r, m := getInstance(t)
		m.erasures.On("Request", mock.Anything, erasures.RequestParams{Workspace: ws, User: me, RequestedBy: me}).
			Return(nil).Once()

		_, err := r.HandleDeleteMemberData(t.Context(), input(t, "acme"))
		require.NoError(t, err)
	})

	t.Run("another confirmation does nothing", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandleDeleteMemberData(t.Context(), input(t, "acme-corp"))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("the last admin must name another first", func(t *testing.T) {
		r, m := getInstance(t)
		m.erasures.On("Request", mock.Anything, mock.Anything).Return(erasures.ErrLastAdmin).Once()

		_, err := r.HandleDeleteMemberData(t.Context(), input(t, "acme"))
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.LastAdmin, restErr.Type)
	})
}

func Test_Resource_HandleDeleteAdminMemberData(t *testing.T) {
	ws, member, admin := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	//nolint:modernize // eliding these type names does not compile for struct fields
	input := workspaces.AdminMemberDataInput{
		AuthenticatedInstanceAdmin: auth.AuthenticatedInstanceAdmin{AuthenticatedUser: auth.AuthenticatedUser{
			MaybeAuthenticatedUser: auth.MaybeAuthenticatedUser{Session: repository.Session{User: admin}},
		}},
		WorkspaceID: ws,
		UserID:      member,
	}

	t.Run("an instance admin erases a member's data", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, member)
		m.erasures.On("Request", mock.Anything, erasures.RequestParams{Workspace: ws, User: member, RequestedBy: admin}).
			Return(nil).
			Once()

		_, err := r.HandleDeleteAdminMemberData(t.Context(), input)
		require.NoError(t, err)
	})

	t.Run("an unknown workspace or member is not found", func(t *testing.T) {
		for _, cause := range []error{module.ErrNoSuchWorkspace, erasures.ErrNotMember} {
			r, m := getInstance(t)
			expectPerson(t, m, member)
			m.erasures.On("Request", mock.Anything, mock.Anything).Return(cause).Once()

			_, err := r.HandleDeleteAdminMemberData(t.Context(), input)
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, resterrors.NotFound, restErr.Type)
		}
	})

	t.Run("other failures are server errors", func(t *testing.T) {
		r, m := getInstance(t)
		expectPerson(t, m, member)
		m.erasures.On("Request", mock.Anything, mock.Anything).Return(assert.AnError).Once()

		_, err := r.HandleDeleteAdminMemberData(t.Context(), input)
		require.ErrorIs(t, err, assert.AnError)
	})
}
