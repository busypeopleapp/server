package plans

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Entitlements are what a workspace's plan allows: everything without a
// plan (self-hosted instances, or a workspace left without one).
type Entitlements struct {
	plan *Plan
}

// NewEntitlements returns what a plan allows; everything for a nil one.
func NewEntitlements(plan *Plan) Entitlements {
	return Entitlements{plan: plan}
}

// Plan returns the workspace's plan; nil without one.
func (e Entitlements) Plan() *Plan {
	return e.plan
}

// Includes tells whether the workspace may use a feature.
func (e Entitlements) Includes(f Feature) bool {
	return e.plan == nil || e.plan.Includes(f)
}

// Limit returns the plan's limit on settings; false when there is none.
func (e Entitlements) Limit(k LimitKey) (int64, bool) {
	if e.plan == nil {
		return 0, false
	}
	return e.plan.Limit(k)
}

// Snapshot returns the entitlements as plan messages carry them, the
// call_participants column among the limits.
func (e Entitlements) Snapshot() messages.Entitlements {
	if e.plan == nil {
		return messages.Entitlements{}
	}
	out := messages.Entitlements{Planned: true, Limits: map[string]int64{}}
	for _, f := range e.plan.Features() {
		out.Features = append(out.Features, string(f))
	}
	for k, v := range e.plan.Limits() {
		out.Limits[string(k)] = v
	}
	if v, ok := e.plan.Limit(LimitCallParticipants); ok {
		out.Limits[string(LimitCallParticipants)] = v
	}
	return out
}

// EntitlementsFromSnapshot rebuilds entitlements carried by a plan message.
func EntitlementsFromSnapshot(s messages.Entitlements) Entitlements {
	if !s.Planned {
		return Entitlements{}
	}
	features := make([]Feature, 0, len(s.Features))
	for _, f := range s.Features {
		features = append(features, Feature(f))
	}
	limits := make(map[LimitKey]int64, len(s.Limits))
	row := &repository.Plan{}
	for k, v := range s.Limits {
		if LimitKey(k) == LimitCallParticipants {
			row.CallParticipants = db.FromInt4(int32(min(v, math.MaxInt32)))
			continue
		}
		limits[LimitKey(k)] = v
	}
	return NewEntitlements(NewPlan(row, features, limits))
}

// workspacePlanTTL is how long the plan of a workspace is cached: a plan
// assigned or removed elsewhere applies within it.
const workspacePlanTTL = time.Minute

// Entitlements returns what a workspace's plan allows. A plan that no
// longer exists allows everything, like no plan.
func (i *Instance) Entitlements(ctx context.Context, workspace types.IDV7) (Entitlements, error) {
	var plan types.NullIDV7
	if err := i.cache.Once(ctx, workspacePlanCacheKey(workspace), &plan, workspacePlanTTL,
		func(ctx context.Context) (any, error) {
			row, err := i.db.Read().GetRepository().SelectWorkspacePlan(ctx, workspace)
			if db.IsErrNotFound(err) {
				return types.NullIDV7{}, nil
			}
			if err != nil {
				return nil, err
			}
			return row.Plan, nil
		}); err != nil {
		i.logger.Warn("failed to read the plan of a workspace", zap.Error(err))
		return Entitlements{}, db.Error(err)
	}
	if !plan.Valid {
		return Entitlements{}, nil
	}
	p, err := i.Get(ctx, plan.IDV7)
	if err != nil {
		if errors.Is(err, ErrNoSuchPlan) {
			return Entitlements{}, nil
		}
		return Entitlements{}, fmt.Errorf("failed to read a workspace's plan: %w", err)
	}
	return NewEntitlements(p), nil
}

// ForgetWorkspace drops the cached plan of a workspace, once another is
// assigned.
func (i *Instance) ForgetWorkspace(ctx context.Context, workspace types.IDV7) {
	i.cache.Delete(ctx, workspacePlanCacheKey(workspace))
}

func workspacePlanCacheKey(workspace types.IDV7) string {
	return "workspace_plan:" + workspace.String()
}
