package guest

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCallConsent reads what a guest answered to the bots of the call
// they are in.
func (r *Resources) HandleGetCallConsent(ctx context.Context, in SessionInput) (route.Response, error) {
	list, err := r.guests.CallConsents(ctx, in.Link, in.GuestSession, locale.GetID(ctx))
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "read the consents of a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentsOutput(list)}, nil
}

// HandlePutCallConsent answers a bot of the call a guest is in.
func (r *Resources) HandlePutCallConsent(ctx context.Context, in PutCallConsentInput) (route.Response, error) {
	c, err := r.guests.AnswerCallBot(ctx, in.Link, in.GuestSession, in.Bot,
		repository.ChatCallBotAnswer(in.Answer), locale.GetID(ctx))
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "answer a bot of a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewConsentOutput(c)}, nil
}

// RegisterCallBotsRoutes registers the routes of the bots in the calls
// guests join.
func (r *Resources) RegisterCallBotsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/call/consent", r.HandleGetCallConsent,
		route.WithResponse(http.StatusOK, &callsrest.ConsentsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The bots that joined, and the guest's answers")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "The guest has no device in the call (ConsentNotInCall)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read who a call's bots hear, as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"For each bot that joined the call the guest is in: why it joined, its privacy terms, the guest's own answer, and the people whose audio it gets. Read it again on the media server's bots_changed frame, and after joining. 410 GuestCallEnded once the call ended.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(callConsentRateLimit),
	)
	rest.AddRoute(s, ResourceID, http.MethodPut, "/call/bots/{bot}/consent", r.HandlePutCallConsent,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &callsrest.ConsentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The answer")),
		route.WithResponse(http.StatusConflict, resterrors.NewConsentNotInCall(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The guest has no device in the call (ConsentNotInCall), to accept, or never had one, to refuse",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Let a bot hear you, or not, as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells whether the guest lets a bot get their audio, on all their devices, for this call. They may change their mind at any time. 410 ConsentBotGone once the bot left, GuestCallEnded once the call ended: only the latter ends the visit.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(callConsentRateLimit),
	)
}

// callConsentRateLimit is how many consents an address reads or gives a
// minute: several guests may share one, and all read again at once when a
// bot, or whom it hears, changes.
const callConsentRateLimit = 300
