package plans

import (
	"time"

	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// PlanOutput represents a plan in REST responses.
type PlanOutput struct {
	ID               types.IDV7        `json:"id"`
	Name             string            `json:"name"              description:"Plan name"`
	Users            *uint32           `json:"users"             description:"Maximum number of users (null = unlimited)"`
	Storage          *uint64           `json:"storage"           description:"Maximum storage in bytes (null = unlimited)"`
	Messages         *uint64           `json:"messages"          description:"Maximum number of messages (null = unlimited)"`
	Projects         *uint32           `json:"projects"          description:"Maximum number of projects (null = unlimited)"`
	Documents        *uint32           `json:"documents"         description:"Maximum number of documents (null = unlimited)"`
	CallParticipants *uint32           `json:"call_participants" description:"Most people in a call (null = unlimited)"`
	CallHours        *uint32           `json:"call_hours"        description:"Most hours of calls (voice or video) per calendar month, UTC (null = unlimited)"`
	Description      *string           `json:"description"       description:"Description of the plan (null = none)"`
	Workspaces       uint64            `json:"workspaces"        description:"Number of workspaces the plan is assigned to"`
	Features         []string          `json:"features"          description:"Features the plan includes (see GET /plans/features)"                                                    validate:"required"`
	Limits           map[string]uint64 `json:"limits"            description:"Limits the plan sets on workspace settings, by key (see GET /plans/limits)"                              validate:"required"`
	CreatedAt        time.Time         `json:"created_at"        description:"Date of plan creation"`
	UpdatedAt        time.Time         `json:"updated_at"        description:"Date of plan last update"`
	Managed          bool              `json:"managed"           description:"Whether the SaaS that sells this instance manages the plan: instance admins cannot change nor delete it"`
}

// PlansOutput represents a paginated list of plans in REST responses.
//
//nolint:revive // Name convention for resources
type PlansOutput struct {
	List []PlanOutput `json:"list" description:"List of plans" validate:"required"`
}

// EntryOutput is a plan feature or limit a package registered.
type EntryOutput struct {
	Key         string `json:"key"                   description:"Key of the feature or limit"               validate:"required"`
	Title       string `json:"title"                 description:"Translated title"                          validate:"required"`
	Description string `json:"description,omitempty" description:"Translated description, when there is one"`
}

// EntriesOutput lists plan features or limits.
type EntriesOutput struct {
	List []EntryOutput `json:"list" description:"Features or limits, in registration order" validate:"required"`
}

func getPlanOutput(q *plansPkg.Plan) PlanOutput {
	limits := make(map[string]uint64, len(q.Limits()))
	for k, v := range q.Limits() {
		limits[string(k)] = numbers.Unsigned[uint64](v)
	}
	return PlanOutput{
		ID:               q.ID(),
		Name:             q.Name(),
		Users:            numbers.UnsignedPTR[uint32](q.Users()),
		Storage:          numbers.UnsignedPTR[uint64](q.Storage()),
		Messages:         numbers.UnsignedPTR[uint64](q.Messages()),
		Projects:         numbers.UnsignedPTR[uint32](q.Projects()),
		Documents:        numbers.UnsignedPTR[uint32](q.Documents()),
		CallParticipants: numbers.UnsignedPTR[uint32](q.CallParticipants()),
		CallHours:        numbers.UnsignedPTR[uint32](q.CallHours()),
		Description:      q.Description(),
		Workspaces:       numbers.Unsigned[uint64](workspaces(q)),
		Features:         slicesteroid.Map(q.Features(), func(f plansPkg.Feature) string { return string(f) }),
		Limits:           limits,
		CreatedAt:        q.CreatedAt(),
		UpdatedAt:        q.UpdatedAt(),
		Managed:          q.ExternalID() != nil,
	}
}

// workspaces is how many workspaces a listed plan is assigned to.
func workspaces(q *plansPkg.Plan) int64 {
	n, _ := q.Workspaces()
	return n
}
