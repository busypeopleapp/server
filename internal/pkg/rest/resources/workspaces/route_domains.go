package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetDomains lists the domains of the workspace.
func (r *Resources) HandleGetDomains(ctx context.Context, in GetDomainsInput) (route.Response, error) {
	list, err := r.domains.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the domains: %w", err)
	}
	out := DomainsOutput{List: make([]DomainOutput, 0, len(list))}
	for _, d := range list {
		out.List = append(out.List, getDomainOutput(d))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostDomain adds a pending domain to the workspace.
func (r *Resources) HandlePostDomain(ctx context.Context, in PostDomainInput) (route.Response, error) {
	loc := locale.Get(ctx)
	d, err := r.domains.Add(ctx, in.WorkspaceID, in.Domain, in.User.ID())
	switch {
	case errors.Is(err, domains.ErrInvalidDomain):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("domain", loc.Get("not a domain name"))
		return route.Response{}, restErr
	case errors.Is(err, domains.ErrTooManyDomains):
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError("domain", loc.Get("the workspace has too many domains"))
		return route.Response{}, restErr
	case errors.Is(err, domains.ErrDomainExists):
		return route.Response{}, resterrors.NewConflict(loc.Get("the workspace already added this domain"))
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to add the domain: %w", err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getDomainOutput(d)}, nil
}

// HandlePostDomainVerify looks up the TXT record of a domain, and verifies
// it when found.
func (r *Resources) HandlePostDomainVerify(ctx context.Context, in DomainInput) (route.Response, error) {
	loc := locale.Get(ctx)
	d, err := r.domains.Verify(ctx, in.WorkspaceID, in.DomainID, in.User.ID())
	switch {
	case errors.Is(err, domains.ErrNoSuchDomain):
		return route.Response{}, resterrors.NewNotFound()
	case errors.Is(err, domains.ErrDomainTaken):
		return route.Response{}, resterrors.NewDomainTaken()
	case errors.Is(err, domains.ErrRecordNotFound):
		return route.Response{}, resterrors.NewDomainNotVerified()
	case errors.Is(err, domains.ErrLookupFailed):
		return route.Response{}, resterrors.NewDomainNotVerified(loc.Get("the DNS did not answer"))
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to verify the domain: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getDomainOutput(d)}, nil
}

// HandleDeleteDomain removes a domain of the workspace.
func (r *Resources) HandleDeleteDomain(ctx context.Context, in DomainInput) (http.Header, error) {
	err := r.domains.Remove(ctx, in.WorkspaceID, in.DomainID, in.User.ID())
	if errors.Is(err, domains.ErrNoSuchDomain) {
		return nil, resterrors.NewNotFound()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to remove the domain: %w", err)
	}
	return nil, nil
}

// RegisterDomainRoutes registers the routes of the workspace's domains,
// before GET /{id}, which would take GET /domains.
func (r *Resources) RegisterDomainRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/domains",
		r.HandleGetDomains,
		route.WithResponse(
			http.StatusOK,
			&DomainsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The domains of the workspace"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Lists the workspace's domains")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the domains the workspace added, by name, with their status and the TXT record that proves them. A verified domain lets the workspace's own identity providers sign in the emails of that domain",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/domains",
		r.HandlePostDomain,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&DomainOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The domain, pending"),
		),
		route.WithResponse(
			http.StatusConflict,
			resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The workspace already added this domain"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Adds a domain to the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds a domain, pending until its TXT record is found: add record_name with the value record_value to the domain's DNS, then verify it. At most 20 domains",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/domains/{domain_id}/verify",
		r.HandlePostDomainVerify,
		route.WithRatelimitAuthenticated(20),
		route.WithResponse(http.StatusOK, &DomainOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The domain, verified")),
		route.WithResponse(
			http.StatusConflict,
			resterrors.NewDomainTaken(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another workspace verified this domain"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewDomainNotVerified(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The TXT record was not found, or the DNS did not answer"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Verifies a domain")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Looks up the domain's TXT record and verifies the domain when it holds record_value. A domain is verified for one workspace at most. Verified domains are checked again daily: a check that does not find the record suspends the domain, and a domain suspended for a week goes back to pending. Verifying a suspended domain whose record is back resumes it",
		)),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/domains/{domain_id}",
		r.HandleDeleteDomain,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "The domain is removed")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Removes a domain of the workspace")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Removes a domain: the workspace's identity providers no longer sign in its emails",
		)),
	)
}
