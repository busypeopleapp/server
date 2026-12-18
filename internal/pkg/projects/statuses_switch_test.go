package projects_test

import (
	"fmt"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	projectsMock "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

func Test_Instance_SwitchStatusesInheritance(t *testing.T) {
	wsAdmin := func(f moveFixture) projects.Actor {
		return projects.Actor{User: f.actor, Workspace: projects.Admin(true)}
	}
	// expectSwitched expects what a switch publishes and records.
	expectSwitched := func(m mocks, f moveFixture, inherit bool, details string) {
		m.write.ExpectExec("-- name: SetProjectStatusesFromGroup").WithArgs(inherit, f.pid).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectBrokerProjectUpdated(t, m, f.pid, f.ws)
		expectProjectEvent(m, f.pid, projects.EventProjectUpdated, nil)
		expectGroupActivity(m, f.actor, f.pid, f.alpha, details)
		expectAdminLogProjectUpdated(t, m, f.pid, &f.actor)
		m.write.ExpectCommit()
		m.store.On("Delete", mock.Anything, fmt.Sprintf("project:id:%s", f.pid.String())).Return().Once()
	}
	group := func(f moveFixture) string {
		return `"group":{"id":"` + f.alpha.String() + `","name":"Alpha"}`
	}

	t.Run("switched off, the project keeps a copy of its group's statuses", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		f := newMoveFixture()
		f.inherits = true
		status, statusCopy, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		expectCopyStatuses(m, f.pid, f.alpha, status, statusCopy, task)
		expectSwitched(m, f, false, `{"switch":"own",`+group(f)+`,"statuses":{"kind":"copied"}}`)

		change, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
			Inherit: false, Actor: wsAdmin(f),
		})
		require.NoError(t, err)
		assert.Equal(t, &projects.StatusesChange{Kind: projects.StatusesCopied}, change)
	})

	t.Run("switched on, the project's statuses go for its group's", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each project event is expected.
		f := newMoveFixture()
		task := types.NewIDV7Random()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		expectPlanReplace(m, f.pid, []string{"Doing"}, 1)
		expectApplyReplace(m, f.pid, []types.IDV7{task}, nil, []string{"Doing"})
		expectSwitched(m, f, true, `{"switch":"inherit",`+group(f)+
			`,"statuses":{"kind":"replaced","removed":["Doing"],"tasks_reset":1,"boards_reset":0}}`)

		change, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
			Inherit: true, Actor: wsAdmin(f),
		})
		require.NoError(t, err)
		assert.Equal(t, &projects.StatusesChange{
			Kind: projects.StatusesReplaced, Removed: []string{"Doing"}, TasksReset: 1,
		}, change)
	})

	t.Run("a dry run previews and changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		expectPlanReplace(m, f.pid, []string{"Doing"}, 2)
		m.write.ExpectRollback()

		change, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
			Inherit: true, Actor: wsAdmin(f), DryRun: true,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), change.TasksReset)
	})

	t.Run("a switch to what the project uses changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		f.inherits = true
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		m.write.ExpectRollback()

		change, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
			Inherit: true, Actor: wsAdmin(f),
		})
		require.NoError(t, err)
		assert.Nil(t, change)
	})

	t.Run("refusals", func(t *testing.T) {
		for name, tc := range map[string]struct {
			from     bool
			archived bool
			want     error
		}{
			"a project in no group": {want: projects.ErrProjectNotInGroup},
			"an archived project":   {from: true, archived: true, want: projects.ErrProjectArchived},
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				f := newMoveFixture()
				m.write.ExpectBegin()
				if tc.from {
					f.expectLockMove(m, &f.alpha, tc.archived, []types.IDV7{f.alpha}, "Alpha")
				} else {
					f.expectLockMove(m, nil, tc.archived, nil)
				}
				m.write.ExpectRollback()

				_, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
					Inherit: true, Actor: wsAdmin(f),
				})
				require.ErrorIs(t, err, tc.want)
			})
		}
	})

	t.Run("the actor must be an admin of the project and of its group", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		f.expectLockMove(m, &f.alpha, false, []types.IDV7{f.alpha}, "Alpha")
		expectMembership(m.write, f.pid, f.actor, &projects.Membership{Direct: true, DirectAdmin: true})
		expectGroupRole(m.write, f.alpha, f.actor, projects.GroupRoleMember)
		m.write.ExpectRollback()

		_, err := i.SwitchStatusesInheritance(t.Context(), f.pid, projects.SwitchStatusesParams{
			Inherit: true, Actor: projects.Actor{User: f.actor, Workspace: projects.Admin(false)},
		})
		require.ErrorIs(t, err, projects.ErrNotGroupAdmin)
	})
}

func Test_Instance_CanSwitchStatuses(t *testing.T) {
	user, group := types.NewIDV7Random(), types.NewIDV7Random()
	member := projects.Actor{User: user, Workspace: projects.Admin(false)}
	project := func(g *types.IDV7, admin bool) *projectsMock.Project {
		p := projectsMock.NewProject(t)
		p.On("Group").Return(g)
		if g != nil {
			p.On("IsAdmin", mock.Anything, user).Return(admin, nil).Maybe()
		}
		return p
	}

	t.Run("a project in no group cannot switch", func(t *testing.T) {
		i, _ := getInstance(t)
		ok, err := i.CanSwitchStatuses(t.Context(), project(nil, true), projects.Actor{Workspace: projects.Admin(true)})
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("a workspace admin may", func(t *testing.T) {
		i, _ := getInstance(t)
		ok, err := i.CanSwitchStatuses(t.Context(), project(&group, false),
			projects.Actor{User: user, Workspace: projects.Admin(true)})
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("an admin of the project, only when also an admin of its group", func(t *testing.T) {
		for role, want := range map[projects.GroupRole]bool{projects.GroupRoleAdmin: true, projects.GroupRoleMember: false} {
			i, m := getInstance(t)
			expectGroupRole(m.read, group, user, role)
			ok, err := i.CanSwitchStatuses(t.Context(), project(&group, true), member)
			require.NoError(t, err)
			assert.Equal(t, want, ok)
		}
	})

	t.Run("a member of the project who is not its admin may not", func(t *testing.T) {
		i, _ := getInstance(t)
		ok, err := i.CanSwitchStatuses(t.Context(), project(&group, false), member)
		require.NoError(t, err)
		assert.False(t, ok)
	})
}
