package projects_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_GroupLabels(t *testing.T) {
	group, first, second := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	category := types.NewIDV7Random()

	t.Run("a change of a group's labels reaches each of its projects and the group", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil
		created := labels.Category{ID: category, Name: "area", Scope: labels.GroupScope(group)}
		m.labels.On("CreateCategory", mock.Anything, labels.GroupScope(group),
			labels.CategoryParams{Name: "area"}, mock.Anything).Return(created, nil).Once()

		m.write.ExpectBegin()
		expectGroupProjects(m.write, group, first, second)
		expectProjectEvent(m, first, projects.EventLabelsChanged, nil)
		expectProjectEvent(m, second, projects.EventLabelsChanged, nil)
		expectGroupEvent(m, group, projects.EventLabelsChanged)
		m.write.ExpectCommit()

		got, err := i.CreateGroupLabelCategory(t.Context(), group, labels.CategoryParams{Name: "area"})
		require.NoError(t, err)
		assert.Equal(t, created, got)
		m.live.AssertExpectations(t)
	})

	t.Run("a deleted group category leaves the boards of its projects", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("DeleteCategory", mock.Anything, labels.GroupScope(group), category, mock.Anything).
			Return(nil).Once()

		m.write.ExpectBegin()
		expectGroupProjects(m.write, group, first)
		m.write.ExpectQuery("-- name: SelectProjectBoardsLabels").WithArgs(first).
			WillReturnRows(m.write.NewRows([]string{"id", "labels"}))
		expectGroupProjects(m.write, group, first)
		expectGroupEvent(m, group, projects.EventLabelsChanged)
		m.write.ExpectCommit()

		require.NoError(t, i.DeleteGroupLabelCategory(t.Context(), group, category))
	})

	t.Run("a refused change publishes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil
		m.labels.On("DeleteValue", mock.Anything, labels.GroupScope(group), category, mock.Anything).
			Return(labels.ErrNoSuchValue).Once()

		m.write.ExpectBegin()
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteGroupLabelValue(t.Context(), group, category), labels.ErrNoSuchValue)
	})

	t.Run("a project's change of its group's category names the group", func(t *testing.T) {
		i, m := getInstance(t)
		m.labels.On("UpdateCategory", mock.Anything, labels.ProjectScope(first), category, mock.Anything, mock.Anything).
			Return(labels.Category{}, &labels.ManagedByGroupError{Group: group}).
			Once()

		m.write.ExpectBegin()
		m.write.ExpectRollback()
		expectGroupRefs(m.read, group, "Design")

		_, err := i.UpdateLabelCategory(t.Context(), first, category, labels.CategoryUpdate{}, nil)
		require.ErrorIs(t, err, labels.ErrCategoryManagedByGroup)
		inherited, ok := errors.AsType[*projects.InheritedError](err)
		require.True(t, ok)
		assert.Equal(t, group, inherited.Group.ID)
		assert.Equal(t, "Design", inherited.Group.Name)
	})
}

func Test_Instance_GroupLabelsReadable(t *testing.T) {
	ws, group, user := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	open, archived := types.NewIDV7Random(), types.NewIDV7Random()
	actor := projects.Actor{User: user, Workspace: projects.Admin(false)}

	t.Run("who sees one of its projects reads them, counted over the open ones", func(t *testing.T) {
		i, m := getInstance(t)
		expectGroupScope(m.read, group, ws)
		m.read.ExpectQuery("-- name: SelectVisibleProjectGroupProjects").WithArgs(group, false, user).
			WillReturnRows(m.read.NewRows([]string{"id", "archived"}).AddRow(archived, true).AddRow(open, false))

		got, err := i.GroupLabelsReadable(t.Context(), ws, group, actor)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{open}, got)
	})

	t.Run("a group of another workspace does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		expectGroupScope(m.read, group, types.NewIDV7Random())

		_, err := i.GroupLabelsReadable(t.Context(), ws, group, actor)
		require.ErrorIs(t, err, projects.ErrNoSuchGroup)
	})
}
