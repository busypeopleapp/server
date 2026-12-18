package oauth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidRegistration is a resource registered twice, or with invalid
// fields.
var ErrInvalidRegistration = errors.New("invalid oauth resource registration")

// ErrNoSuchResource is a resource nobody registered.
var ErrNoSuchResource = errors.New("no such oauth resource")

// ResourceSpec is a protected resource that grants and tokens are for: a
// server of each workspace, at `<public URL><Path>/<slug>` (the MCP server
// at `/mcp/<slug>`).
type ResourceSpec struct {
	// Name identifies the resource, as stored on grants and tokens:
	// lowercase letters, digits and underscores.
	Name string
	// Path is where the resource is served, before the workspace's slug:
	// `/mcp`.
	Path string
	// Scopes are what a client may be granted, the first one (the base)
	// always: reading, before writing.
	Scopes []Scope
	// Needs tells the scopes granted only along with another one.
	Needs map[Scope]Scope
	// Feature, when set, is the plan feature the workspace's plan needs
	// (a workspace without plan has every feature).
	Feature plans.Feature
	// Setting, when set, is the bool workspace setting the workspace's
	// admins turn on.
	Setting workspacesettings.Key
}

var (
	registryMtx   sync.RWMutex
	resources     []ResourceSpec
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	pathPattern   = regexp.MustCompile(`^/[a-z0-9_-]+(/[a-z0-9_-]+)*$`)
	scopePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`)
	reservedPaths = []string{"/oauth", "/.well-known"}
)

// RegisterResource declares a protected resource, typically from the
// `init()` of the package that serves it.
func RegisterResource(spec ResourceSpec) error {
	registryMtx.Lock()
	defer registryMtx.Unlock()
	if !namePattern.MatchString(spec.Name) || !pathPattern.MatchString(spec.Path) || len(spec.Scopes) == 0 ||
		slices.ContainsFunc(reservedPaths, func(p string) bool { return strings.HasPrefix(spec.Path+"/", p+"/") }) {
		return fmt.Errorf("%w: resource %q", ErrInvalidRegistration, spec.Name)
	}
	for _, s := range spec.Scopes {
		if !scopePattern.MatchString(string(s)) {
			return fmt.Errorf("%w: scope %q", ErrInvalidRegistration, s)
		}
	}
	for s, needed := range spec.Needs {
		if !spec.HasScope(s) || !spec.HasScope(needed) {
			return fmt.Errorf("%w: scope %q needs %q", ErrInvalidRegistration, s, needed)
		}
	}
	for _, r := range resources {
		if r.Name == spec.Name || r.Path == spec.Path || slices.ContainsFunc(spec.Scopes, r.HasScope) {
			return fmt.Errorf("%w: resource %q is already registered", ErrInvalidRegistration, spec.Name)
		}
	}
	spec.Scopes, spec.Needs = slices.Clone(spec.Scopes), maps.Clone(spec.Needs)
	resources = append(resources, spec)
	return nil
}

// Resources lists the registered resources.
func Resources() []ResourceSpec {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	return slices.Clone(resources)
}

// Resource returns a registered resource by name.
func Resource(name string) (ResourceSpec, error) {
	registryMtx.RLock()
	defer registryMtx.RUnlock()
	for _, r := range resources {
		if r.Name == name {
			return r, nil
		}
	}
	return ResourceSpec{}, fmt.Errorf("%w: %q", ErrNoSuchResource, name)
}

// AllScopes lists the scopes of every resource, for the server metadata.
func AllScopes() []Scope {
	var out []Scope
	for _, r := range Resources() {
		out = append(out, r.Scopes...)
	}
	return out
}

// HasScope reports whether a scope is one of the resource's.
func (r ResourceSpec) HasScope(s Scope) bool {
	return slices.Contains(r.Scopes, s)
}

// BaseScope is the scope always granted.
func (r ResourceSpec) BaseScope() Scope {
	return r.Scopes[0]
}

// ParseScopes reads a space-separated scope list for the resource. Scopes
// of no resource are left out (clients send their own); empty, it is
// every scope of the resource; one of another resource, or only unknown
// ones, is [ErrInvalidScope]. The base scope is always in.
func (r ResourceSpec) ParseScopes(s string) ([]Scope, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return slices.Clone(r.Scopes), nil
	}
	all := AllScopes()
	var asked []Scope
	for _, f := range fields {
		switch {
		case r.HasScope(Scope(f)):
			asked = append(asked, Scope(f))
		case slices.Contains(all, Scope(f)):
			return nil, fmt.Errorf("%w: %s is not a scope of this resource", ErrInvalidScope, f)
		}
	}
	if len(asked) == 0 {
		return nil, ErrInvalidScope
	}
	return r.Normalize(asked), nil
}

// Normalize orders scopes as the resource lists them, without duplicates
// nor scopes of other resources, with the base scope. A scope without the
// one it needs is left out.
func (r ResourceSpec) Normalize(scopes []Scope) []Scope {
	out := []Scope{r.BaseScope()}
	for _, s := range r.Scopes[1:] {
		if needed, ok := r.Needs[s]; slices.Contains(scopes, s) && (!ok || slices.Contains(scopes, needed)) {
			out = append(out, s)
		}
	}
	return out
}

// Availability tells whether a resource can be used in a workspace: its
// plan has the resource's feature and its admins turned the resource's
// setting on.
func (i *Instance) Availability(ctx context.Context, resource string, workspace types.IDV7) (Availability, error) {
	r, err := Resource(resource)
	if err != nil {
		return Availability{}, err
	}
	if r.Feature != "" {
		ent, perr := i.plans.Entitlements(ctx, workspace)
		if perr != nil {
			return Availability{}, fmt.Errorf("failed to read the workspace's plan: %w", perr)
		}
		if !ent.Includes(r.Feature) {
			return Availability{Reason: ReasonPlan}, nil
		}
	}
	if r.Setting != "" {
		on, serr := i.workspaceSettings.Bool(ctx, workspace, r.Setting)
		if serr != nil {
			return Availability{}, fmt.Errorf("failed to read whether %s is enabled: %w", r.Name, serr)
		}
		if !on {
			return Availability{Reason: ReasonDisabled}, nil
		}
	}
	return Availability{Available: true}, nil
}

// RequireAvailable returns [ErrUnavailable] unless a resource can be used
// in a workspace.
func (i *Instance) RequireAvailable(ctx context.Context, resource string, workspace types.IDV7) error {
	a, err := i.Availability(ctx, resource, workspace)
	if err != nil {
		return err
	}
	if !a.Available {
		return fmt.Errorf("%w (%s)", ErrUnavailable, a.Reason)
	}
	return nil
}
