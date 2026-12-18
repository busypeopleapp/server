package labelsrest

import (
	"time"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// LabelCategoryOutput is a label category, with its values
// (omitted where a label embeds it).
type LabelCategoryOutput struct {
	ID          types.IDV7         `json:"id"`
	Name        string             `json:"name"`
	Short       *string            `json:"short"                 description:"Short name shown where space is short; null when unset"`
	Description string             `json:"description,omitempty"`
	Color       string             `json:"color"                 description:"Color, #rrggbb"`
	Priority    uint16             `json:"priority"              description:"From 0 (shown first) to 5 (last)"`
	Multiple    bool               `json:"multiple"              description:"Whether an item may have several values of the category"`
	Scope       string             `json:"scope,omitempty"       description:"Where a task category lives: project (the project's own) or group (its project group's, changed in the group only); unset for pages" validate:"omitempty,oneof=project group"`
	Values      []LabelValueOutput `json:"values,omitempty"      description:"Values, by position"`
	UnsetCount  *int64             `json:"unset_count,omitempty" description:"With counts: how many items have no value of the category"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// LabelValueOutput is a value of a label category.
type LabelValueOutput struct {
	ID          types.IDV7 `json:"id"`
	Category    types.IDV7 `json:"category"`
	Name        string     `json:"name"`
	Short       *string    `json:"short"                 description:"Short name shown where space is short; null when unset"`
	Description string     `json:"description,omitempty"`
	Color       string     `json:"color"                 description:"Color, #rrggbb"`
	Position    uint32     `json:"position"              description:"Order in the category, from 0"`
	Count       *int64     `json:"count,omitempty"       description:"With counts: how many items have the value"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// LabelOutput is a label of an item: the value, with its category.
type LabelOutput struct {
	ID       types.IDV7          `json:"id"       description:"Identifier of the value"`
	Category LabelCategoryOutput `json:"category"`
	Value    LabelValueOutput    `json:"value"`
}

// LabelCategoriesOutput is the label categories of a scope.
type LabelCategoriesOutput struct {
	List []LabelCategoryOutput `json:"list" description:"Label categories, by priority then name, with their values" validate:"required"`
}

// CategoryWithValues renders a category with its values.
func CategoryWithValues(c labels.Category) LabelCategoryOutput {
	out := Category(c)
	out.Values = slicesteroid.Map(c.Values, Value)
	return out
}

// Category renders a category without its values.
func Category(c labels.Category) LabelCategoryOutput {
	return LabelCategoryOutput{
		ID:          c.ID,
		Name:        c.Name,
		Short:       optional(c.Short),
		Description: c.Description,
		Color:       c.Color,
		Priority:    numbers.Unsigned[uint16](c.Priority),
		Multiple:    c.Multiple,
		Scope:       scope(c.Scope),
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
	}
}

// Value renders a value.
func Value(v labels.Value) LabelValueOutput {
	return LabelValueOutput{
		ID:          v.ID,
		Category:    v.Category,
		Name:        v.Name,
		Short:       optional(v.Short),
		Description: v.Description,
		Color:       v.Color,
		Position:    numbers.Unsigned[uint32](v.Position),
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

// Labels renders an item's labels with their categories; labels of no
// category given are left out.
func Labels(items []labels.Label, categories []labels.Category) []LabelOutput {
	out := make([]LabelOutput, 0, len(items))
	for _, l := range items {
		for _, c := range categories {
			if c.ID != l.Category {
				continue
			}
			for _, v := range c.Values {
				if v.ID == l.Value {
					out = append(
						out,
						LabelOutput{ID: v.ID, Category: Category(c), Value: Value(v)},
					)
				}
			}
		}
	}
	return out
}

// FilterText is a stored label filter with the current names; empty for
// none.
func FilterText(f *labels.Filter, categories []labels.Category) string {
	if expr := f.Names(categories); expr != nil {
		return expr.String()
	}
	return ""
}

// WithCounts adds facet counts to categories: every value and category
// gets one, zero included.
func WithCounts(out LabelCategoriesOutput, counts labels.Counts) LabelCategoriesOutput {
	for i := range out.List {
		out.List[i].UnsetCount = new(counts.Unset[out.List[i].ID])
		for j := range out.List[i].Values {
			out.List[i].Values[j].Count = new(counts.Values[out.List[i].Values[j].ID])
		}
	}
	return out
}

// Scopes of the categories of tasks.
const (
	scopeProject = "project"
	scopeGroup   = "group"
)

// scope is where a category lives: project, group, or empty for pages.
func scope(s labels.Scope) string {
	switch {
	case s.Group != nil:
		return scopeGroup
	case s.Project != nil:
		return scopeProject
	}
	return ""
}

// optional is s, or nil when empty.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
