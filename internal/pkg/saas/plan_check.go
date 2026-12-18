package saas

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ExcessKind is what part of a plan a workspace exceeds.
type ExcessKind string

// The parts of a plan.
const (
	// ExcessQuota: a quota of the plan; the key is its name ("users",
	// "storage", "messages", "projects", "documents").
	ExcessQuota ExcessKind = "quota"
	// ExcessFeature: a feature the plan leaves out; the key is the
	// feature's.
	ExcessFeature ExcessKind = "feature"
	// ExcessLimit: a limit of the plan; the key is the limit's.
	ExcessLimit ExcessKind = "limit"
)

// Excess is something a workspace has more of than a plan allows, until
// its members remove some.
type Excess struct {
	Kind ExcessKind
	Key  string
	Used int64
	// Allowed is the most the plan allows, zero for a feature left out.
	Allowed int64
}

// PlanCheck is what giving a plan to a workspace would change.
type PlanCheck struct {
	// Excesses are what the workspace has beyond the plan.
	Excesses []Excess
	// Settings are the settings the plan would turn off or lower. Nothing
	// is lost: their values are kept, and come back with a plan that
	// allows them.
	Settings []workspacesettings.Cut
}

// CheckPlan tells what the workspace managed under `externalID` uses
// beyond the plan managed under `plan`; it changes nothing. The hours of
// calls are left out: they start again each month and nobody can remove
// some (see [Instance.Usage]). [workspaces.ErrNoSuchWorkspace] when there
// is none, or it is deleted; [ErrUnknownPlan] for a plan not managed.
func (i *Instance) CheckPlan(ctx context.Context, externalID, plan string) (PlanCheck, error) {
	w, err := i.workspaces.GetByExternalID(ctx, externalID)
	if err != nil {
		return PlanCheck{}, err
	}
	if w.DeletedAt() != nil {
		return PlanCheck{}, workspaces.ErrNoSuchWorkspace
	}
	target, err := i.plans.GetByExternalID(ctx, plan)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return PlanCheck{}, ErrUnknownPlan
	}
	if err != nil {
		return PlanCheck{}, fmt.Errorf("failed to get the plan: %w", err)
	}
	current, err := i.currentEntitlements(ctx, w)
	if err != nil {
		return PlanCheck{}, err
	}

	excesses, err := i.excesses(ctx, w.ID(), target)
	if err != nil {
		return PlanCheck{}, err
	}
	cuts, err := i.workspaceSettings.Cuts(ctx, w.ID(), current, plans.NewEntitlements(target))
	if err != nil {
		return PlanCheck{}, fmt.Errorf("failed to list the settings the plan would cut: %w", err)
	}
	return PlanCheck{Excesses: excesses, Settings: cuts}, nil
}

// currentEntitlements is what the plan of a workspace allows now, read
// live; everything without one.
func (i *Instance) currentEntitlements(ctx context.Context, w workspaces.Workspace) (plans.Entitlements, error) {
	id := w.Plan()
	if !id.Valid {
		return plans.NewEntitlements(nil), nil
	}
	p, err := i.plans.Get(ctx, id.IDV7)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return plans.NewEntitlements(nil), nil
	}
	if err != nil {
		return plans.Entitlements{}, fmt.Errorf("failed to get the current plan: %w", err)
	}
	return plans.NewEntitlements(p), nil
}

// excesses lists what a workspace has beyond a plan.
func (i *Instance) excesses(ctx context.Context, workspace types.IDV7, plan *plans.Plan) ([]Excess, error) {
	now := time.Now().UTC()
	q := i.db.Read().GetRepository()
	rows, err := q.SelectSaaSWorkspacesUsage(ctx, &repository.SelectSaaSWorkspacesUsageParams{
		Now: now, Since: monthStart(now), Workspace: types.NewNullIDV7FromIDV7(&workspace),
	})
	if err != nil {
		i.logger.Warn("failed to read the usage of a managed workspace", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 { // deleted meanwhile
		return nil, workspaces.ErrNoSuchWorkspace
	}
	inUse, err := q.SelectSaaSWorkspaceFeaturesUse(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to read the features a managed workspace uses", zap.Error(err))
		return nil, db.Error(err)
	}

	usage := rows[0]
	var out []Excess
	add := func(kind ExcessKind, key string, used int64, allowed *int64) {
		if allowed != nil && used > *allowed {
			out = append(out, Excess{Kind: kind, Key: key, Used: used, Allowed: *allowed})
		}
	}
	add(ExcessQuota, "users", usage.Seats, widen(plan.Users()))
	add(ExcessQuota, "storage", usage.StorageBytes, plan.Storage())
	add(ExcessQuota, "messages", usage.Messages, plan.Messages())
	add(ExcessQuota, "projects", usage.Projects, widen(plan.Projects()))
	add(ExcessQuota, "documents", usage.Documents, widen(plan.Documents()))
	if !plan.Includes(connections.PlanFeature) {
		add(ExcessFeature, string(connections.PlanFeature), inUse.SsoConnections, new(int64(0)))
	}
	if !plan.Includes(integrations.PlanFeature) {
		add(ExcessFeature, string(integrations.PlanFeature), inUse.Integrations, new(int64(0)))
	} else if limit, ok := plan.Limit(integrations.PlanLimitIntegrations); ok {
		add(ExcessLimit, string(integrations.PlanLimitIntegrations), inUse.Integrations, &limit)
	}
	return out, nil
}

// widen is an optional quota as an int64.
func widen(v *int32) *int64 {
	if v == nil {
		return nil
	}
	return new(int64(*v))
}
