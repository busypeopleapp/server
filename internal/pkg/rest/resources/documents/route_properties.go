package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetProperties returns the properties of a page. It needs the view
// level.
func (r *Resources) HandleGetProperties(ctx context.Context, in DocumentInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	p, err := r.documents.Properties(ctx, in.DocumentID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read page properties: %w", err)
	}
	categories, err := r.labelCategoriesFor(ctx, in.WorkspaceID, p.Labels)
	if err != nil {
		return route.Response{}, err
	}
	out := getPropertiesOutput(p, categories)
	if out.Template, err = r.documents.IsTemplate(ctx, in.DocumentID); err != nil {
		return route.Response{}, fmt.Errorf("failed to read page properties: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutProperties replaces the properties of a page. It needs the edit
// level.
func (r *Resources) HandlePutProperties(ctx context.Context, in PutPropertiesInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelEdit); err != nil {
		return route.Response{}, err
	}
	values, err := labelsrest.Values(in.Labels, r.categoriesOf(ctx, in.WorkspaceID))
	if err != nil {
		return route.Response{}, labelsrest.Error(ctx, err)
	}
	params := docsModule.SetPropertiesParams{Reviewers: in.Reviewers, Labels: values, Actor: &in.Session.User}
	if in.Status != nil {
		params.Status = new(docsModule.Status(*in.Status))
	}
	if in.ReviewDate != nil {
		date, errDate := time.Parse(time.DateOnly, *in.ReviewDate)
		if errDate != nil {
			return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("invalid review date"))
		}
		params.ReviewDate = &date
	}
	p, err := r.documents.SetProperties(ctx, in.WorkspaceID, in.DocumentID, params)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	categories, err := r.labelCategoriesFor(ctx, in.WorkspaceID, p.Labels)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: getPropertiesOutput(p, categories)}, nil
}

// RegisterPropertyRoutes registers the page properties routes.
func (r *Resources) RegisterPropertyRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/properties", r.HandleGetProperties,
		route.WithResponse(http.StatusOK, &PropertiesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Page properties")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get page properties")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Returns the status, review date, reviewers and labels of a page. Needs the view level.")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{document_id}/properties", r.HandlePutProperties,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &PropertiesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Page properties")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set page properties")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			//nolint:lll // A single literal for xgettext.
			"Replaces the status, review date, reviewers and labels of a page. Needs the edit level. When the review date comes, its reviewers (or owners without reviewers) are notified.",
		)),
	)
}

// propertiesError maps the errors of page properties and labels.
func propertiesError(ctx context.Context, err error) error {
	if restErr := labelsrest.RESTError(ctx, err); restErr != nil {
		return restErr
	}
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrInvalidReviewer):
		restErr := resterrors.NewInvalidRequest(loc.Get("reviewers are active members of the workspace"))
		restErr.FieldError("reviewers", loc.Get("reviewers are active members of the workspace"))
		return restErr
	case errors.Is(err, docsModule.ErrInvalidStatus), errors.Is(err, docsModule.ErrTooManyProperties):
		return resterrors.NewInvalidRequest(loc.Get("invalid page properties"))
	}
	return nil
}

func getPropertiesOutput(p docsModule.Properties, categories []labels.Category) PropertiesOutput {
	out := PropertiesOutput{
		Reviewers: nonNil(p.Reviewers), Labels: labelsrest.Labels(p.Labels, categories),
		UpdatedAt: p.UpdatedAt, UpdatedBy: p.UpdatedBy,
	}
	if p.Status != nil {
		out.Status = new(string(*p.Status))
	}
	if p.ReviewDate != nil {
		out.ReviewDate = new(p.ReviewDate.Format(time.DateOnly))
	}
	return out
}
