// Package labels holds the labels of tasks and pages: a category and one
// of its values, written `category::value`, and the filter language
// selecting items by their labels. See README.md.
package labels

import (
	"errors"
	"regexp"
	"time"

	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchCategory is returned for a category that does not exist,
	// or not in the expected scope.
	ErrNoSuchCategory = errors.New("no such label category")
	// ErrNoSuchValue is returned for a value that does not exist, or not
	// in the expected scope.
	ErrNoSuchValue = errors.New("no such label value")
	// ErrInvalidName is returned for a name breaking the name rules (see
	// [NormalizeName]).
	ErrInvalidName = errors.New("invalid label name")
	// ErrInvalidShort is returned for a short name breaking the short name
	// rules (see [NormalizeShort]).
	ErrInvalidShort = errors.New("invalid label short name")
	// ErrInvalidDescription is returned for a description longer than
	// [MaxDescriptionLength] characters.
	ErrInvalidDescription = errors.New("invalid label description")
	// ErrInvalidColor is returned for a color that is not `#rrggbb`.
	ErrInvalidColor = errors.New("invalid label color")
	// ErrInvalidPriority is returned for a priority outside
	// [TopPriority]..[BottomPriority].
	ErrInvalidPriority = errors.New("invalid label category priority")
	// ErrInvalidPosition is returned for a value position outside its
	// category's values.
	ErrInvalidPosition = errors.New("invalid label value position")
	// ErrUsedName is returned for a name another category of the scope, or
	// another value of the category, already has, whatever its case.
	ErrUsedName = errors.New("label name already used")
	// ErrUsedShort is returned for a short name already used the same way.
	ErrUsedShort = errors.New("label short name already used")
	// ErrSeveralValues is returned when turning `multiple` off on a
	// category of which an item has several values.
	ErrSeveralValues = errors.New("an item has several values of this label category")
	// ErrSingleValue is returned when an item would get several values of
	// a single-value category.
	ErrSingleValue = errors.New("one value only for this label category")
	// ErrTooManyLabels is returned for more than [MaxItemLabels] labels on
	// an item.
	ErrTooManyLabels = errors.New("too many labels")
	// ErrCategoryManagedByGroup is returned, as a [*ManagedByGroupError],
	// when a project's scope changes a category, or a value of a
	// category, of the project's group: the group's categories are
	// changed in the group's scope.
	ErrCategoryManagedByGroup = errors.New("label category managed by the project group")
)

const (
	// TopPriority is the priority of the categories shown first.
	TopPriority = 0
	// DefaultPriority is the priority of a category created without one.
	DefaultPriority = 3
	// BottomPriority is the priority of the categories shown last.
	BottomPriority = 5
	// DefaultColor is the color of a category or value created without
	// one: grey.
	DefaultColor = "#6b7280"
	// MaxDescriptionLength is the maximum number of characters of a
	// description.
	MaxDescriptionLength = 1024
	// MaxItemLabels is the maximum number of labels on an item.
	MaxItemLabels = 50
)

// Names of the unique constraints telling which rule a write broke.
const (
	constraintCategoryName  = "labels_keys_name_unique"
	constraintCategoryShort = "labels_keys_short_unique"
	constraintValueName     = "labels_values_value_unique"
	constraintValueShort    = "labels_values_short_unique"
	constraintSingleValue   = "labels_single_value"
)

// colorPattern is the format of colors.
var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Scope is where categories live: a project's (Project set), for its
// tasks, a project group's (Group set), shared by the tasks of its
// projects, or a workspace's (both nil), for its pages. Workspace is used
// for the pages only. See [ProjectScope], [GroupScope] and [PagesScope].
//
// A project's scope reads its own categories and its group's, and
// labels its tasks with both; it changes only its own. A category's
// name, and its short name, are unique in its scope and, for a project's
// and its group's, across both, whatever their case.
type Scope struct {
	Workspace types.IDV7
	Project   *types.IDV7
	Group     *types.IDV7
}

// ProjectScope is the scope of a project's tasks: the project's
// categories and its group's, when it has one.
func ProjectScope(project types.IDV7) Scope {
	return Scope{Project: &project}
}

// GroupScope is the scope of a project group's categories.
func GroupScope(group types.IDV7) Scope {
	return Scope{Group: &group}
}

// PagesScope is the scope of a workspace's pages.
func PagesScope(workspace types.IDV7) Scope {
	return Scope{Workspace: workspace}
}

// Category is a label category. Priority goes from [TopPriority] to
// [BottomPriority]; Multiple lets an item have several of its values.
// Short and Description are empty when unset.
type Category struct {
	ID          types.IDV7
	Scope       Scope
	Name        string
	Short       string
	Description string
	Color       string
	Priority    int16
	Multiple    bool
	// Values are the category's values, by position.
	Values    []Value
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Value is a value of a category. Position orders it in its category,
// from 0.
type Value struct {
	ID          types.IDV7
	Category    types.IDV7
	Name        string
	Short       string
	Description string
	Color       string
	Position    int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Counts are label counts for facets: per value id, the items having it;
// per category id, the items without any of its values.
type Counts struct {
	Values map[types.IDV7]int64
	Unset  map[types.IDV7]int64
}

// NewCounts are empty counts.
func NewCounts() Counts {
	return Counts{Values: map[types.IDV7]int64{}, Unset: map[types.IDV7]int64{}}
}

// Add records a count row: kind "value" for a value id, "unset" for a
// category id.
func (c Counts) Add(kind string, id types.IDV7, n int64) {
	if kind == "unset" {
		c.Unset[id] = n
		return
	}
	c.Values[id] = n
}

// ManagedByGroupError is [ErrCategoryManagedByGroup] with the group
// whose category it is.
type ManagedByGroupError struct {
	Group types.IDV7
}

// Error returns the message of [ErrCategoryManagedByGroup].
func (e *ManagedByGroupError) Error() string {
	return ErrCategoryManagedByGroup.Error()
}

// Unwrap returns [ErrCategoryManagedByGroup].
func (e *ManagedByGroupError) Unwrap() error {
	return ErrCategoryManagedByGroup
}

// Label is a value set on an item, with its category.
type Label struct {
	Category types.IDV7
	Value    types.IDV7
}
