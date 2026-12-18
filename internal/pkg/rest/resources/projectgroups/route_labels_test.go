package projectgroups_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/resources/projectgroups"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_GroupLabels(t *testing.T) {
	ws, uid, gid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	project, category, value := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	categories := []labels.Category{{
		ID: category, Name: "area", Color: labels.DefaultColor, Scope: labels.GroupScope(gid),
		Values: []labels.Value{{ID: value, Category: category, Name: "api", Color: labels.DefaultColor}},
	}}

	t.Run("readers get the group's categories, counted over the projects they see", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("GroupLabelsReadable", mock.Anything, ws, gid, mock.MatchedBy(func(a projectsPkg.Actor) bool {
			return a.User == uid
		})).Return([]types.IDV7{project}, nil).Once()
		m.On("GroupLabelCategories", mock.Anything, gid).Return(categories, nil).Once()
		counts := labels.NewCounts()
		counts.Add("value", value, 4)
		m.On("GroupLabelCounts", mock.Anything, gid, []types.IDV7{project}).Return(counts, nil).Once()

		resp, err := r.HandleGetLabels(t.Context(), projectgroups.GetLabelsInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), Counts: true,
		})
		require.NoError(t, err)
		list := resp.Response.(labelsrest.LabelCategoriesOutput).List
		require.Len(t, list, 1)
		assert.Equal(t, "group", list[0].Scope)
		assert.Equal(t, int64(4), *list[0].Values[0].Count)
		assert.Equal(t, int64(0), *list[0].UnsetCount)
	})

	t.Run("a group the caller may not read is missing", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("GroupLabelsReadable", mock.Anything, ws, gid, mock.Anything).
			Return(nil, projectsPkg.ErrNoSuchGroup).Once()

		_, err := r.HandleGetLabels(t.Context(), projectgroups.GetLabelsInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid),
		})
		requireRESTError(t, err, resterrors.NotFound)
	})

	t.Run("a group admin creates a category", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("CreateGroupLabelCategory", mock.Anything, gid, labels.CategoryParams{Name: "area"}).
			Return(categories[0], nil).Once()

		resp, err := r.HandlePostLabelCategory(t.Context(), projectgroups.PostLabelCategoryInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid),
			Name: "area",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Equal(t, "group", resp.Response.(labelsrest.LabelCategoryOutput).Scope)
	})

	t.Run("a member may not change them", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleMember))

		_, err := r.HandleDeleteLabelCategory(t.Context(), projectgroups.LabelCategoryInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), CategoryID: category,
		})
		requireRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("a name one of its projects uses is a conflict", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("UpdateGroupLabelCategory", mock.Anything, gid, category, mock.Anything).
			Return(labels.Category{}, labels.ErrUsedName).Once()

		_, err := r.HandlePatchLabelCategory(t.Context(), projectgroups.PatchLabelCategoryInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid), CategoryID: category,
		})
		requireRESTError(t, err, resterrors.Conflict)
	})

	t.Run("a value of another category does not exist", func(t *testing.T) {
		r, m := getInstance(t)
		expectGetGroup(m, uid, group(gid, ws, projectsPkg.GroupRoleAdmin))
		m.On("GroupLabelCategories", mock.Anything, gid).Return(categories, nil).Once()

		_, err := r.HandleDeleteLabelValue(t.Context(), projectgroups.LabelValueInput{
			ID: gid, WorkspaceID: ws, User: testhelpers.GetTestUser(t, uid),
			CategoryID: category, ValueID: types.NewIDV7Random(),
		})
		requireRESTError(t, err, resterrors.NotFound)
	})
}
