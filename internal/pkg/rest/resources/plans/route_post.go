package plans

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost handles the POST request to create a new plan.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	q, err := r.plans.Create(ctx, plansPkg.CreateParams{
		Name:             in.Name,
		Users:            in.Users,
		Storage:          in.Storage,
		Messages:         in.Messages,
		Projects:         in.Projects,
		Documents:        in.Documents,
		CallParticipants: in.CallParticipants,
		CallHours:        in.CallHours,
		Description:      in.Description,
		Features:         toFeatures(in.Features),
		Limits:           toLimits(in.Limits),
	})
	if err != nil {
		if e := contentsError(ctx, err); e != nil {
			return route.Response{}, e
		}
		if errors.Is(err, plansPkg.ErrNameAlreadyExists) {
			return route.Response{}, resterrors.NewConflict(
				locale.Get(ctx).Get("a plan with this name already exists"),
			)
		}
		return route.Response{}, fmt.Errorf("failed to create plan: %w", err)
	}

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   getPlanOutput(q),
	}, nil
}

// RegisterPostRoute registers the POST route for creating a plan.
func (r *Resources) RegisterPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"",
		r.HandlePost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&PlanOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created plan information"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A plan with this name already exists"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Unknown feature or limit"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a plan")),
		route.WithDescription(
			loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a new plan with the given limits"),
		),
	)
}
