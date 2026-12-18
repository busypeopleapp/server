package projects_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// labelsFixture is a project's label categories: priority (high, low)
// and area (several: api, web), area with short names.
type labelsFixture struct {
	categories          []labels.Category
	priority, area      types.IDV7
	high, low, api, web types.IDV7
}

func newLabelsFixture() labelsFixture {
	id := types.NewIDV7Random
	f := labelsFixture{priority: id(), area: id(), high: id(), low: id(), api: id(), web: id()}
	f.categories = []labels.Category{
		{ID: f.priority, Name: "priority", Color: labels.DefaultColor, Values: []labels.Value{
			{ID: f.high, Category: f.priority, Name: "high", Color: "#dc2626"},
			{ID: f.low, Category: f.priority, Name: "low", Color: labels.DefaultColor, Position: 1},
		}},
		{ID: f.area, Name: "area", Short: "AR", Color: "#0f766e", Priority: 3, Multiple: true, Values: []labels.Value{
			{ID: f.api, Category: f.area, Name: "api", Short: "A", Color: labels.DefaultColor},
			{ID: f.web, Category: f.area, Name: "web", Color: labels.DefaultColor, Position: 1},
		}},
	}
	return f
}

func Test_Resource_Labels_TaskList(t *testing.T) {
	wsID, pid := types.NewIDV7Random(), types.NewIDV7Random()
	f := newLabelsFixture()

	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.GetTasksInput) {
		t.Helper()
		r, m := getInstance(t)
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil).Once()
		return r, m, projects.GetTasksInput{ID: pid, WorkspaceID: wsID}
	}

	t.Run("the filter, has_label and has_label_value combine with and", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Labels = "priority::high or priority::low"
		in.HasLabel = []string{"area"}
		in.HasLabelValue = []string{"area::web"}
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()
		var got projectsPkg.ListTasksParams
		m.projects.On("ListTasks", mock.Anything, mock.MatchedBy(func(p projectsPkg.ListTasksParams) bool {
			got = p
			return true
		})).Return([]projectsPkg.Task{}, int64(0), nil).Once()

		_, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		require.NotNil(t, got.Labels)
		assert.Equal(t, "(priority::high or priority::low) and area::* and area::web",
			got.Labels.Names(f.categories).String())
	})

	t.Run("a syntax error tells why and where", func(t *testing.T) {
		r, _, in := makeInput(t)
		in.Labels = "priority::high and"

		_, err := r.HandleGetTasks(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Equal(t, []string{"unexpected end of label filter", "reason:end", "offset:18"}, restErr.Details)
	})

	t.Run("an unknown value is named", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.HasLabelValue = []string{"priority::urgent"}
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()

		_, err := r.HandleGetTasks(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, []string{"unknown label value", "category:priority", "value:urgent"}, restErr.Details)
	})

	t.Run("tasks come with their labels", func(t *testing.T) {
		r, m, in := makeInput(t)
		task := projectsPkg.Task{ID: types.NewIDV7Random(), Project: pid, Labels: []labels.Label{
			{Category: f.priority, Value: f.high}, {Category: f.area, Value: f.api},
		}}
		m.projects.On("ListTasks", mock.Anything, mock.Anything).Return([]projectsPkg.Task{task}, int64(1), nil).Once()
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()

		resp, err := r.HandleGetTasks(t.Context(), in)
		require.NoError(t, err)
		list := resp.Response.(projects.ListedTasksOutput).List
		require.Len(t, list, 1)
		require.Len(t, list[0].Labels, 2)
		first, second := list[0].Labels[0], list[0].Labels[1]
		assert.Equal(t, f.high, first.ID)
		assert.Equal(t, "priority", first.Category.Name)
		assert.Nil(t, first.Category.Short)
		assert.Empty(t, first.Category.Values)
		assert.Equal(t, "#dc2626", first.Value.Color)
		assert.Equal(t, "AR", *second.Category.Short)
		assert.Equal(t, "A", *second.Value.Short)
	})
}

func Test_Resource_Labels_PatchTask(t *testing.T) {
	wsID, pid, tid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	f := newLabelsFixture()

	makeInput := func(t *testing.T) (*projects.Resources, *mocks, projects.PatchTaskInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil)
		m.projects.On("GetTask", mock.Anything, tid).
			Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()
		return r, m, projects.PatchTaskInput{
			ID: pid, TaskID: tid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
		}
	}

	t.Run("labels are names or value ids", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Labels = &[]string{"Priority::HIGH", f.web.String()}
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()
		m.projects.On("UpdateTask", mock.Anything, tid, mock.MatchedBy(func(p projectsPkg.UpdateTaskParams) bool {
			return p.Labels != nil && assert.ElementsMatch(t, []types.IDV7{f.high, f.web}, *p.Labels)
		}), mock.Anything).Return(projectsPkg.Task{ID: tid, Project: pid, Name: "T"}, nil).Once()

		resp, err := r.HandlePatchTask(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("an unknown label is refused", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Labels = &[]string{"size::big"}
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()

		_, err := r.HandlePatchTask(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, []string{"unknown label category", "category:size"}, restErr.Details)
	})

	t.Run("two values of a single-value category are refused", func(t *testing.T) {
		r, m, in := makeInput(t)
		in.Labels = &[]string{f.high.String(), f.low.String()}
		m.projects.On("UpdateTask", mock.Anything, tid, mock.Anything, mock.Anything).
			Return(projectsPkg.Task{}, labels.ErrSingleValue).Once()

		_, err := r.HandlePatchTask(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}

func Test_Resource_Labels_Categories(t *testing.T) {
	wsID, pid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	f := newLabelsFixture()

	admin := func(t *testing.T) (*projects.Resources, *mocks, *wsMock.Workspace) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()
		m.projects.On("Get", mock.Anything, pid).Return(newProjectMock(t, pid, wsID), nil)
		return r, m, ws
	}

	t.Run("a category is created", func(t *testing.T) {
		r, m, ws := admin(t)
		m.projects.On("CreateLabelCategory", mock.Anything, pid, labels.CategoryParams{Name: "size", Short: "SZ"}, &uid).
			Return(labels.Category{ID: types.NewIDV7Random(), Name: "size", Short: "SZ", Color: labels.DefaultColor}, nil).
			Once()

		resp, err := r.HandlePostLabelCategory(t.Context(), projects.PostLabelCategoryInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
			Name: "size", Short: "SZ",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, "SZ", *resp.Response.(labelsrest.LabelCategoryOutput).Short)
	})

	t.Run("counts come with the categories when asked", func(t *testing.T) {
		r, m := getInstance(t)
		p := newProjectMock(t, pid, wsID)
		m.projects.On("Get", mock.Anything, pid).Return(p, nil)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, mock.Anything).Return(true, nil).Maybe()
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()
		counts := labels.NewCounts()
		counts.Add("value", f.high, 5)
		m.projects.On("LabelCounts", mock.Anything, pid).Return(counts, nil).Once()

		resp, err := r.HandleGetLabels(t.Context(), projects.GetLabelsInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, Counts: true,
		})
		require.NoError(t, err)
		list := resp.Response.(labelsrest.LabelCategoriesOutput).List
		assert.Equal(t, int64(5), *list[0].Values[0].Count)
		assert.Equal(t, int64(0), *list[0].UnsetCount)
	})

	t.Run("a used name is a conflict", func(t *testing.T) {
		r, m, ws := admin(t)
		m.projects.On("CreateLabelCategory", mock.Anything, pid, mock.Anything, mock.Anything).
			Return(labels.Category{}, labels.ErrUsedName).Once()

		_, err := r.HandlePostLabelCategory(t.Context(), projects.PostLabelCategoryInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid), Name: "area",
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("a category of the project's group is refused, naming the group", func(t *testing.T) {
		r, m, ws := admin(t)
		group := projectsPkg.GroupRef{ID: types.NewIDV7Random(), Name: "Design"}
		m.projects.On("UpdateLabelCategory", mock.Anything, pid, f.area, mock.Anything, &uid).
			Return(labels.Category{}, &projectsPkg.InheritedError{Err: labels.ErrCategoryManagedByGroup, Group: group}).
			Once()

		_, err := r.HandlePatchLabelCategory(t.Context(), projects.PatchLabelCategoryInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid), CategoryID: f.area,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.LabelCategoryManagedByGroup, restErr.Type)
		assert.Equal(t, http.StatusForbidden, restErr.Type.GetStatus())
		require.NotNil(t, restErr.Data)
		assert.Equal(t, &resterrors.ErrorGroupData{ID: group.ID.String(), Name: "Design"}, restErr.Data.Group)
	})

	t.Run("a value of another category does not exist", func(t *testing.T) {
		r, m, ws := admin(t)
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()

		_, err := r.HandleDeleteLabelValue(t.Context(), projects.DeleteLabelValueInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
			CategoryID: f.area, ValueID: f.high,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("a value is moved", func(t *testing.T) {
		r, m, ws := admin(t)
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil).Once()
		m.projects.On("UpdateLabelValue", mock.Anything, pid, f.web, labels.ValueUpdate{Position: new(int32(0))}, &uid).
			Return(labels.Value{ID: f.web, Category: f.area, Name: "web"}, nil).Once()

		resp, err := r.HandlePatchLabelValue(t.Context(), projects.PatchLabelValueInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
			CategoryID: f.area, ValueID: f.web, Position: new(int32(0)),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func Test_Resource_Labels_Boards(t *testing.T) {
	wsID, pid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	f := newLabelsFixture()

	t.Run("a board's filter is written and read with names", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(true, nil).Maybe()
		p := newProjectMock(t, pid, wsID)
		p.On("IsMember", mock.Anything, uid).Return(true, nil).Maybe()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil)
		m.projects.On("LabelCategories", mock.Anything, pid).Return(f.categories, nil)
		var stored *labels.Filter
		m.projects.On("CreateBoard", mock.Anything, mock.MatchedBy(func(params projectsPkg.CreateBoardParams) bool {
			stored = params.Labels
			return true
		})).Return(projectsPkg.Board{ID: types.NewIDV7Random(), Project: pid}, nil).Once()

		_, err := r.HandlePostBoard(t.Context(), projects.PostBoardInput{
			ID: pid, WorkspaceID: wsID, Workspace: ws, User: testhelpers.GetTestUser(t, uid),
			Name: "B", Labels: "AREA::[web, api] and not priority::*",
		})
		require.NoError(t, err)
		require.NotNil(t, stored)
		assert.Equal(t, []types.IDV7{f.web, f.api}, stored.Args[0].Values)

		renamed := newLabelsFixture()
		renamed.categories[1].ID, renamed.categories[1].Name = f.area, "zone"
		renamed.categories[1].Values[0].ID, renamed.categories[1].Values[1].ID = f.api, f.web
		renamed.categories[0].ID = f.priority
		assert.Equal(t, "zone::[web, api] and not priority::*", stored.Names(renamed.categories).String())
	})
}
