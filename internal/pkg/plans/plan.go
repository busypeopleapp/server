package plans

import (
	"maps"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Plan is a plan instance.
type Plan struct {
	data *repository.Plan
	// features are the features it includes; limits its limits on
	// settings (call_participants aside, a column).
	features []Feature
	limits   map[LimitKey]int64
	// workspaces is how many workspaces it is assigned to, when listed.
	workspaces *int64
}

// NewPlan creates a Plan from its row, the features it includes and its
// limits on settings (call_participants is read from the row).
func NewPlan(data *repository.Plan, features []Feature, limits map[LimitKey]int64) *Plan {
	if features == nil {
		features = []Feature{}
	}
	if limits == nil {
		limits = make(map[LimitKey]int64)
	}
	return &Plan{data: data, features: features, limits: limits}
}

// PlanFromDB creates a Plan instance from a *repository.Plan, without
// features nor limits on settings.
func PlanFromDB(data *repository.Plan) *Plan {
	return &Plan{data: data}
}

// Features returns the features the plan includes.
func (q *Plan) Features() []Feature {
	return slices.Clone(q.features)
}

// Includes tells whether the plan includes a feature.
func (q *Plan) Includes(f Feature) bool {
	return slices.Contains(q.features, f)
}

// Limits returns the plan's limits on settings, call_participants aside.
func (q *Plan) Limits() map[LimitKey]int64 {
	return maps.Clone(q.limits)
}

// Limit returns a limit of the plan on settings; false when it sets none.
func (q *Plan) Limit(k LimitKey) (int64, bool) {
	if k == LimitCallParticipants {
		if v := q.CallParticipants(); v != nil {
			return int64(*v), true
		}
		return 0, false
	}
	v, ok := q.limits[k]
	return v, ok
}

// Workspaces returns how many workspaces the plan is assigned to, as
// [Instance.List] counts them; false for a plan from elsewhere (see
// [Instance.WorkspacesCount]).
func (q *Plan) Workspaces() (int64, bool) {
	if q.workspaces == nil {
		return 0, false
	}
	return *q.workspaces, true
}

// Description returns the description of the plan, or nil without one.
func (q *Plan) Description() *string {
	return db.ToStringPTR(q.data.Description)
}

// CallHours returns the most hours of calls per calendar month, or nil if
// unlimited.
func (q *Plan) CallHours() *int32 {
	return db.ToInt4PTR(q.data.CallHours)
}

// CallParticipants returns the most people in a call, or nil if unlimited.
func (q *Plan) CallParticipants() *int32 {
	return db.ToInt4PTR(q.data.CallParticipants)
}

// CreatedAt returns when the plan was created.
func (q *Plan) CreatedAt() time.Time {
	return q.data.CreatedAt
}

// Documents returns the maximum number of documents, or nil if unlimited.
func (q *Plan) Documents() *int32 {
	return db.ToInt4PTR(q.data.Documents)
}

// ExternalID returns the identifier a SaaS manages the plan under, nil for
// a local plan.
func (q *Plan) ExternalID() *string {
	return db.ToStringPTR(q.data.ExternalID)
}

// ID returns the identifier of the plan.
func (q *Plan) ID() types.IDV7 {
	return q.data.ID
}

// Messages returns the maximum number of messages, or nil if unlimited.
func (q *Plan) Messages() *int64 {
	return db.ToInt8PTR(q.data.Messages)
}

// Name returns the name of the plan.
func (q *Plan) Name() string {
	return q.data.Name
}

// Projects returns the maximum number of projects, or nil if unlimited.
func (q *Plan) Projects() *int32 {
	return db.ToInt4PTR(q.data.Projects)
}

// Storage returns the maximum storage in bytes, or nil if unlimited.
func (q *Plan) Storage() *int64 {
	return db.ToInt8PTR(q.data.Storage)
}

// UpdatedAt returns when the plan was last updated.
func (q *Plan) UpdatedAt() time.Time {
	return q.data.UpdatedAt
}

// Users returns the maximum number of users, or nil if unlimited.
func (q *Plan) Users() *int32 {
	return db.ToInt4PTR(q.data.Users)
}
