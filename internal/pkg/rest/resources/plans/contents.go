package plans

import (
	"context"
	"errors"

	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/slicesteroid"
)

// toFeatures converts the features of an input.
func toFeatures(fs []string) []plansPkg.Feature {
	if fs == nil {
		return nil
	}
	return slicesteroid.Map(fs, func(f string) plansPkg.Feature { return plansPkg.Feature(f) })
}

// toLimits converts the limits of an input.
func toLimits[V any](ls map[string]V) map[plansPkg.LimitKey]V {
	if ls == nil {
		return nil
	}
	out := make(map[plansPkg.LimitKey]V, len(ls))
	for k, v := range ls {
		out[plansPkg.LimitKey(k)] = v
	}
	return out
}

// contentsError maps an unknown feature or limit to a 422 on its field,
// or returns nil for any other error.
func contentsError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, plansPkg.ErrUnknownFeature):
		e := resterrors.NewInvalidRequest()
		e.FieldError("features", loc.Get("unknown feature, see GET /plans/features"))
		return e
	case errors.Is(err, plansPkg.ErrUnknownLimit):
		e := resterrors.NewInvalidRequest()
		e.FieldError("limits", loc.Get("unknown limit or negative value, see GET /plans/limits"))
		return e
	}
	return nil
}
