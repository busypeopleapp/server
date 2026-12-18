package initialization_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func TestCheckWorkspace_AlreadyExists(t *testing.T) {
	inst, m := getInstance(t, "")

	m.workspaces.On("Count", t.Context()).
		Return(int64(1), nil).Once()

	cont, err := inst.CheckWorkspace(t.Context())
	require.NoError(t, err)
	assert.False(t, cont, "should not continue when workspace already exists")
}

func TestCheckWorkspace_CountError(t *testing.T) {
	inst, m := getInstance(t, "")

	m.workspaces.On("Count", t.Context()).
		Return(int64(0), errors.New("db error")).Once()

	cont, err := inst.CheckWorkspace(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to count workspaces")
	assert.False(t, cont)
}

func TestCheckWorkspace_CreatesWorkspace(t *testing.T) {
	// Reader supplies: workspace name, then admin first/last name (in
	// that order — matches the prompt sequence in CheckWorkspace).
	inst, m := getInstance(t, "My Workspace\nAlice\nAdmin\n")

	adminID := types.NewIDV7Random()
	wsID := types.NewIDV7Random()

	m.workspaces.On("Count", t.Context()).
		Return(int64(0), nil).Once()

	wsMock := workspacesMocks.NewWorkspace(t)
	wsMock.On("ID").Return(wsID)

	m.workspaces.On("Create", mock.Anything, workspaces.CreateParams{Name: "My Workspace"}).
		Return(wsMock, nil)

	m.read.ExpectQuery("-- name: SelectUsersInstanceAdmins").
		WillReturnRows(
			pgxmock.NewRows([]string{"id", "email", "password", "instance_admin", "created_at", "updated_at", "active", "locale", "time_zone", "kind"}).
				AddRow(adminID, "admin@test.com", nil, true, time.Now(), time.Now(), true, nil, nil, repository.UserKindPerson),
		)

	m.workspaces.On("AddMember", mock.Anything, workspaces.AddMemberParams{
		Workspace: wsID,
		User:      adminID,
		Names:     workspaces.MemberNames{FirstName: new("Alice"), LastName: new("Admin")},
		Admin:     true,
	}).Return(nil).Once()

	cont, err := inst.CheckWorkspace(t.Context())
	require.NoError(t, err)
	assert.True(t, cont, "should continue after creating workspace")
}

func TestCheckWorkspace_CreateError(t *testing.T) {
	// Reader still has to satisfy the three prompts even if Create
	// fails further down the flow.
	inst, m := getInstance(t, "My Workspace\nAlice\nAdmin\n")

	m.workspaces.On("Count", t.Context()).
		Return(int64(0), nil).Once()

	m.workspaces.On("Create", mock.Anything, workspaces.CreateParams{Name: "My Workspace"}).
		Return(nil, errors.New("create failed"))

	cont, err := inst.CheckWorkspace(t.Context())
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to create workspace")
	assert.False(t, cont)
}
