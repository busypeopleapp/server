package mcp_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

func Test_ListLabels_Fields(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	var out mcp.ListLabelsOutput
	res := call(t, h, "list_labels", map[string]any{"project": p.projectID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Categories, 2)
	assert.Equal(t, "priority::high", out.Categories[0].Values[0].Label)
	assert.True(t, out.Categories[1].Multiple)
}

func Test_CreateLabel_CategoryWithValues(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(true)
	m.db.ExpectBegin()
	m.projects.On("CreateLabelCategory", mock.Anything, p.projectID, labels.CategoryParams{
		Name: "area", Color: "#112233", Priority: new(int16(1)), Multiple: true,
	}, new(userID), mock.Anything).Return(labels.Category{ID: p.area, Name: "area"}, nil).Once()
	var order []string
	m.projects.On("CreateLabelValue", mock.Anything, p.projectID, p.area, mock.Anything, new(userID), mock.Anything).
		Run(func(args mock.Arguments) { order = append(order, args.Get(3).(labels.ValueParams).Name) }).
		Return(labels.Value{}, nil).Twice()
	m.db.ExpectCommit()
	var out mcp.LabelCategory
	res := call(t, h, "create_label", map[string]any{
		"project": p.projectID.String(), "label": " area ", "color": "#112233", "priority": 1, "multiple": true,
		"values": []string{"backend", " ", "web"},
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, []string{"backend", "web"}, order, "created in the order given, blanks skipped")
	assert.Equal(t, "area", out.Name)
	assert.Equal(t, "area::backend", out.Values[0].Label)
	assert.Equal(t, &oauth.Target{Type: "project", ID: p.projectID.String(), Label: "Apollo"}, m.calls[0].Target)
}

func Test_CreateLabel_ValueRollsBackTheCategory(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.db.ExpectBegin()
	m.projects.On("CreateLabelCategory", mock.Anything, p.projectID, mock.Anything, new(userID), mock.Anything).
		Return(labels.Category{ID: p.area, Name: "area"}, nil).Once()
	m.projects.On("CreateLabelValue", mock.Anything, p.projectID, p.area, mock.Anything, new(userID), mock.Anything).
		Return(labels.Value{}, labels.ErrInvalidName).Once()
	m.db.ExpectRollback()
	res := call(t, h, "create_label", map[string]any{
		"project": p.projectID.String(), "label": "area", "values": []string{"not valid!"},
	}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), `values: "not valid!": invalid label name`)
}

func Test_CreateLabel_Value(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.projects.On("CreateLabelValue", mock.Anything, p.projectID, p.priority, labels.ValueParams{
		Name: "medium", Short: "med", Description: "Soon", Color: "#ffaa00",
	}, new(userID)).Return(labels.Value{}, nil).Once()
	var out mcp.LabelCategory
	res := call(t, h, "create_label", map[string]any{
		"project": p.projectID.String(), "label": "Priority::medium", "short": "med", "description": "Soon",
		"color": "#ffaa00",
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "priority", out.Name)
}

func Test_CreateLabel_Refused(t *testing.T) {
	tests := map[string]struct {
		admin bool
		args  map[string]any
		err   error
		want  string
	}{
		"a plain member": {
			args: map[string]any{"label": "kind"}, want: "only admins of the project or of the workspace",
		},
		"a value of an unknown category": {
			admin: true, args: map[string]any{"label": "kind::bug"}, want: `create it first with create_label`,
		},
		"category fields on a value": {
			admin: true, args: map[string]any{"label": "priority::medium", "multiple": true},
			want: "for a category, not a value",
		},
		"a used name": {
			admin: true, args: map[string]any{"label": "priority::HIGH"}, err: labels.ErrUsedName,
			want: "already used",
		},
		"a bad color": {
			admin: true, args: map[string]any{"label": "priority::medium", "color": "red"}, err: labels.ErrInvalidColor,
			want: "#rrggbb",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			p.visible(m)
			p.projectAdmin(tt.admin)
			if tt.err != nil {
				m.projects.On("CreateLabelValue", mock.Anything, p.projectID, p.priority, mock.Anything, new(userID)).
					Return(labels.Value{}, tt.err).Once()
			}
			tt.args["project"] = p.projectID.String()
			res := call(t, h, "create_label", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
			m.projects.AssertNotCalled(t, "CreateLabelCategory", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything)
		})
	}
}

func Test_UpdateLabel(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.projects.On("UpdateLabelValue", mock.Anything, p.projectID, p.low, labels.ValueUpdate{
		Name: new("minor"), Short: new(""), Position: new(int32(0)),
	}, new(userID)).Return(labels.Value{}, nil).Once()
	var out mcp.LabelCategory
	res := call(t, h, "update_label", map[string]any{
		"project": p.projectID.String(), "label": "priority::LOW", "name": "minor", "short": "", "position": 0,
	}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, "priority", out.Name)
}

func Test_UpdateLabel_Category(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	m.projects.On("UpdateLabelCategory", mock.Anything, p.projectID, p.area, labels.CategoryUpdate{
		Priority: new(int16(0)), Multiple: new(false),
	}, new(userID)).Return(labels.Category{}, nil).Once()
	res := call(t, h, "update_label", map[string]any{
		"project": p.projectID.String(), "label": "area", "priority": 0, "multiple": false,
	}, nil)
	require.False(t, res.IsError, toolText(res))
}

func Test_UpdateLabel_Invalid(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		err  error
		want string
	}{
		"nothing to change":   {args: map[string]any{"label": "area"}, want: "nothing to change"},
		"an unknown value":    {args: map[string]any{"label": "area::web", "name": "x"}, want: `no value "web"`},
		"an unknown category": {args: map[string]any{"label": "kind", "name": "x"}, want: `no category "kind"`},
		"an empty label": {
			args: map[string]any{"label": "::", "name": "x"},
			want: "category or category::value",
		},
		"position on a category": {args: map[string]any{"label": "area", "position": 1}, want: "for a value"},
		"multiple on a value": {
			args: map[string]any{"label": "area::backend", "multiple": true}, want: "for a category",
		},
		"several values left": {
			args: map[string]any{"label": "area", "multiple": false}, err: labels.ErrSeveralValues,
			want: "remove them before turning multiple off",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, p.projectID).
				Return(p.project, nil).Maybe()
			if tt.err != nil {
				m.projects.On("UpdateLabelCategory", mock.Anything, p.projectID, p.area, mock.Anything, new(userID)).
					Return(labels.Category{}, tt.err).Once()
			}
			tt.args["project"] = p.projectID.String()
			res := call(t, h, "update_label", tt.args, nil)
			assert.True(t, res.IsError)
			assert.Contains(t, toolText(res), tt.want)
		})
	}
}

func Test_DeleteLabel(t *testing.T) {
	tests := map[string]struct {
		label, want, method string
	}{
		"a category": {label: "Area", want: "area", method: "DeleteLabelCategory"},
		"a value":    {label: "priority::high", want: "priority::high", method: "DeleteLabelValue"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := newPlanning(t, m, true)
			p.visible(m)
			id := p.area
			if tt.method == "DeleteLabelValue" {
				id = p.high
			}
			m.projects.On(tt.method, mock.Anything, p.projectID, id, new(userID)).Return(nil).Once()
			var out mcp.DeleteLabelOutput
			res := call(t, h, "delete_label", map[string]any{"project": p.projectID.String(), "label": tt.label}, &out)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, mcp.DeleteLabelOutput{Deleted: true, Label: tt.want}, out)
		})
	}
}

func Test_DeleteLabel_Refused(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	p := newPlanning(t, m, true)
	p.visible(m)
	p.projectAdmin(false)
	res := call(t, h, "delete_label", map[string]any{"project": p.projectID.String(), "label": "area"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "only admins")
	m.projects.AssertNotCalled(t, "DeleteLabelCategory", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func Test_CreateLabel_CategoriesUnreadable(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	projectID := types.NewIDV7Random()
	m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, projectID).
		Return(testProject(t, projectID, false), nil).Once()
	m.labels.On("Categories", mock.Anything, labels.ProjectScope(projectID)).
		Return(nil, errors.New("db down")).Once()
	res := call(t, h, "create_label", map[string]any{"project": projectID.String(), "label": "kind::bug"}, nil)
	assert.True(t, res.IsError)
	assert.NotContains(t, toolText(res), "create it first", "a failure is not a missing category")
}
