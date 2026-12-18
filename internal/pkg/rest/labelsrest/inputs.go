package labelsrest

import (
	"fmt"
	"strings"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// CategoryBody is the body creating a label category, shared by the
// projects and documents resources.
type CategoryBody struct {
	Name        string `json:"name"                  description:"Name: 1 to 16 letters, digits, -, _ or ., starting with a letter or digit; unique in its scope (a project with its project group, a group with its projects, or the workspace for pages), whatever its case" validate:"required,max=64"`
	Short       string `json:"short,omitempty"       description:"Optional short name shown where space is short, 1 to 5 characters, same rules"                                                                                                                               validate:"max=32"`
	Description string `json:"description,omitempty" description:"Optional description, up to 1024 characters"                                                                                                                                                                 validate:"max=1024"`
	Color       string `json:"color,omitempty"       description:"Optional color, #rrggbb; grey (#6b7280) when omitted"                                                                                                                                                        validate:"max=7"`
	Priority    *int16 `json:"priority,omitempty"    description:"Priority, from 0 (shown first) to 5 (last); 3 when omitted"                                                                                                                                                  validate:"omitempty,min=0,max=5"`
	Multiple    bool   `json:"multiple,omitempty"    description:"Whether an item may have several values of the category"`
}

// CategoryPatchBody is the body updating a label category: omitted fields
// are left unchanged.
type CategoryPatchBody struct {
	Name        *string `json:"name,omitempty"        description:"New name"                                                                                   validate:"omitempty,max=64"`
	Short       *string `json:"short,omitempty"       description:"New short name; empty removes it"                                                           validate:"omitempty,max=32"`
	Description *string `json:"description,omitempty" description:"New description; empty removes it"                                                          validate:"omitempty,max=1024"`
	Color       *string `json:"color,omitempty"       description:"New color, #rrggbb; empty sets grey"                                                        validate:"omitempty,max=7"`
	Priority    *int16  `json:"priority,omitempty"    description:"New priority, from 0 (shown first) to 5 (last)"                                             validate:"omitempty,min=0,max=5"`
	Multiple    *bool   `json:"multiple,omitempty"    description:"Whether an item may have several values; refused while an item has several when turned off"`
}

// ValueBody is the body adding a label value.
type ValueBody struct {
	Name        string `json:"name"                  description:"Value: same rules as category names; unique in the category (case-insensitive)" validate:"required,max=64"`
	Short       string `json:"short,omitempty"       description:"Optional short name, 1 to 5 characters"                                         validate:"max=32"`
	Description string `json:"description,omitempty" description:"Optional description, up to 1024 characters"                                    validate:"max=1024"`
	Color       string `json:"color,omitempty"       description:"Optional color, #rrggbb; grey (#6b7280) when omitted"                           validate:"max=7"`
}

// ValuePatchBody is the body updating, or moving, a label value.
type ValuePatchBody struct {
	Name        *string `json:"name,omitempty"        description:"New value"                                                         validate:"omitempty,max=64"`
	Short       *string `json:"short,omitempty"       description:"New short name; empty removes it"                                  validate:"omitempty,max=32"`
	Description *string `json:"description,omitempty" description:"New description; empty removes it"                                 validate:"omitempty,max=1024"`
	Color       *string `json:"color,omitempty"       description:"New color, #rrggbb; empty sets grey"                               validate:"omitempty,max=7"`
	Position    *int32  `json:"position,omitempty"    description:"New position in the category, from 0; the values in between shift" validate:"omitempty,min=0"`
}

// Values resolves an item's labels, `category::value` or value ids, to
// value ids; categories are loaded only when a label is a name.
func Values(in []string, categories func() ([]labels.Category, error)) ([]types.IDV7, error) {
	out := make([]types.IDV7, 0, len(in))
	var named []string
	for _, l := range in {
		if id, err := types.NewIDV7(strings.TrimSpace(l)); err == nil {
			out = append(out, id)
			continue
		}
		named = append(named, l)
	}
	if len(named) == 0 {
		return out, nil
	}
	all, err := categories()
	if err != nil {
		return nil, err
	}
	resolved, err := labels.ResolveLabels(named, all)
	if err != nil {
		return nil, err
	}
	for _, l := range resolved {
		out = append(out, l.Value)
	}
	return out, nil
}

// Filter is the label filter of a listing: the expression, the categories
// that must be set and the labels that must be there, all required. Nil
// when none is given; categories are loaded only then.
func Filter(
	text string,
	hasLabel, hasLabelValue []string,
	categories func() ([]labels.Category, error),
) (*labels.Filter, error) {
	var parts []*labels.Expr
	if strings.TrimSpace(text) != "" {
		expr, err := labels.Parse(text)
		if err != nil {
			return nil, err
		}
		parts = append(parts, expr)
	}
	for _, name := range hasLabel {
		category, err := labels.NormalizeName(name)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", labels.ErrInvalidLabel, name)
		}
		parts = append(parts, &labels.Expr{Op: labels.OpTerm, Category: category, Kind: labels.KindSet})
	}
	for _, l := range hasLabelValue {
		categoryName, valueName, ok := strings.Cut(l, "::")
		category, errCategory := labels.NormalizeName(categoryName)
		value, errValue := labels.NormalizeName(valueName)
		if !ok || errCategory != nil || errValue != nil {
			return nil, fmt.Errorf("%w: %s", labels.ErrInvalidLabel, l)
		}
		parts = append(parts, &labels.Expr{
			Op: labels.OpTerm, Category: category, Kind: labels.KindAny, Values: []string{value},
		})
	}
	if len(parts) == 0 {
		return nil, nil //nolint:nilnil // No filter.
	}
	expr := parts[0]
	if len(parts) > 1 {
		expr = &labels.Expr{Op: labels.OpAnd, Args: parts}
	}
	all, err := categories()
	if err != nil {
		return nil, err
	}
	return labels.Resolve(expr, all)
}
