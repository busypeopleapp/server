package saasclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Plan is a plan as the SaaS wants it on the instance. A quota left out is
// unlimited, a feature or a limit left out is not included.
type Plan struct {
	// Name is the plan's name, unique on the instance.
	Name string `json:"name"`
	// Description is for the instance's admins (nil: none).
	Description *string `json:"description,omitzero"`
	// Users is the most users of a workspace.
	Users *int64 `json:"users,omitzero"`
	// Storage is the most bytes of files.
	Storage *int64 `json:"storage,omitzero"`
	// Messages is the most chat messages.
	Messages *int64 `json:"messages,omitzero"`
	// Projects is the most projects.
	Projects *int64 `json:"projects,omitzero"`
	// Documents is the most pages.
	Documents *int64 `json:"documents,omitzero"`
	// CallParticipants is the most people in a call (2 at least).
	CallParticipants *int64 `json:"call_participants,omitzero"`
	// CallHours is the most hours of calls per calendar month, UTC.
	CallHours *int64 `json:"call_hours,omitzero"`
	// Features are the features the plan includes.
	Features []string `json:"features,omitzero"`
	// Limits are the limits the plan sets on workspace settings, by key.
	Limits map[string]int64 `json:"limits,omitzero"`
}

// ManagedPlan is a plan as the instance has it.
type ManagedPlan struct {
	Plan

	// ExternalID is the plan's identifier in the SaaS.
	ExternalID string `json:"external_id"`
	// ID is the plan's identifier on the instance.
	ID string `json:"id"`
}

// State is what a workspace's members may do.
type State string

// The states of a workspace.
const (
	// Active: everything.
	Active State = "active"
	// ReadOnly: only read.
	ReadOnly State = "read_only"
	// Locked: only leave with their data.
	Locked State = "locked"
)

// Workspace is a workspace as the SaaS wants it on the instance.
type Workspace struct {
	// Name is the workspace's name (64 characters at most).
	Name string `json:"name"`
	// Slug is its address, <slug>.<domain> (never admin, api or www).
	Slug string `json:"slug"`
	// Plan is the external id of its plan, put first (nil: none, unlimited).
	Plan *string `json:"plan,omitzero"`
	// State is what its members may do.
	State State `json:"state"`
	// Owner is the buyer, made an admin of the workspace.
	Owner Owner `json:"owner"`
}

// Owner is the buyer of a workspace. Their account is found by email, or
// created without a password.
type Owner struct {
	// Email is the address of the owner's account.
	Email string `json:"email"`
	// FirstName is the owner's first name.
	FirstName string `json:"first_name"`
	// LastName is the owner's last name.
	LastName string `json:"last_name"`
	// Locale is the language of an account created for them, such as
	// "fr_FR" (empty: the instance's); ignored for an existing account.
	Locale string `json:"locale,omitzero"`
}

// ManagedWorkspace is a workspace as the instance has it.
type ManagedWorkspace struct {
	// ExternalID is the workspace's identifier in the SaaS.
	ExternalID string `json:"external_id"`
	// ID is the workspace's identifier on the instance.
	ID string `json:"id"`
	// Name is the workspace's name.
	Name string `json:"name"`
	// Slug is the workspace's slug.
	Slug string `json:"slug"`
	// URL is the workspace's address.
	URL string `json:"url"`
	// Plan is the external id of its plan (nil: none).
	Plan *string `json:"plan"`
	// State is what its members may do.
	State State `json:"state"`
	// DeletedAt is when it was deleted (nil: in use): it is purged later,
	// and a put restores it until then.
	DeletedAt *time.Time `json:"deleted_at"`
	// Owner is its owner (nil when their account was deleted or erased).
	Owner *ManagedOwner `json:"owner"`
}

// ManagedOwner is the owner of a workspace on the instance.
type ManagedOwner struct {
	// ID is the identifier of the owner's account.
	ID string `json:"id"`
	// Email is the owner's address.
	Email string `json:"email"`
	// Accepted tells whether the owner chose a password.
	Accepted bool `json:"accepted"`
	// InvitationLink is, until they accept, where the owner chooses a
	// password: redirect the buyer to it.
	InvitationLink *string `json:"invitation_link"`
	// InvitationExpiresAt is when the link expires; a put afterwards gives
	// a new one.
	InvitationExpiresAt *time.Time `json:"invitation_expires_at"`
}

// IntegrationState is where an integration of a workspace stands.
type IntegrationState string

// The states of an integration.
const (
	// IntegrationActive: in place and set up.
	IntegrationActive IntegrationState = "active"
	// IntegrationSetupPending: in place, waiting for its setup.
	IntegrationSetupPending IntegrationState = "setup_pending"
	// IntegrationRemoved: an admin of the workspace removed it. A put never
	// brings it back.
	IntegrationRemoved IntegrationState = "removed"
)

// ManagedIntegration is an integration of a workspace, as the instance has
// it.
type ManagedIntegration struct {
	// ID is the integration's identifier in the workspace.
	ID string `json:"id"`
	// Name is the integration's name.
	Name string `json:"name"`
	// ManifestURL is the URL of its manifest.
	ManifestURL string `json:"manifest_url"`
	// State is where it stands.
	State IntegrationState `json:"state"`
}

// PlanCheck is what giving a plan to a workspace would change.
type PlanCheck struct {
	// Excesses are what the workspace has beyond the plan, to reduce before
	// it fits: none when it does.
	Excesses []Excess `json:"excesses"`
	// Settings are the settings the plan would turn off or lower. Their
	// values are kept, and come back with a plan that allows them.
	Settings []SettingCut `json:"settings"`
}

// ExcessKind is what part of a plan a workspace exceeds.
type ExcessKind string

// The parts of a plan.
const (
	// ExcessQuota: a quota: users, storage, messages, projects or documents.
	ExcessQuota ExcessKind = "quota"
	// ExcessFeature: a feature the plan leaves out.
	ExcessFeature ExcessKind = "feature"
	// ExcessLimit: one of the plan's limits.
	ExcessLimit ExcessKind = "limit"
)

// Excess is something a workspace has more of than a plan allows.
type Excess struct {
	Kind ExcessKind `json:"kind"`
	// Key names the quota, feature or limit, as in Plan.
	Key string `json:"key"`
	// Used is what the workspace has.
	Used int64 `json:"used"`
	// Allowed is the most the plan allows, zero for a feature.
	Allowed int64 `json:"allowed"`
}

// SettingCut is a workspace setting a plan would turn off or lower.
type SettingCut struct {
	// Key is the setting's key.
	Key string `json:"key"`
	// Feature is the feature it needs, that the plan leaves out (nil: it
	// has a limit).
	Feature *string `json:"feature"`
	// Limit is the plan's limit that lowers it (nil: it needs a feature).
	Limit *string `json:"limit"`
	// Before and After are its values now and under the plan.
	Before string `json:"before"`
	After  string `json:"after"`
	// Customized tells whether the workspace set its value, rather than
	// having the default one.
	Customized bool `json:"customized"`
}

// SlugStatus tells whether a new workspace could take a slug.
type SlugStatus string

// The statuses of a slug.
const (
	// SlugFree: a new workspace could take it.
	SlugFree SlugStatus = "free"
	// SlugTaken: a workspace has it, or had it and waits for its purge.
	SlugTaken SlugStatus = "taken"
	// SlugReserved: the instance keeps it for itself.
	SlugReserved SlugStatus = "reserved"
	// SlugInvalid: it can't be a slug.
	SlugInvalid SlugStatus = "invalid"
)

// Usage is what the managed workspaces use, and the instance's totals.
type Usage struct {
	// Month is the start of the calendar month (UTC) of the call time.
	Month time.Time `json:"month"`
	// Workspaces are the managed workspaces in use.
	Workspaces []WorkspaceUsage `json:"workspaces"`
	// Instance are the instance's totals, managed workspaces or not.
	Instance InstanceUsage `json:"instance"`
}

// WorkspaceUsage is what a managed workspace uses, as its plan's quotas
// count it.
type WorkspaceUsage struct {
	ExternalID   string  `json:"external_id"`
	ID           string  `json:"id"`
	State        State   `json:"state"`
	Plan         *string `json:"plan"`
	Seats        int64   `json:"seats"`
	StorageBytes int64   `json:"storage_bytes"`
	Messages     int64   `json:"messages"`
	Projects     int64   `json:"projects"`
	Documents    int64   `json:"documents"`
	CallSeconds  int64   `json:"call_seconds"`
}

// InstanceUsage are the totals of an instance.
type InstanceUsage struct {
	StorageBytes int64 `json:"storage_bytes"`
	Users        int64 `json:"users"`
	// ActiveUsers used a session in the last 30 days.
	ActiveUsers int64           `json:"active_users"`
	CallSeconds int64           `json:"call_seconds"`
	Workspaces  WorkspaceCounts `json:"workspaces"`
}

// WorkspaceCounts counts an instance's workspaces by state.
type WorkspaceCounts struct {
	Active   int64 `json:"active"`
	ReadOnly int64 `json:"read_only"`
	Locked   int64 `json:"locked"`
	// Deleted are waiting for the purge.
	Deleted int64 `json:"deleted"`
}

// PutPlan creates the plan or brings it to p, and tells whether it was
// created. ErrConflict: another plan has the name.
func (c *Client) PutPlan(ctx context.Context, externalID string, p Plan) (ManagedPlan, bool, error) {
	var out ManagedPlan
	status, err := c.do(ctx, http.MethodPut, "/saas/plans/"+url.PathEscape(externalID), p, &out)
	return out, status == http.StatusCreated, err
}

// DeletePlan deletes the plan; an unknown one is not an error. ErrConflict:
// workspaces still have it.
func (c *Client) DeletePlan(ctx context.Context, externalID string) error {
	_, err := c.do(ctx, http.MethodDelete, "/saas/plans/"+url.PathEscape(externalID), nil, nil)
	return err
}

// PutWorkspace creates, updates or restores the workspace, and tells
// whether it was created. ErrConflict: the slug is taken, or it was deleted
// too long ago; ErrPlanQuota: the plan has no room for the owner;
// ErrInvalid: an invalid slug or owner, or a plan not put first.
func (c *Client) PutWorkspace(ctx context.Context, externalID string, w Workspace) (ManagedWorkspace, bool, error) {
	var out ManagedWorkspace
	status, err := c.do(ctx, http.MethodPut, "/saas/workspaces/"+url.PathEscape(externalID), w, &out)
	return out, status == http.StatusCreated, err
}

// GetWorkspace reads the workspace, deleted or not. ErrNotFound: there is
// none, or it was purged.
func (c *Client) GetWorkspace(ctx context.Context, externalID string) (ManagedWorkspace, error) {
	var out ManagedWorkspace
	_, err := c.do(ctx, http.MethodGet, "/saas/workspaces/"+url.PathEscape(externalID), nil, &out)
	return out, err
}

// DeleteWorkspace deletes the workspace: its members lose it at once, and
// a put restores it until the instance purges it. An unknown one is not an
// error.
func (c *Client) DeleteWorkspace(ctx context.Context, externalID string) error {
	_, err := c.do(ctx, http.MethodDelete, "/saas/workspaces/"+url.PathEscape(externalID), nil, nil)
	return err
}

// PutIntegration has the integration of a manifest URL in the workspace and
// set up, without an admin's browser, and tells whether it was added. One
// already set up doesn't change. One that an admin removed is not brought
// back: check State. It takes as long as the integration's setup: allow 45
// seconds. ErrNotFound: there is no such workspace, or it is deleted;
// ErrIntegrationsOff: they are off, by the workspace's choice included;
// ErrPlanQuota: the workspace has as many as it may; ErrManifest: the manifest
// can't be read or isn't valid; ErrSetupFailed: the integration was added but
// not set up, call again later.
func (c *Client) PutIntegration(ctx context.Context, externalID, manifestURL string) (ManagedIntegration, bool, error) {
	in := struct {
		ManifestURL string `json:"manifest_url"`
	}{manifestURL}
	var out ManagedIntegration
	status, err := c.do(ctx, http.MethodPut, "/saas/workspaces/"+url.PathEscape(externalID)+"/integrations", in, &out)
	return out, status == http.StatusCreated, err
}

// CheckPlan tells what the workspace uses beyond the plan, put first; it
// changes nothing. The hours of calls are left out: they start again each
// month (see Usage). ErrNotFound: there is no such workspace, or it is
// deleted; ErrInvalid: an unknown plan.
func (c *Client) CheckPlan(ctx context.Context, externalID, planExternalID string) (PlanCheck, error) {
	in := struct {
		Plan string `json:"plan"`
	}{planExternalID}
	var out PlanCheck
	_, err := c.do(ctx, http.MethodPost, "/saas/workspaces/"+url.PathEscape(externalID)+"/plan-check", in, &out)
	return out, err
}

// CheckSlug tells whether a new workspace could take a slug, checked as it
// is: lowercase it first. A free slug is not held: PutWorkspace can still
// return ErrConflict. ErrNotFound: the instance is too old to check slugs.
func (c *Client) CheckSlug(ctx context.Context, slug string) (SlugStatus, error) {
	if slug == "" || slug == "." || slug == ".." { // not a path the instance can route
		return SlugInvalid, nil
	}
	var out struct {
		Status SlugStatus `json:"status"`
	}
	_, err := c.do(ctx, http.MethodGet, "/saas/slugs/"+url.PathEscape(slug), nil, &out)
	return out.Status, err
}

// Usage reads what the managed workspaces use, and the instance's totals.
func (c *Client) Usage(ctx context.Context) (Usage, error) {
	var out Usage
	_, err := c.do(ctx, http.MethodGet, "/saas/usage", nil, &out)
	return out, err
}
