package guest

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetInvitation tells what a link opens, and who it is for.
func (r *Resources) HandleGetInvitation(ctx context.Context, in LinkInput) (route.Response, error) {
	link, err := r.guests.OpenLink(ctx, in.Link)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "open an invitation link")
	}
	return route.Response{StatusCode: http.StatusOK, Response: InvitationOutput{
		Kind: string(link.Invitation.Kind()), Workspace: link.Workspace.Name(), Inviter: r.guests.Inviter(ctx, link),
		Email: guests.MaskEmail(link.Invitation.Email), Guest: link.Guest,
		Code: CodeOutput{Length: guests.CodeLength, Lifetime: int(guests.CodeLifetime.Seconds())},
	}}, nil
}

// HandlePostCode mails a code to who a link is for.
func (r *Resources) HandlePostCode(ctx context.Context, in LinkInput) (route.Response, error) {
	if err := r.guests.SendCode(ctx, in.Link, locale.Get(ctx)); err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "send a code")
	}
	return route.Response{StatusCode: http.StatusOK, Response: CodeSentOutput{
		ResendIn: int(guests.CodeResendDelay.Seconds()),
	}}, nil
}

// HandlePostSession opens a guest's session with their code.
func (r *Resources) HandlePostSession(ctx context.Context, in PostSessionInput) (route.Response, error) {
	token, s, err := r.guests.NewSession(ctx, in.Link, in.Code, guests.Device{
		UserAgent: in.UserAgent, IP: remoteaddr.Get(ctx).IP,
	})
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "open a guest session")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: NewSessionOutput{
		SessionOutput: getSessionOutput(s), Token: token,
	}}, nil
}

// HandleGetSession checks a guest's session against a link.
func (r *Resources) HandleGetSession(ctx context.Context, in SessionInput) (route.Response, error) {
	_, s, err := r.guests.Authenticate(ctx, in.Link, in.GuestSession)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "check a guest session")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getSessionOutput(s)}, nil
}

// HandlePatchSession names a guest.
func (r *Resources) HandlePatchSession(ctx context.Context, in PatchSessionInput) (route.Response, error) {
	s, err := r.guests.SetName(ctx, in.Link, in.GuestSession, in.Name)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "name a guest")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getSessionOutput(s)}, nil
}

// withLinkErrors documents the errors of a link, on every guest route.
func withLinkErrors() route.Option {
	loc := i18n.DefaultLocale
	return func(o *route.Options) error {
		for _, opt := range []route.Option{
			route.WithResponse(http.StatusNotFound, resterrors.NewGuestLinkInvalid(), loc.GetD(
				route.SPECS_DOC_DOMAIN, "The link is unknown, or was replaced (GuestLinkInvalid)")),
			route.WithResponse(http.StatusGone, resterrors.NewGuestInvitationExpired(), loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The invitation is over (GuestInvitationExpired, GuestInvitationRevoked), or its call ended (GuestCallEnded)")),
			route.WithResponse(http.StatusForbidden, resterrors.NewGuestAccessDisabled(), loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Guest access is off (GuestAccessDisabled), or the workspace is locked, the page in the trash or the channel of the call not public any more (GuestLinkUnavailable)")),
		} {
			if err := opt(o); err != nil {
				return err
			}
		}
		return nil
	}
}

// withSessionErrors documents the errors of a guest's session, with those
// of its link.
func withSessionErrors() route.Option {
	loc := i18n.DefaultLocale
	return func(o *route.Options) error {
		if err := withLinkErrors()(o); err != nil {
			return err
		}
		return route.WithResponse(http.StatusUnauthorized, resterrors.NewGuestSessionInvalid(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The session is over, unknown, or of another guest: a code is needed (GuestSessionInvalid)"))(o)
	}
}

// RegisterGetInvitationRoute registers GET /invitation.
func (r *Resources) RegisterGetInvitationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/invitation", r.HandleGetInvitation,
		route.WithResponse(http.StatusOK, &InvitationOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The invitation")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read what an invitation link opens")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells what a link opens and who it is for, before any code is given. It sends and records nothing.",
		)),
		withLinkErrors(),
		route.WithRatelimitAnonymous(60),
	)
}

// RegisterPostCodeRoute registers POST /code.
func (r *Resources) RegisterPostCodeRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/code", r.HandlePostCode,
		route.WithResponse(http.StatusOK, &CodeSentOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The code is sent")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Send a guest their code")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Mails a one-time code to who the link is for; the previous one stops working. One a minute and 10 a day: 429 RateLimit past that, with data.retry_in. 501 NoMailing when the instance sends no mail.",
		)),
		withLinkErrors(),
		route.WithRatelimitAnonymous(10),
	)
}

// RegisterPostSessionRoute registers POST /session.
func (r *Resources) RegisterPostSessionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/session", r.HandlePostSession,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &NewSessionOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The session")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open a guest session with a code")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Opens a session with the code received by email, entered with the link it was asked with. It works for every link of the same guest (guest in GET /guest/invitation). 401 GuestCodeInvalid for a wrong code, with data.attempts_left; 429 GuestCodeTooManyAttempts and 410 GuestCodeExpired: ask for another code.",
		)),
		withLinkErrors(),
		route.WithRatelimitAnonymous(20),
	)
}

// RegisterGetSessionRoute registers GET /session.
func (r *Resources) RegisterGetSessionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/session", r.HandleGetSession,
		route.WithResponse(http.StatusOK, &SessionOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The session")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Check a guest session")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Checks a session kept by a browser against a link. 401 GuestSessionInvalid when it is over, unknown, or of another guest: a code is needed.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(60),
	)
}

// RegisterPatchSessionRoute registers PATCH /session.
func (r *Resources) RegisterPatchSessionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/session", r.HandlePatchSession,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &SessionOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The session")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Name a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Gives the guest the name members see, for all their invitations in the workspace. 401 GuestSessionInvalid: a code is needed.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(30),
	)
}
