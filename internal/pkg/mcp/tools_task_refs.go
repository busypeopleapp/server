package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// Ref names a milestone.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// The words tools take for sprints, and for "none" in list filters.
const (
	sprintCurrent = "current"
	sprintNext    = "next"
	noneFilter    = "none"
)

// taskRefs resolves what tools name in a project (statuses, labels,
// milestones, sprints) and names it back, each list read once per call.
type taskRefs struct {
	h          *Handler
	p          projects.Project
	statuses   []projects.TaskStatus
	categories []labels.Category
	milestones []projects.Milestone
	loaded     map[string]bool
}

// newTaskRefs starts resolving names in a project.
func (h *Handler) newTaskRefs(p projects.Project) *taskRefs {
	return &taskRefs{h: h, p: p, loaded: map[string]bool{}}
}

// status resolves a status id, name or todo; nil for todo.
func (r *taskRefs) status(ctx context.Context, field, raw string) (*types.IDV7, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, todoStatus) {
		return nil, nil
	}
	if err := r.loadStatuses(ctx); err != nil {
		return nil, err
	}
	id, idErr := types.NewIDV7(raw)
	for _, s := range r.statuses {
		if (idErr == nil && s.ID == id) || strings.EqualFold(s.Name, raw) {
			return new(s.ID), nil
		}
	}
	return nil, Invalid("%s: no status %q in this project: see list_task_statuses", field, raw)
}

// statusOut names the status of a task.
func (r *taskRefs) statusOut(ctx context.Context, id types.NullIDV7) TaskStatus {
	if !id.Valid {
		return TaskStatus{ID: todoStatus, Name: "To do"}
	}
	out := TaskStatus{ID: id.IDV7.String()}
	if r.loadStatuses(ctx) == nil {
		for _, s := range r.statuses {
			if s.ID == id.IDV7 {
				out.Name, out.Completes = s.Name, s.Completes
			}
		}
	}
	return out
}

// labelValues resolves `category::value` labels to value ids.
func (r *taskRefs) labelValues(ctx context.Context, field string, names []string) ([]types.IDV7, error) {
	if len(names) == 0 {
		return []types.IDV7{}, nil
	}
	if err := r.loadCategories(ctx); err != nil {
		return nil, err
	}
	resolved, err := labels.ResolveLabels(names, r.categories)
	if err != nil {
		return nil, Invalid("%s: %s; see list_labels", field, labelError(err).Error())
	}
	ids := make([]types.IDV7, 0, len(resolved))
	for _, l := range resolved {
		if !slices.Contains(ids, l.Value) {
			ids = append(ids, l.Value)
		}
	}
	return ids, nil
}

// labelsOut names labels as `category::value`.
func (r *taskRefs) labelsOut(ctx context.Context, ls []labels.Label) []string {
	if len(ls) == 0 || r.loadCategories(ctx) != nil {
		return nil
	}
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		for _, c := range r.categories {
			if c.ID != l.Category {
				continue
			}
			for _, v := range c.Values {
				if v.ID == l.Value {
					out = append(out, c.Name+"::"+v.Name)
				}
			}
		}
	}
	return out
}

// labelFilter parses a label filter of the project.
func (r *taskRefs) labelFilter(ctx context.Context, filter string) (*labels.Filter, error) {
	f, err := r.h.labels.Filter(ctx, labels.ProjectScope(r.p.ID()), filter)
	if err != nil {
		if errors.Is(err, labels.ErrInvalidFilter) || errors.Is(err, labels.ErrUnknownCategory) ||
			errors.Is(err, labels.ErrUnknownValue) {
			return nil, Invalid("labels: %s; see list_labels", err.Error())
		}
		return nil, fmt.Errorf("failed to parse the label filter: %w", err)
	}
	return f, nil
}

// milestone resolves a milestone id or name.
func (r *taskRefs) milestone(ctx context.Context, field, raw string) (types.IDV7, error) {
	m, err := r.milestoneOf(ctx, field, raw)
	return m.ID, err
}

// milestoneOf finds a milestone of the project by name or id.
func (r *taskRefs) milestoneOf(ctx context.Context, field, raw string) (projects.Milestone, error) {
	if !r.p.MilestonesEnabled() {
		return projects.Milestone{}, Invalid("%s: milestones are disabled for this project", field)
	}
	if err := r.loadMilestones(ctx); err != nil {
		return projects.Milestone{}, err
	}
	raw = strings.TrimSpace(raw)
	id, idErr := types.NewIDV7(raw)
	for _, m := range r.milestones {
		if (idErr == nil && m.ID == id) || strings.EqualFold(m.Name, raw) {
			return m, nil
		}
	}
	return projects.Milestone{}, Invalid("%s: no milestone %q in this project: see list_milestones", field, raw)
}

// milestoneOut names the milestone of a task.
func (r *taskRefs) milestoneOut(ctx context.Context, id types.NullIDV7) *Ref {
	if !id.Valid {
		return nil
	}
	out := &Ref{ID: id.IDV7.String()}
	if r.loadMilestones(ctx) == nil {
		for _, m := range r.milestones {
			if m.ID == id.IDV7 {
				out.Name = m.Name
			}
		}
	}
	return out
}

// sprint resolves a sprint number, current or next.
func (r *taskRefs) sprint(field, raw string) (int32, error) {
	s := r.p.Sprints()
	if !s.Enabled {
		return 0, Invalid("%s: sprints are disabled for this project", field)
	}
	switch raw = strings.ToLower(strings.TrimSpace(raw)); raw {
	case sprintCurrent:
		return s.Current, nil
	case sprintNext:
		return s.Current + 1, nil
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(raw, "#"), 10, 32)
	if err != nil || n < 1 {
		return 0, Invalid("%s: a sprint is a number, current or next: %q", field, raw)
	}
	return int32(n), nil
}

func (r *taskRefs) loadStatuses(ctx context.Context) error {
	if r.loaded["statuses"] {
		return nil
	}
	list, err := r.h.projects.ListTaskStatuses(ctx, r.p.ID())
	if err != nil {
		return fmt.Errorf("failed to list task statuses: %w", err)
	}
	r.statuses, r.loaded["statuses"] = list, true
	return nil
}

func (r *taskRefs) loadCategories(ctx context.Context) error {
	if r.loaded["categories"] {
		return nil
	}
	list, err := r.h.labels.Categories(ctx, labels.ProjectScope(r.p.ID()))
	if err != nil {
		return fmt.Errorf("failed to list label categories: %w", err)
	}
	r.categories, r.loaded["categories"] = list, true
	return nil
}

func (r *taskRefs) loadMilestones(ctx context.Context) error {
	if r.loaded["milestones"] {
		return nil
	}
	list, err := r.h.projects.ListMilestones(ctx, r.p.ID())
	if err != nil {
		return fmt.Errorf("failed to list milestones: %w", err)
	}
	r.milestones, r.loaded["milestones"] = list, true
	return nil
}

// labelError tells the app why labels were refused, or keeps an
// unexpected error to log.
func labelError(err error) error {
	var unknown *labels.UnknownError
	switch {
	case errors.As(err, &unknown):
		return Invalid("%s", unknown.Error())
	case errors.Is(err, labels.ErrInvalidLabel):
		return Invalid("a label is written category::value: %s", err.Error())
	case errors.Is(err, labels.ErrSingleValue), errors.Is(err, labels.ErrSeveralValues):
		return Invalid("a label category of this project takes one value only (multiple is false in list_labels)")
	case errors.Is(err, labels.ErrTooManyLabels):
		return Invalid("too many labels on the task")
	default:
		return err
	}
}
