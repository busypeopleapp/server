package documents

import (
	"math"
	"slices"
	"strings"

	"busypeople.tech/server/internal/pkg/labels"
)

// maxWidgetFilterValues bounds each list of a widget's task filter.
const maxWidgetFilterValues = 50

// widgetConfigs are the settings of each widget kind: a widget stores a
// reference and these settings, never data. The task filter mirrors the
// query of GET /projects/{id}/tasks.
var widgetConfigs = map[string]map[string]attrSpec{
	"project.card":  {},
	"task.card":     {},
	"task.progress": {},
	"project.progress": {
		"by": {check: oneOf("tasks", "milestones")},
	},
	"project.taskCounts": {
		"filter":  {check: taskFilter},
		"groupBy": {required: true, check: oneOf("status", "assignee", "milestone")},
	},
	"project.taskList": taskListConfig(),
	"task.taskList":    taskListConfig(),
}

// taskFilterSpecs are the fields of a widget's task filter. `labels` is a
// label filter expression (category::value...); `tag`, the tag ids widgets
// saved before labels, stays readable: those ids are now values of the
// project's `tag` category, and the web turns them into `labels` when the
// widget is edited.
var taskFilterSpecs = map[string]attrSpec{
	"status":    {check: listOf(isUUID)},
	"assignee":  {check: listOf(isUUID)},
	"labels":    {check: labelFilter},
	"tag":       {check: listOf(isUUID)},
	"milestone": {check: listOf(isUUID)},
	"sprint":    {check: listOf(sprint)},
	"assigned":  {check: isBool},
	"due":       {check: dueFilter},
	"completed": {check: oneOf("hide", "show", "only")},
}

// checkWidgetConfig checks a widget's settings against its kind; returns
// the key at fault otherwise.
func checkWidgetConfig(kind string, config map[string]any) (string, bool) {
	specs, ok := widgetConfigs[kind]
	if !ok {
		return keyKind, false
	}
	if key, valid := checkAttrValues(config, specs); !valid || config[BlockIDAttr] != nil {
		return "config." + key, false
	}
	return "", true
}

// taskListConfig is the settings of a task list widget.
func taskListConfig() map[string]attrSpec {
	return map[string]attrSpec{
		"filter":    {check: taskFilter},
		"order":     {check: oneOf("created", "name", "assignee", "due_date", "done_at", "position")},
		"orderDesc": {check: isBool},
		"limit":     {check: intUpTo(maxWidgetFilterValues)},
		"columns":   {check: setOf("status", "assignee", "due", "labels", "tags", "milestone")},
	}
}

// labelFilter is a label filter expression, empty for none.
func labelFilter(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if strings.TrimSpace(s) == "" {
		return true
	}
	_, err := labels.Parse(s)
	return err == nil
}

func taskFilter(v any) bool {
	filter, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, valid := checkAttrValues(filter, taskFilterSpecs)
	return valid && filter[BlockIDAttr] == nil
}

// dueFilter is a due date range ({after?, before?} dates), or "none" for
// tasks without one.
func dueFilter(v any) bool {
	if v == "none" {
		return true
	}
	r, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, valid := checkAttrValues(r, map[string]attrSpec{"after": {check: date}, "before": {check: date}})
	return valid && r[BlockIDAttr] == nil
}

// sprint is a sprint number, or "current".
func sprint(v any) bool {
	if v == "current" {
		return true
	}
	return intUpTo(math.MaxInt32)(v)
}

// listOf checks a list of up to [maxWidgetFilterValues] values.
func listOf(check attrCheck) attrCheck {
	return func(v any) bool {
		list, ok := v.([]any)
		if !ok || len(list) > maxWidgetFilterValues {
			return false
		}
		return !slices.ContainsFunc(list, func(item any) bool { return item == nil || !check(item) })
	}
}

// setOf checks a list of distinct values among some.
func setOf(values ...string) attrCheck {
	return func(v any) bool {
		list, ok := v.([]any)
		if !ok {
			return false
		}
		seen := make(map[string]bool, len(list))
		for _, item := range list {
			s, isString := item.(string)
			if !isString || seen[s] || !slices.Contains(values, s) {
				return false
			}
			seen[s] = true
		}
		return true
	}
}

// widgetSettings returns a widget node's kind and settings.
func widgetSettings(attrs map[string]any) (string, map[string]any) {
	kind, _ := attrs[keyKind].(string)
	config, _ := attrs["config"].(map[string]any)
	return kind, config
}
