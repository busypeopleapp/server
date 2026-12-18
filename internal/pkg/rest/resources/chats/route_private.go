package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// defaultMLSListLimit is the number of commits or welcomes listed when the
// caller asks for none in particular.
const defaultMLSListLimit = 100

// HandlePostCommit posts an MLS commit to a private chat's group.
func (r *Resources) HandlePostCommit(ctx context.Context, in PostCommitInput) (route.Response, error) {
	welcomes := slicesteroid.Map(in.Welcomes, func(w WelcomeInput) module.WelcomeParams {
		return module.WelcomeParams{Device: w.Device, Welcome: w.Welcome}
	})
	epoch, err := r.chats.PostCommit(ctx, in.WorkspaceID, in.ID, module.CommitParams{
		Device:     in.Device,
		Generation: *in.Generation,
		Epoch:      in.Epoch,
		Commit:     in.Commit,
		Welcomes:   welcomes,
		Actor:      userActor(in.AuthenticatedWorkspaceUser),
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "post MLS commit")
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response: EpochOutput{
			Generation: numbers.Unsigned[uint64](*in.Generation),
			Epoch:      numbers.Unsigned[uint64](epoch),
		},
	}, nil
}

// HandleGetCommits lists the MLS commits of a private chat.
func (r *Resources) HandleGetCommits(ctx context.Context, in GetCommitsInput) (route.Response, error) {
	limit := in.Limit
	if limit == 0 {
		limit = defaultMLSListLimit
	}
	list, err := r.chats.Commits(ctx, in.WorkspaceID, in.ID, in.From, limit, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list MLS commits")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   CommitsOutput{List: slicesteroid.Map(list, getCommitOutput)},
	}, nil
}

// HandleGetWelcomes lists the MLS welcomes waiting for a device.
func (r *Resources) HandleGetWelcomes(ctx context.Context, in GetWelcomesInput) (route.Response, error) {
	limit := in.Limit
	if limit == 0 {
		limit = defaultMLSListLimit
	}
	list, err := r.chats.Welcomes(ctx, in.WorkspaceID, in.Device, limit, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list MLS welcomes")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   WelcomesOutput{List: slicesteroid.Map(list, getWelcomeOutput)},
	}, nil
}

// HandleDeleteWelcome drops a welcome a device processed.
func (r *Resources) HandleDeleteWelcome(ctx context.Context, in DeleteWelcomeInput) (http.Header, error) {
	if err := r.chats.AckWelcome(
		ctx,
		in.WorkspaceID,
		in.Device,
		in.WelcomeID,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "drop MLS welcome")
	}
	return nil, nil
}

// RegisterPostCommitRoute registers POST /{id}/mls/commits.
func (r *Resources) RegisterPostCommitRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/mls/commits", gate(r, r.HandlePostCommit),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &EpochOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Commit stored")),
		route.WithResponse(http.StatusConflict, resterrors.NewConflict(),
			loc.GetD(route.SPECS_DOC_DOMAIN, "Another commit came first: fetch it and try again")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Post an MLS commit")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Stores an MLS commit of a private chat's group, made by a device of an active member at the chat's current epoch, with the welcomes of the devices it adds; their owners stop pending. The server never reads MLS content: members' clients check commits",
		)),
	)
}

// RegisterGetCommitsRoute registers GET /{id}/mls/commits.
func (r *Resources) RegisterGetCommitsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/mls/commits", gate(r, r.HandleGetCommits),
		route.WithResponse(http.StatusOK, &CommitsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The commits")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List MLS commits")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the MLS commits of a private chat from an epoch on, oldest first, for an active member's device to catch up",
		)),
	)
}

// RegisterGetWelcomesRoute registers GET /mls/welcomes.
func (r *Resources) RegisterGetWelcomesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/mls/welcomes", gate(r, r.HandleGetWelcomes),
		route.WithResponse(http.StatusOK, &WelcomesOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The welcomes")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List MLS welcomes")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the MLS welcomes waiting for a device of the caller in the workspace, oldest first: the private chats it was added to",
		)),
	)
}

// RegisterDeleteWelcomeRoute registers DELETE /mls/welcomes/{welcome_id}.
func (r *Resources) RegisterDeleteWelcomeRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodDelete,
		"/mls/welcomes/{welcome_id}",
		gate(r, r.HandleDeleteWelcome),
		route.WithAllowedInReadOnly(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Welcome dropped")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Drop an MLS welcome")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Drops a welcome the device processed",
		)),
	)
}
