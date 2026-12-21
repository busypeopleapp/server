package users

import (
	"context"
	"errors"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/pkg/useragent"
)

//go:generate bptool inputs -in $GOFILE

// sessionsPageSize is the page size of the sessions list without a Range.
const sessionsPageSize = 20

// HandleGetMeSessions lists a page of the caller's active sessions, in
// every workspace and outside any: the current one first, then the most
// recently used. Content-Range carries how many there are.
func (r *Resources) HandleGetMeSessions(ctx context.Context, in GetMeSessionsInput) (route.Response, error) {
	rows, total, err := r.auth.ListUserSessions(
		ctx,
		in.User.ID(),
		in.Session.ID,
		in.Offset(),
		in.LimitOr(sessionsPageSize),
	)
	if err != nil {
		return route.Response{}, err
	}
	out := UserSessionsOutput{List: make([]UserSessionOutput, 0, len(rows))}
	for _, row := range rows {
		out.List = append(out.List, r.getUserSessionOutput(ctx, row, in.Session.ID))
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleDeleteMeSession ends one of the caller's sessions, in any
// workspace: ended_elsewhere, or signed_out for the current one.
func (r *Resources) HandleDeleteMeSession(ctx context.Context, in DeleteMeSessionInput) (http.Header, error) {
	reason := auth.EndReasonEndedElsewhere
	if in.ID == in.Session.ID {
		reason = auth.EndReasonSignedOut
	}
	err := r.auth.EndUserSession(ctx, in.User.ID(), in.ID, reason)
	if errors.Is(err, auth.ErrSessionNotFound) {
		return nil, resterrors.NewNotFound(locale.Get(ctx).Get("session does not exist"))
	}
	return nil, err
}

// HandleDeleteMeSessions ends every session of the caller but the current
// one, in every workspace. It needs a recent sign-in: a stolen session
// must not sign its owner out everywhere.
func (r *Resources) HandleDeleteMeSessions(ctx context.Context, in DeleteMeSessionsInput) (route.Response, error) {
	if !auth.RecentlyAuthenticated(&in.Session, time.Now()) {
		return route.Response{}, resterrors.NewRecentAuthRequired()
	}
	ended, err := r.auth.EndOtherSessions(
		ctx, in.User.ID(), types.NewNullIDV7FromIDV7(&in.Session.ID), auth.EndReasonEndedElsewhere,
	)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: EndedSessionsOutput{Ended: len(ended)}}, nil
}

// RegisterSessionsRoutes registers the routes of the caller's sessions.
func (r *Resources) RegisterSessionsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/me/sessions", r.HandleGetMeSessions,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&UserSessionsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The sessions: the current one first, then the most recently used"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my sessions")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the caller's active sessions, in every workspace and outside any, by page (Range, 20 by default): the current one first, then the most recently used, Content-Range carrying how many there are. For each: the client that opened each one, the name of its device as the app gave it, its browser and system, the IP and location at sign-in, its workspace, and which one is making the request (current). Unknown values are null. The sockets of the user get a sessions.changed frame when a session starts or ends.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/me/sessions/{session_id}", r.HandleDeleteMeSession,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Session ended")),
		route.WithResponse(
			http.StatusNotFound,
			resterrors.NewNotFound(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not an active session of the caller"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "End one of my sessions")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends one of the caller's sessions, in any workspace. Its device is told why: ended_elsewhere (signed_out for the current session) in a 401 SessionEnded, and its realtime sockets close with 4401.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodDelete, "/me/sessions", r.HandleDeleteMeSessions,
		route.WithResponse(http.StatusOK, &EndedSessionsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Sessions ended")),
		route.WithResponse(
			http.StatusForbidden,
			resterrors.NewRecentAuthRequired(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The session's sign-in is not recent: POST /sessions/reauth first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "End my other sessions")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends every session of the caller but the current one, in every workspace (reason ended_elsewhere). Needs a recent sign-in (RecentAuthRequired).",
		)),
	)
}

// getUserSessionOutput is the output of one of the user's sessions.
func (r *Resources) getUserSessionOutput(
	ctx context.Context,
	row *repository.SelectSessionsActiveByUserRow,
	current types.IDV7,
) UserSessionOutput {
	sess := row.Session
	kind, err := auth.ParseClientKind(sess.ClientKind)
	if err != nil {
		kind = auth.ClientKindUnknown
	}
	info := useragent.Parse(sess.UserAgent)
	out := UserSessionOutput{
		ID:         sess.ID,
		Name:       db.ToStringPTR(sess.Name),
		DeviceName: db.ToStringPTR(sess.DeviceName),
		Client: UserSessionClientOutput{
			Kind:    kind.String(),
			Name:    clientName(locale.Get(ctx), kind),
			Version: db.ToStringPTR(sess.ClientVersion),
		},
		Browser:    nullIfEmpty(info.Browser),
		OS:         nullIfEmpty(info.OS),
		Method:     sess.Method,
		Created:    sess.Created,
		LastUsedAt: sess.LastUsedAt,
		ExpiresAt:  sess.Expiration,
		Current:    sess.ID == current,
	}
	if name, ok := r.signin.MethodName(ctx, sess.Method); ok {
		out.MethodName = &name
	}
	if sess.Ip != nil {
		out.IP = new(sess.Ip.String())
	}
	if sess.Country.Valid && sess.Country.String != "" {
		out.Location = &UserSessionLocationOutput{
			Country: sess.Country.String,
			Region:  db.ToStringPTR(db.NullString(sess.Region.String)),
			City:    db.ToStringPTR(db.NullString(sess.City.String)),
		}
	}
	if sess.Workspace.Valid {
		out.Workspace = &UserSessionWorkspaceOutput{
			ID:   sess.Workspace.IDV7,
			Name: row.WorkspaceName.String,
			Slug: row.WorkspaceSlug.String,
		}
	}
	return out
}

// clientName names a kind of client for people, in their locale.
func clientName(loc i18n.Locale, kind auth.ClientKind) string {
	switch kind {
	case auth.ClientKindWeb:
		return loc.GetC("client kind", "Web browser")
	case auth.ClientKindDesktop:
		return loc.GetC("client kind", "Desktop app")
	case auth.ClientKindAndroid:
		return loc.GetC("client kind", "Android app")
	case auth.ClientKindIphone:
		return loc.GetC("client kind", "iPhone app")
	case auth.ClientKindIpad:
		return loc.GetC("client kind", "iPad app")
	case auth.ClientKindCli:
		return loc.GetC("client kind", "Command line app")
	case auth.ClientKindUnknown:
		fallthrough
	default:
		return loc.GetC("client kind", "Unknown device")
	}
}

// nullIfEmpty is nil for an empty string.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
