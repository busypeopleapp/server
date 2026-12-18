package plans

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrNoSuchPlan is returned when a requested plan does not exist.
var ErrNoSuchPlan = errors.New("no such plan")

const planCacheTTL = 10 * time.Minute

// Get retrieves a plan by its identifier, with its features and limits
// on settings.
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*Plan, error) {
	var c cachedPlan
	if err := i.cache.Once(
		ctx,
		planCacheKey(id),
		&c,
		planCacheTTL,
		func(ctx context.Context) (any, error) {
			q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
			row, err := q.SelectPlanByID(ctx, id)
			if err != nil {
				return nil, err
			}
			plans, err := i.withContents(ctx, q, []*repository.Plan{row})
			if err != nil {
				return nil, err
			}
			return cachedOf(plans[0]), nil
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchPlan
		}
		i.logger.Warn("failed to get plan by id", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	return c.plan(), nil
}

// cachedPlan is a plan as the cache keeps it.
type cachedPlan struct {
	Row      *repository.Plan   `json:"row"`
	Features []Feature          `json:"features"`
	Limits   map[LimitKey]int64 `json:"limits"`
}

func cachedOf(p *Plan) cachedPlan {
	return cachedPlan{Row: p.data, Features: p.features, Limits: p.limits}
}

func (c cachedPlan) plan() *Plan {
	return NewPlan(c.Row, c.Features, c.Limits)
}

// withContents loads the features and limits on settings of plans.
func (i *Instance) withContents(ctx context.Context, q repository.Querier, rows []*repository.Plan) ([]*Plan, error) {
	ids := make([]types.IDV7, 0, len(rows))
	byID := make(map[types.IDV7]*Plan, len(rows))
	out := make([]*Plan, 0, len(rows))
	for _, r := range rows {
		p := NewPlan(r, nil, nil)
		ids = append(ids, r.ID)
		byID[r.ID] = p
		out = append(out, p)
	}
	if len(ids) == 0 {
		return out, nil
	}
	features, err := q.SelectPlansFeatures(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, f := range features {
		if p := byID[f.Plan]; p != nil {
			p.features = append(p.features, Feature(f.Feature))
		}
	}
	limits, err := q.SelectPlansLimits(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, l := range limits {
		if p := byID[l.Plan]; p != nil {
			p.limits[LimitKey(l.Key)] = l.Value
		}
	}
	return out, nil
}

func planCacheKey(id types.IDV7) string {
	return fmt.Sprintf("plan:%s", id.String())
}
