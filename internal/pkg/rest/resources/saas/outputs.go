package saas

import (
	"context"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// PlanOutput is a managed plan.
type PlanOutput struct {
	ExternalID       string            `json:"external_id"       description:"Identifier of the plan in the SaaS"                                              validate:"required"`
	ID               types.IDV7        `json:"id"                description:"Identifier of the plan on the instance"`
	Name             string            `json:"name"              description:"Plan name"                                                                       validate:"required"`
	Description      *string           `json:"description"       description:"Description of the plan (null = none)"`
	Users            *uint32           `json:"users"             description:"Maximum number of users (null = unlimited)"`
	Storage          *uint64           `json:"storage"           description:"Maximum storage in bytes (null = unlimited)"`
	Messages         *uint64           `json:"messages"          description:"Maximum number of messages (null = unlimited)"`
	Projects         *uint32           `json:"projects"          description:"Maximum number of projects (null = unlimited)"`
	Documents        *uint32           `json:"documents"         description:"Maximum number of documents (null = unlimited)"`
	CallParticipants *uint32           `json:"call_participants" description:"Most people in a call (null = unlimited)"`
	CallHours        *uint32           `json:"call_hours"        description:"Most hours of calls (voice or video) per calendar month, UTC (null = unlimited)"`
	Features         []string          `json:"features"          description:"Features the plan includes"                                                      validate:"required"`
	Limits           map[string]uint64 `json:"limits"            description:"Limits the plan sets on workspace settings, by key"                              validate:"required"`
}

// WorkspaceOutput is a managed workspace.
type WorkspaceOutput struct {
	ExternalID string       `json:"external_id" description:"Identifier of the workspace in the SaaS"                                                   validate:"required"`
	ID         types.IDV7   `json:"id"          description:"Identifier of the workspace on the instance"`
	Name       string       `json:"name"        description:"Workspace name"                                                                            validate:"required"`
	Slug       string       `json:"slug"        description:"Workspace slug"                                                                            validate:"required"`
	URL        string       `json:"url"         description:"Address of the workspace"                                                                  validate:"required"`
	Plan       *string      `json:"plan"        description:"Identifier in the SaaS of its plan (null = none)"`
	State      string       `json:"state"       description:"What its members may do: active, read_only or locked"                                      validate:"required"`
	DeletedAt  *time.Time   `json:"deleted_at"  description:"When it was deleted: it is purged later, and a PUT restores it until then (null = in use)"`
	Owner      *OwnerOutput `json:"owner"       description:"Its owner (null when their account was deleted)"`
}

// OwnerOutput is the owner of a managed workspace.
type OwnerOutput struct {
	ID                  types.IDV7 `json:"id"                    description:"Identifier of the owner's account"`
	Email               string     `json:"email"                 description:"Email address of the owner"                                                          validate:"required"`
	Accepted            bool       `json:"accepted"              description:"Whether the owner chose a password"`
	InvitationLink      *string    `json:"invitation_link"       description:"Until they accept, the link where the owner chooses a password: redirect them to it"`
	InvitationExpiresAt *time.Time `json:"invitation_expires_at" description:"When the invitation link expires; a PUT afterwards gives a new one"`
}

// The states of an integration of a managed workspace.
const (
	// IntegrationActive is an integration in place and set up.
	IntegrationActive = "active"
	// IntegrationSetupPending is one waiting for its setup.
	IntegrationSetupPending = "setup_pending"
	// IntegrationRemoved is one an admin of the workspace removed.
	IntegrationRemoved = "removed"
)

// IntegrationOutput is an integration of a managed workspace.
type IntegrationOutput struct {
	ID          types.IDV7 `json:"id"           description:"Identifier of the integration in the workspace"`
	Name        string     `json:"name"         description:"Name of the integration"                                                                                                                         validate:"required"`
	ManifestURL string     `json:"manifest_url" description:"URL of its manifest"                                                                                                                             validate:"required"`
	State       string     `json:"state"        description:"active (in place and set up), setup_pending (waiting for its setup) or removed (an admin of the workspace removed it: it is never brought back)" validate:"required,oneof=active setup_pending removed"`
}

// SlugOutput tells whether a new workspace could take a slug.
type SlugOutput struct {
	Slug   string `json:"slug"   validate:"required"                                   description:"Workspace slug checked"`
	Status string `json:"status" validate:"required,oneof=free taken reserved invalid" description:"Whether a new workspace could take it: free, taken, reserved (the instance keeps it) or invalid"`
}

// PlanCheckOutput is what giving a plan to a workspace would change.
type PlanCheckOutput struct {
	Excesses []ExcessOutput     `json:"excesses" validate:"required" description:"What the workspace has beyond the plan, to reduce before it fits"`
	Settings []SettingCutOutput `json:"settings" validate:"required" description:"Settings the plan would turn off or lower; their values are kept"`
}

// ExcessOutput is something a workspace has more of than a plan allows.
type ExcessOutput struct {
	Kind    string `json:"kind"    validate:"required,oneof=quota feature limit" description:"What of the plan it exceeds: a quota, a feature it leaves out, or a limit"`
	Key     string `json:"key"     validate:"required"                           description:"Key of the quota, feature or limit, as in the plan"`
	Used    uint64 `json:"used"                                                  description:"What the workspace has"`
	Allowed uint64 `json:"allowed"                                               description:"The most the plan allows (0 for a feature it leaves out)"`
}

// SettingCutOutput is a setting a plan would turn off or lower.
type SettingCutOutput struct {
	Key        string  `json:"key"        validate:"required" description:"Key of the workspace setting"`
	Feature    *string `json:"feature"                        description:"Feature it needs, that the plan leaves out (null = it has a limit)"`
	Limit      *string `json:"limit"                          description:"Limit of the plan that lowers it (null = it needs a feature)"`
	Before     string  `json:"before"     validate:"required" description:"Its value now"`
	After      string  `json:"after"      validate:"required" description:"Its value under the plan"`
	Customized bool    `json:"customized"                     description:"Whether the workspace set its value (false = the default one)"`
}

// UsageOutput is what the managed workspaces use, and the instance's
// totals.
type UsageOutput struct {
	Month      time.Time              `json:"month"      description:"Start of the calendar month (UTC) the call hours are counted in"`
	Workspaces []WorkspaceUsageOutput `json:"workspaces" description:"Managed workspaces in use, by external identifier"               validate:"required"`
	Instance   InstanceUsageOutput    `json:"instance"   description:"Totals of the instance, managed workspaces or not"`
}

// WorkspaceUsageOutput is what a managed workspace uses, as the quotas of
// its plan count it.
type WorkspaceUsageOutput struct {
	ExternalID   string     `json:"external_id"   description:"Identifier of the workspace in the SaaS"              validate:"required"`
	ID           types.IDV7 `json:"id"            description:"Identifier of the workspace on the instance"`
	State        string     `json:"state"         description:"active, read_only or locked"                          validate:"required"`
	Plan         *string    `json:"plan"          description:"Identifier in the SaaS of its plan (null = none)"`
	Seats        uint64     `json:"seats"         description:"Active members"`
	StorageBytes uint64     `json:"storage_bytes" description:"Bytes of its files, uploads under way included"`
	Messages     uint64     `json:"messages"      description:"Chat messages"`
	Projects     uint64     `json:"projects"      description:"Projects"`
	Documents    uint64     `json:"documents"     description:"Pages, those in the trash included"`
	CallSeconds  uint64     `json:"call_seconds"  description:"Seconds of calls this month, those going on included"`
}

// InstanceUsageOutput are the totals of the instance.
type InstanceUsageOutput struct {
	StorageBytes uint64                `json:"storage_bytes" description:"Bytes the storages of the instance hold"`
	Users        uint64                `json:"users"         description:"Accounts"`
	ActiveUsers  uint64                `json:"active_users"  description:"Accounts that used a session in the last 30 days"`
	CallSeconds  uint64                `json:"call_seconds"  description:"Seconds of calls this month, those going on included"`
	Workspaces   WorkspacesStateOutput `json:"workspaces"    description:"Workspaces by state"`
}

// WorkspacesStateOutput counts workspaces by state.
type WorkspacesStateOutput struct {
	Active   uint64 `json:"active"    description:"Workspaces in use and active"`
	ReadOnly uint64 `json:"read_only" description:"Workspaces in use and read-only"`
	Locked   uint64 `json:"locked"    description:"Workspaces in use and locked"`
	Deleted  uint64 `json:"deleted"   description:"Deleted workspaces waiting for the purge"`
}

// newPlanOutput is the output of a managed plan.
func newPlanOutput(p *plansPkg.Plan) PlanOutput {
	limits := make(map[string]uint64, len(p.Limits()))
	for k, v := range p.Limits() {
		limits[string(k)] = numbers.Unsigned[uint64](v)
	}
	out := PlanOutput{
		ID:               p.ID(),
		Name:             p.Name(),
		Description:      p.Description(),
		Users:            numbers.UnsignedPTR[uint32](p.Users()),
		Storage:          numbers.UnsignedPTR[uint64](p.Storage()),
		Messages:         numbers.UnsignedPTR[uint64](p.Messages()),
		Projects:         numbers.UnsignedPTR[uint32](p.Projects()),
		Documents:        numbers.UnsignedPTR[uint32](p.Documents()),
		CallParticipants: numbers.UnsignedPTR[uint32](p.CallParticipants()),
		CallHours:        numbers.UnsignedPTR[uint32](p.CallHours()),
		Features:         slicesteroid.Map(p.Features(), func(f plansPkg.Feature) string { return string(f) }),
		Limits:           limits,
	}
	if ext := p.ExternalID(); ext != nil {
		out.ExternalID = *ext
	}
	return out
}

// newWorkspaceOutput is the output of a managed workspace.
func newWorkspaceOutput(ctx context.Context, m saasPkg.Managed) (WorkspaceOutput, error) {
	w := m.Workspace
	url, err := w.URL(ctx)
	if err != nil {
		return WorkspaceOutput{}, fmt.Errorf("failed to get the workspace URL: %w", err)
	}
	out := WorkspaceOutput{
		ID:        w.ID(),
		Name:      w.Name(),
		Slug:      w.Slug(),
		URL:       url,
		Plan:      m.Plan,
		State:     string(w.State()),
		DeletedAt: w.DeletedAt(),
	}
	if ext := w.ExternalID(); ext != nil {
		out.ExternalID = *ext
	}
	if o := m.Owner; o != nil {
		out.Owner = &OwnerOutput{
			ID:                  o.User,
			Email:               o.Email,
			Accepted:            o.Accepted,
			InvitationExpiresAt: o.InvitationExpiresAt,
		}
		if o.InvitationLink != "" {
			out.Owner.InvitationLink = new(o.InvitationLink)
		}
	}
	return out, nil
}

// newIntegrationOutput is the output of an integration of a managed
// workspace.
func newIntegrationOutput(in integrations.Integration) IntegrationOutput {
	out := IntegrationOutput{
		ID:          in.ID,
		Name:        in.Manifest.Name,
		ManifestURL: in.ManifestURL,
		State:       IntegrationSetupPending,
	}
	switch {
	case in.RemovedAt != nil:
		out.State = IntegrationRemoved
	case in.SetUp:
		out.State = IntegrationActive
	}
	return out
}

// newUsageOutput is the output of the usage.
func newUsageOutput(u saasPkg.Usage) UsageOutput {
	out := UsageOutput{
		Month:      u.Month,
		Workspaces: make([]WorkspaceUsageOutput, 0, len(u.Workspaces)),
		Instance: InstanceUsageOutput{
			StorageBytes: numbers.Unsigned[uint64](u.Instance.StorageBytes),
			Users:        numbers.Unsigned[uint64](u.Instance.Users),
			ActiveUsers:  numbers.Unsigned[uint64](u.Instance.ActiveUsers),
			CallSeconds:  seconds(u.Instance.CallTime),
			Workspaces: WorkspacesStateOutput{
				Active:   numbers.Unsigned[uint64](u.Instance.Workspaces[repository.WorkspaceStateActive]),
				ReadOnly: numbers.Unsigned[uint64](u.Instance.Workspaces[repository.WorkspaceStateReadOnly]),
				Locked:   numbers.Unsigned[uint64](u.Instance.Workspaces[repository.WorkspaceStateLocked]),
				Deleted:  numbers.Unsigned[uint64](u.Instance.Deleted),
			},
		},
	}
	for _, w := range u.Workspaces {
		out.Workspaces = append(out.Workspaces, WorkspaceUsageOutput{
			ExternalID:   w.ExternalID,
			ID:           w.Workspace,
			State:        string(w.State),
			Plan:         w.Plan,
			Seats:        numbers.Unsigned[uint64](w.Seats),
			StorageBytes: numbers.Unsigned[uint64](w.StorageBytes),
			Messages:     numbers.Unsigned[uint64](w.Messages),
			Projects:     numbers.Unsigned[uint64](w.Projects),
			Documents:    numbers.Unsigned[uint64](w.Documents),
			CallSeconds:  seconds(w.CallTime),
		})
	}
	return out
}

// newPlanCheckOutput is the output of a plan check.
func newPlanCheckOutput(c saasPkg.PlanCheck) PlanCheckOutput {
	out := PlanCheckOutput{
		Excesses: make([]ExcessOutput, 0, len(c.Excesses)),
		Settings: make([]SettingCutOutput, 0, len(c.Settings)),
	}
	for _, e := range c.Excesses {
		out.Excesses = append(out.Excesses, ExcessOutput{
			Kind:    string(e.Kind),
			Key:     e.Key,
			Used:    numbers.Unsigned[uint64](e.Used),
			Allowed: numbers.Unsigned[uint64](e.Allowed),
		})
	}
	for _, s := range c.Settings {
		cut := SettingCutOutput{Key: string(s.Key), Before: s.Before, After: s.After, Customized: s.Customized}
		if s.Feature != "" {
			cut.Feature = new(string(s.Feature))
		}
		if s.Limit != "" {
			cut.Limit = new(string(s.Limit))
		}
		out.Settings = append(out.Settings, cut)
	}
	return out
}

// seconds is a duration in whole seconds.
func seconds(d time.Duration) uint64 {
	return numbers.Unsigned[uint64](int64(d / time.Second))
}
