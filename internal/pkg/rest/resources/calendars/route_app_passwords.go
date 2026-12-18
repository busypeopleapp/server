package calendars

import (
	"context"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/caldav"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetAppPasswords lists the caller's CalDAV app passwords.
func (r *Resources) HandleGetAppPasswords(ctx context.Context, in AppPasswordsInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.calendars.AppPasswords(ctx, in.WorkspaceID, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list app passwords")
	}
	out := AppPasswordsOutput{List: make([]AppPasswordOutput, 0, len(list))}
	for _, p := range list {
		out.List = append(out.List, getAppPasswordOutput(p))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostAppPassword makes a CalDAV app password, and gives it once
// with what to sign in with.
func (r *Resources) HandlePostAppPassword(ctx context.Context, in PostAppPasswordInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	p, password, err := r.calendars.CreateAppPassword(ctx, in.WorkspaceID, in.Name, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "make an app password")
	}
	out := getAppPasswordOutput(p)
	username := in.User.Email()
	server := strings.TrimSuffix(r.publicURL, "/") + caldav.Path + "/"
	out.Password, out.Username, out.ServerURL = &password, &username, &server
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandleDeleteAppPassword revokes a CalDAV app password of the caller.
func (r *Resources) HandleDeleteAppPassword(ctx context.Context, in AppPasswordInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.DeleteAppPassword(ctx, in.WorkspaceID, in.ID, a); err != nil {
		return nil, handleErr(ctx, err, "revoke an app password")
	}
	return nil, nil
}

// RegisterGetAppPasswordsRoute registers GET /app-passwords.
func (r *Resources) RegisterGetAppPasswordsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/app-passwords", r.HandleGetAppPasswords,
		route.WithResponse(http.StatusOK, &AppPasswordsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "My app passwords")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my CalDAV app passwords")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the caller's app passwords of the workspace, for calendar apps reading their calendars over CalDAV (read-only), without the passwords",
		)),
	)
}

// RegisterPostAppPasswordRoute registers POST /app-passwords.
func (r *Resources) RegisterPostAppPasswordRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/app-passwords", r.HandlePostAppPassword,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&AppPasswordOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The app password, with the password, user name and server address"),
		),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewPlanLimit(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The workspace's plan does not include external calendar sync (PlanLimit), or its admins turned it off (Forbidden, workspace setting calendars.sync)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Make a CalDAV app password")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes an app password for a calendar app to read the caller's calendars of the workspace over CalDAV, read-only: their personal calendars, the shared ones they subscribed to (or manage) and read in full, and their projects'. The password is given only now; at most 20 (409).",
		)),
	)
}

// RegisterDeleteAppPasswordRoute registers DELETE /app-passwords/{id}.
func (r *Resources) RegisterDeleteAppPasswordRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/app-passwords/{id}", r.HandleDeleteAppPassword,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "App password revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a CalDAV app password")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes an app password of the caller: apps using it can no longer sign in",
		)),
	)
}
