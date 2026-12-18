package users

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/onboarding"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetOnboarding returns the caller's checklist in the session
// workspace.
func (r *Resources) HandleGetOnboarding(ctx context.Context, in GetOnboardingInput) (route.Response, error) {
	c, err := r.onboarding.Get(ctx, in.WorkspaceID, in.User.ID())
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: getOnboardingOutput(c)}, nil
}

// HandlePatchOnboarding skips or brings back a step of the caller's
// checklist, dismisses it or brings it back, or starts it over.
func (r *Resources) HandlePatchOnboarding(ctx context.Context, in PatchOnboardingInput) (route.Response, error) {
	loc := locale.Get(ctx)
	set := 0
	for _, given := range []bool{in.Skip != "", in.Unskip != "", in.Done != "", in.Dismiss != nil, in.Reset != nil} {
		if given {
			set++
		}
	}
	if set != 1 {
		return route.Response{}, resterrors.NewInvalidRequest(
			loc.Get("give one of skip, unskip, done, dismiss or reset"),
		)
	}
	if in.Reset != nil && !*in.Reset {
		restErr := resterrors.NewInvalidRequest(loc.Get("reset can only be true"))
		restErr.FieldError("reset", loc.Get("reset can only be true"))
		return route.Response{}, restErr
	}
	ws, user := in.WorkspaceID, in.User.ID()
	var c onboarding.Checklist
	var err error
	switch {
	case in.Skip != "":
		c, err = r.onboarding.Skip(ctx, ws, user, onboarding.Step(in.Skip), true)
	case in.Unskip != "":
		c, err = r.onboarding.Skip(ctx, ws, user, onboarding.Step(in.Unskip), false)
	case in.Done != "":
		c, err = r.onboarding.Done(ctx, ws, user, onboarding.Step(in.Done))
	case in.Reset != nil:
		c, err = r.onboarding.Reset(ctx, ws, user)
	default:
		c, err = r.onboarding.Dismiss(ctx, ws, user, *in.Dismiss)
	}
	if errors.Is(err, onboarding.ErrUnknownStep) || errors.Is(err, onboarding.ErrNotReported) {
		return route.Response{}, onboardingStepError(ctx, in)
	}
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: getOnboardingOutput(c)}, nil
}

// RegisterOnboardingRoutes registers GET and PATCH /me/onboarding.
func (r *Resources) RegisterOnboardingRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/me/onboarding", r.HandleGetOnboarding,
		route.WithResponse(http.StatusOK, &OnboardingOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The checklist")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get my setup checklist")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the caller's \"Get set up\" checklist in the session workspace. Each step is done from what the caller did, read live and never stored: profile (a first and last name, or a nickname), time_zone (a profile time zone), encryption (an encryption identity with an active device), calls (camera, microphone and speaker set up: reported done by the client, PATCH done), palette (the command palette opened: reported done by the client, PATCH done), projects (a project of the workspace, done right away when it has none), calendar_app (a CalDAV app password or an .ics link in the workspace; left out while calendars are off), hello (a message in a channel of the workspace that is not private). The checklist is completed once every step is done or skipped, and stays so; dismissed when hidden before. Members from before the checklist were completed when they joined.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/me/onboarding", r.HandlePatchOnboarding,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &OnboardingOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The checklist")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Skip a setup step, dismiss or reset the checklist")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Changes the caller's checklist in the session workspace, one change a call: skip a step (a step done stays done), unskip it, report calls or palette done (done: calls or palette; the server cannot read them), dismiss the checklist (dismiss: true) and bring it back (dismiss: false), or start it over (reset: true): skipped steps, dismissal and completion are forgotten, it is active again with its steps read live, as for a new member (completed at once if every step is done; calls and palette reported again). 422 for an unknown step, done with another step than calls or palette, more than one change, or reset: false.",
		)),
	)
}

// onboardingStepError is the 422 of a step that is unknown, or reported
// done though the server reads it.
func onboardingStepError(ctx context.Context, in PatchOnboardingInput) *resterrors.Error {
	loc := locale.Get(ctx)
	if in.Done != "" {
		restErr := resterrors.NewInvalidRequest(loc.Get("only calls and palette are reported done"))
		restErr.FieldError("done", loc.Get("only calls and palette are reported done"))
		return restErr
	}
	field := "skip"
	if in.Unskip != "" {
		field = "unskip"
	}
	restErr := resterrors.NewInvalidRequest(loc.Get("unknown step"))
	restErr.FieldError(
		field,
		loc.Get("give profile, time_zone, encryption, calls, palette, projects, calendar_app or hello"),
	)
	return restErr
}

// getOnboardingOutput maps a checklist.
func getOnboardingOutput(c onboarding.Checklist) OnboardingOutput {
	out := OnboardingOutput{
		State: string(c.State), CompletedAt: c.CompletedAt, DismissedAt: c.DismissedAt,
		Steps: make([]OnboardingStepOutput, 0, len(c.Steps)),
	}
	for _, s := range c.Steps {
		out.Steps = append(out.Steps, OnboardingStepOutput{
			Key: string(s.Key), Status: string(s.Status), DoneAt: s.DoneAt, SkippedAt: s.SkippedAt,
		})
	}
	return out
}
