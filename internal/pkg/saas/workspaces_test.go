package saas_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	usersMock "busypeople.tech/server/testhelpers/mocks/internals/users"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// acmeSpec is the workspace "acme" as the SaaS sends it.
func acmeSpec() saas.WorkspaceSpec {
	return saas.WorkspaceSpec{
		Name:  "Acme",
		Slug:  "acme",
		Plan:  new("pro"),
		State: repository.WorkspaceStateActive,
		Owner: saas.OwnerSpec{Email: "Owner@Acme.test ", FirstName: "Ada", LastName: "Lovelace"},
	}
}

// acmeWorkspace is a managed workspace mock, with what the owner flow
// reads of it.
func acmeWorkspace(t *testing.T, id types.IDV7, owner types.NullIDV7) *wsMock.Workspace {
	t.Helper()
	ws := wsMock.NewWorkspace(t)
	ws.On("ID").Return(id).Maybe()
	ws.On("NullID").Return(types.NewNullIDV7FromIDV7(&id)).Maybe()
	ws.On("Owner").Return(owner).Maybe()
	ws.On("DeletedAt").Return((*time.Time)(nil)).Maybe()
	ws.On("URL", mock.Anything).Return("https://acme.example.test", nil).Maybe()
	return ws
}

// ownerUser is the owner's account mock.
func ownerUser(t *testing.T, id types.IDV7, hasPassword bool) *usersMock.User {
	t.Helper()
	usr := usersMock.NewUser(t)
	usr.On("ID").Return(id).Maybe()
	usr.On("Email").Return("owner@acme.test").Maybe()
	usr.On("HasPassword").Return(hasPassword).Maybe()
	usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
	return usr
}

func Test_Instance_PutWorkspace(t *testing.T) {
	pro := managedPlan()
	planID := types.NewNullIDV7FromIDV7(new(pro.ID()))

	t.Run("creates the workspace and invites its owner, a new account", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		ws := acmeWorkspace(t, wsID, types.NullIDV7{})
		usr := ownerUser(t, userID, false)
		expires := time.Now().Add(72 * time.Hour)

		m.write.ExpectBegin()
		m.plans.On("GetByExternalID", mock.Anything, "pro", mock.Anything).Return(pro, nil).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).
			Return(nil, workspaces.ErrNoSuchWorkspace).Once()
		m.workspaces.On("Create", mock.Anything, workspaces.CreateParams{
			Name: "Acme", Slug: "acme", Plan: planID, ExternalID: new("acme"),
		}, mock.Anything).Return(ws, nil).Once()
		m.users.On("GetByEmail", mock.Anything, "owner@acme.test", mock.Anything).
			Return(nil, users.ErrNoSuchUser).Once()
		m.users.On("Create", mock.Anything, users.CreateParams{Email: "owner@acme.test"}, mock.Anything).
			Return(usr, nil).Once()
		usr.On("SetNames", mock.Anything, types.NullIDV7{}, users.Names{
			FirstName: new("Ada"), LastName: new("Lovelace"),
		}, mock.Anything).Return(users.Names{}, nil).Once()
		ws.On("GetMemberInfos", mock.Anything, userID, mock.Anything).
			Return((*workspaces.WorkspaceMemberInfos)(nil), nil).Once()
		m.workspaces.On("AddMember", mock.Anything, workspaces.AddMemberParams{
			Workspace: wsID,
			User:      userID,
			Names:     workspaces.MemberNames{FirstName: new("Ada"), LastName: new("Lovelace")},
			Admin:     true,
		}, mock.Anything).Return(nil).Once()
		m.workspaces.On("SetOwner", mock.Anything, ws, types.NewNullIDV7FromIDV7(&userID), mock.Anything).
			Return(nil).Once()
		m.auth.On("GetValidOneTimeToken", mock.Anything, userID, mails.ActivateOTTUsage, mock.Anything).
			Return("tok", expires, nil).Once()
		m.write.ExpectCommit()

		got, created, err := i.PutWorkspace(t.Context(), "acme", acmeSpec())
		require.NoError(t, err)
		assert.True(t, created)
		assert.Same(t, ws, got.Workspace)
		assert.Equal(t, new("pro"), got.Plan)
		require.NotNil(t, got.Owner)
		assert.Equal(t, userID, got.Owner.User)
		assert.False(t, got.Owner.Accepted)
		assert.True(t, strings.HasPrefix(got.Owner.InvitationLink, "https://acme.example.test/activate/tok"))
		assert.Equal(t, &expires, got.Owner.InvitationExpiresAt)
	})

	t.Run("a state other than active is set once created", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		ws := acmeWorkspace(t, wsID, types.NewNullIDV7FromIDV7(&userID))
		usr := ownerUser(t, userID, true)
		spec := acmeSpec()
		spec.Plan = nil
		spec.State = repository.WorkspaceStateReadOnly

		m.write.ExpectBegin()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).
			Return(nil, workspaces.ErrNoSuchWorkspace).Once()
		m.workspaces.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(ws, nil).Once()
		m.workspaces.On("Update", mock.Anything, wsID, workspaces.UpdateParams{
			State: new(repository.WorkspaceStateReadOnly),
		}, mock.Anything).Return(ws, nil).Once()
		m.users.On("GetByEmail", mock.Anything, "owner@acme.test", mock.Anything).Return(usr, nil).Once()
		ws.On("GetMemberInfos", mock.Anything, userID, mock.Anything).
			Return(&workspaces.WorkspaceMemberInfos{Active: true, Admin: true}, nil).Once()
		m.write.ExpectCommit()

		got, created, err := i.PutWorkspace(t.Context(), "acme", spec)
		require.NoError(t, err)
		assert.True(t, created)
		require.NotNil(t, got.Owner)
		assert.True(t, got.Owner.Accepted)
		assert.Empty(t, got.Owner.InvitationLink)
	})

	t.Run("the same workspace sent again changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		ws := acmeWorkspace(t, wsID, types.NewNullIDV7FromIDV7(&userID))
		ws.On("Name").Return("Acme").Once()
		ws.On("Slug").Return("acme").Once()
		ws.On("Plan").Return(planID).Once()
		ws.On("State").Return(repository.WorkspaceStateActive).Once()
		usr := ownerUser(t, userID, true)

		m.write.ExpectBegin()
		m.plans.On("GetByExternalID", mock.Anything, "pro", mock.Anything).Return(pro, nil).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).Return(ws, nil).Once()
		m.users.On("GetByEmail", mock.Anything, "owner@acme.test", mock.Anything).Return(usr, nil).Once()
		ws.On("GetMemberInfos", mock.Anything, userID, mock.Anything).
			Return(&workspaces.WorkspaceMemberInfos{Active: true, Admin: true}, nil).Once()
		m.write.ExpectCommit()

		_, created, err := i.PutWorkspace(t.Context(), "acme", acmeSpec())
		require.NoError(t, err)
		assert.False(t, created)
	})

	t.Run("a deleted workspace is restored, then changed", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		deleted := wsMock.NewWorkspace(t)
		deleted.On("ID").Return(wsID).Maybe()
		deleted.On("DeletedAt").Return(new(time.Now())).Once()
		restored := acmeWorkspace(t, wsID, types.NewNullIDV7FromIDV7(&userID))
		restored.On("Name").Return("Acme").Once()
		restored.On("Slug").Return("acme").Once()
		restored.On("Plan").Return(types.NullIDV7{}).Once()
		restored.On("State").Return(repository.WorkspaceStateActive).Once()
		usr := ownerUser(t, userID, true)

		m.write.ExpectBegin()
		m.plans.On("GetByExternalID", mock.Anything, "pro", mock.Anything).Return(pro, nil).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).Return(deleted, nil).Once()
		m.workspaces.On("Restore", mock.Anything, wsID, (*types.IDV7)(nil), mock.Anything).Return(restored, nil).Once()
		m.workspaces.On("Update", mock.Anything, wsID, workspaces.UpdateParams{Plan: planID}, mock.Anything).
			Return(restored, nil).Once()
		m.users.On("GetByEmail", mock.Anything, "owner@acme.test", mock.Anything).Return(usr, nil).Once()
		restored.On("GetMemberInfos", mock.Anything, userID, mock.Anything).
			Return(&workspaces.WorkspaceMemberInfos{Active: true, Admin: true}, nil).Once()
		m.write.ExpectCommit()

		_, created, err := i.PutWorkspace(t.Context(), "acme", acmeSpec())
		require.NoError(t, err)
		assert.False(t, created)
	})

	t.Run("another owner removes the previous one who never chose a password", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, previousID, userID := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		ws := acmeWorkspace(t, wsID, types.NewNullIDV7FromIDV7(&previousID))
		ws.On("Name").Return("Acme").Once()
		ws.On("Slug").Return("acme").Once()
		ws.On("Plan").Return(types.NullIDV7{}).Once()
		ws.On("State").Return(repository.WorkspaceStateActive).Once()
		previous := ownerUser(t, previousID, false)
		usr := ownerUser(t, userID, true)
		spec := acmeSpec()
		spec.Plan = nil

		m.write.ExpectBegin()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).Return(ws, nil).Once()
		m.users.On("GetByEmail", mock.Anything, "owner@acme.test", mock.Anything).Return(usr, nil).Once()
		m.users.On("Get", mock.Anything, previousID, mock.Anything).Return(previous, nil).Once()
		m.workspaces.On("RemoveMember", mock.Anything, wsID, previousID, (*types.IDV7)(nil), mock.Anything).
			Return(nil).Once()
		ws.On("GetMemberInfos", mock.Anything, userID, mock.Anything).
			Return(&workspaces.WorkspaceMemberInfos{Active: true}, nil).Once()
		m.workspaces.On("SetAdmin", mock.Anything, types.NewNullIDV7FromIDV7(&wsID), userID, (*types.IDV7)(nil), mock.Anything).
			Return(nil).
			Once()
		m.workspaces.On("SetOwner", mock.Anything, ws, types.NewNullIDV7FromIDV7(&userID), mock.Anything).
			Return(nil).Once()
		m.write.ExpectCommit()

		got, _, err := i.PutWorkspace(t.Context(), "acme", spec)
		require.NoError(t, err)
		assert.Equal(t, userID, got.Owner.User)
	})

	t.Run("an unknown plan is refused before any write", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.plans.On("GetByExternalID", mock.Anything, "pro", mock.Anything).Return(nil, plans.ErrNoSuchPlan).Once()
		m.write.ExpectRollback()

		_, _, err := i.PutWorkspace(t.Context(), "acme", acmeSpec())
		require.ErrorIs(t, err, saas.ErrUnknownPlan)
	})

	t.Run("a slug taken is returned", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.plans.On("GetByExternalID", mock.Anything, "pro", mock.Anything).Return(pro, nil).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme", mock.Anything).
			Return(nil, workspaces.ErrNoSuchWorkspace).Once()
		m.workspaces.On("Create", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, workspaces.ErrUsedSlug).
			Once()
		m.write.ExpectRollback()

		_, _, err := i.PutWorkspace(t.Context(), "acme", acmeSpec())
		require.ErrorIs(t, err, workspaces.ErrUsedSlug)
	})
}

func Test_Instance_GetWorkspace(t *testing.T) {
	t.Run("with the external id of its plan and its owner", func(t *testing.T) {
		i, m := getInstance(t)
		wsID, userID := types.NewIDV7Random(), types.NewIDV7Random()
		pro := managedPlan()
		ws := acmeWorkspace(t, wsID, types.NewNullIDV7FromIDV7(&userID))
		ws.On("Plan").Return(types.NewNullIDV7FromIDV7(new(pro.ID()))).Once()
		usr := ownerUser(t, userID, true)

		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(ws, nil).Once()
		m.plans.On("Get", mock.Anything, pro.ID()).Return(pro, nil).Once()
		m.users.On("Get", mock.Anything, userID).Return(usr, nil).Once()

		got, err := i.GetWorkspace(t.Context(), "acme")
		require.NoError(t, err)
		assert.Equal(t, new("pro"), got.Plan)
		require.NotNil(t, got.Owner)
		assert.True(t, got.Owner.Accepted)
	})

	t.Run("an unknown one is not found", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(nil, workspaces.ErrNoSuchWorkspace).Once()

		_, err := i.GetWorkspace(t.Context(), "acme")
		require.ErrorIs(t, err, workspaces.ErrNoSuchWorkspace)
	})
}

func Test_Instance_DeleteWorkspace(t *testing.T) {
	t.Run("an unknown workspace is already deleted", func(t *testing.T) {
		i, m := getInstance(t)
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(nil, workspaces.ErrNoSuchWorkspace).Once()

		require.NoError(t, i.DeleteWorkspace(t.Context(), "acme"))
	})

	t.Run("deletes it", func(t *testing.T) {
		i, m := getInstance(t)
		wsID := types.NewIDV7Random()
		ws := wsMock.NewWorkspace(t)
		ws.On("ID").Return(wsID).Once()
		m.workspaces.On("GetByExternalID", mock.Anything, "acme").Return(ws, nil).Once()
		m.workspaces.On("Delete", mock.Anything, wsID, (*types.IDV7)(nil)).Return(nil).Once()

		require.NoError(t, i.DeleteWorkspace(t.Context(), "acme"))
	})
}
