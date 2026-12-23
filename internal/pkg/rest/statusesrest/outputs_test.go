package statusesrest_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
)

func Test_TaskStatus(t *testing.T) {
	pid, gid := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a project's own status", func(t *testing.T) {
		out := statusesrest.TaskStatus(projects.TaskStatus{ID: types.NewIDV7Random(), Project: pid, Name: "Open"})
		assert.Equal(t, statusesrest.ScopeProject, out.Scope)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&pid), out.Project)
		assert.False(t, out.Group.Valid)
		assert.Equal(t, []types.IDV7{}, out.AfterStatuses, "never null")
	})

	t.Run("a group's status", func(t *testing.T) {
		out := statusesrest.TaskStatus(projects.TaskStatus{
			ID: types.NewIDV7Random(), Group: types.NewNullIDV7FromIDV7(&gid), Name: "Review",
		})
		assert.Equal(t, statusesrest.ScopeGroup, out.Scope)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&gid), out.Group)
		assert.False(t, out.Project.Valid)
	})

	t.Run("whether it completes tasks, and the open ones left when that was turned on", func(t *testing.T) {
		out := statusesrest.TaskStatus(projects.TaskStatus{Project: pid, Completes: true, OpenTasks: new(int64(3))})
		assert.True(t, out.Completes)
		assert.Equal(t, new(int64(3)), out.OpenTasks)
		assert.Nil(t, statusesrest.TaskStatus(projects.TaskStatus{Project: pid}).OpenTasks)
	})

	t.Run("a list is never null", func(t *testing.T) {
		assert.NotNil(t, statusesrest.TaskStatuses(nil).List)
	})
}

func Test_Error(t *testing.T) {
	ctx := context.Background()
	gid := types.NewIDV7Random()

	t.Run("a status of the group names it", func(t *testing.T) {
		err := statusesrest.Error(ctx, &projects.InheritedError{
			Err: projects.ErrTaskStatusManagedByGroup, Group: projects.GroupRef{ID: gid, Name: "Design"},
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.TaskStatusManagedByGroup, restErr.Type)
		require.NotNil(t, restErr.Data)
		require.NotNil(t, restErr.Data.Group)
		assert.Equal(t, "Design", restErr.Data.Group.Name)
	})

	for domainErr, kind := range map[error]resterrors.ErrorType{
		projects.ErrNoSuchTaskStatus:                               resterrors.NotFound,
		projects.ErrUsedStatusName:                                 resterrors.Conflict,
		projects.ErrInvalidStatusName:                              resterrors.InvalidRequest,
		fmt.Errorf("%w: 2 task(s)", projects.ErrTaskStatusInUse):   resterrors.Conflict,
		fmt.Errorf("%w: 1", projects.ErrTaskStatusReferenced):      resterrors.Conflict,
		fmt.Errorf("%w: self", projects.ErrInvalidStatusReference): resterrors.InvalidRequest,
	} {
		var restErr *resterrors.Error
		require.ErrorAs(t, statusesrest.Error(ctx, domainErr), &restErr, domainErr.Error())
		assert.Equal(t, kind, restErr.Type, domainErr.Error())
	}

	t.Run("other errors are returned as they are", func(t *testing.T) {
		other := errors.New("boom")
		assert.Equal(t, other, statusesrest.Error(ctx, other))
	})
}
