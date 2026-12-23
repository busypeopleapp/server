package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	workspacesResource "busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePost creates a user without a password, in one transaction: their
// account with its names, their membership of each workspace, and their
// instance admin rights if asked. They are invited to the first workspace,
// by mail or, when the instance has mailing disabled, with the link the
// response carries.
func (r *Resources) HandlePost(ctx context.Context, in PostInput) (route.Response, error) {
	loc := locale.Get(ctx)
	if in.Locale != "" && !in.Locale.Valid() {
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown locale"))
		restErr.FieldError("locale", loc.Get("unknown locale"))
		return route.Response{}, restErr
	}
	joined, err := r.joinedWorkspaces(ctx, loc, in.Workspaces)
	if err != nil {
		return route.Response{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	usr, err := r.createUser(ctx, in, joined[0].ID(), tx[0])
	if errors.Is(err, usersPkg.ErrEmailAlreadyExists) {
		return route.Response{}, resterrors.NewConflict(loc.Get("another user by this email already exists"))
	}
	if err != nil {
		return route.Response{}, err
	}

	mailing := r.mailing.Enabled(ctx)
	for n, ws := range joined {
		if err = r.workspaces.AddMember(ctx, wsPkg.AddMemberParams{
			Workspace: ws.ID(),
			User:      usr.ID(),
			Names: wsPkg.MemberNames{
				Title:      in.Title,
				FirstName:  &in.FirstName,
				MiddleName: in.MiddleName,
				LastName:   &in.LastName,
				NickName:   in.NickName,
			},
			Invited: mailing && n == 0,
			Actor:   &in.Session.User,
		}, tx...); err != nil {
			return route.Response{}, joinError(loc, ws, err)
		}
	}
	link, err := r.invitations.Invite(ctx, invitations.Params{
		Workspace: joined[0],
		User:      usr,
		Inviter:   in.Session.User,
		Mail:      mailing,
	}, tx[0])
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to invite the user: %w", err)
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	usr.ForgetCache(ctx)

	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   PostOutput{UserOutput: getUserOutput(usr), ActivationLink: link},
	}, nil
}

// RegisterPostRoute registers the POST route for creating a user.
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
			&PostOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Created user information"),
		),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A user with this email already exists"),
		),
		route.WithResponse(
			http.StatusForbidden,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace user quota reached"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Invalid names, email address or locale, an unknown workspace, or an email address outside the allowed email domains of a workspace",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Creates a user")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Instance admin: create a user, add them to one or more workspaces with the given names, and invite them to the first one, all or nothing. The invitation to choose a password is mailed; when the instance has mailing disabled, the response carries the link to give them instead. The errors about a workspace name it in their details.",
			),
		),
	)
}

// joinedWorkspaces are the workspaces a new user joins, each once, in the
// order given. An unknown or deleted one is a 422 naming the field.
func (r *Resources) joinedWorkspaces(
	ctx context.Context,
	loc i18n.Locale,
	ids []types.IDV7,
) ([]wsPkg.Workspace, error) {
	joined := make([]wsPkg.Workspace, 0, len(ids))
	for n, id := range ids {
		if slices.Contains(ids[:n], id) {
			continue
		}
		ws, err := r.workspaces.Get(ctx, id)
		if errors.Is(err, wsPkg.ErrNoSuchWorkspace) {
			return nil, unknownWorkspaceError(loc)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get workspace: %w", err)
		}
		joined = append(joined, ws)
	}
	if len(joined) == 0 {
		restErr := resterrors.NewInvalidRequest(loc.Get("choose at least one workspace"))
		restErr.FieldError("workspaces", loc.Get("required"))
		return nil, restErr
	}
	return joined, nil
}

// createUser creates the account, with its instance names and, if asked,
// its instance admin rights. Its language is the one asked, else the
// default one of `workspace`.
func (r *Resources) createUser(
	ctx context.Context,
	in PostInput,
	workspace types.IDV7,
	tx pgx.Tx,
) (usersPkg.User, error) {
	userLocale := in.Locale
	if userLocale == "" {
		v, err := r.wsSettings.String(ctx, workspace, workspacesettings.DefaultLocale)
		if err != nil {
			return nil, fmt.Errorf("failed to read the workspace default locale: %w", err)
		}
		userLocale = repository.Locale(v)
	}
	usr, err := r.users.Create(ctx, usersPkg.CreateParams{
		Email:  in.Email,
		Locale: userLocale,
		Admin:  &in.Session.User,
	}, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}
	if _, err = usr.SetNames(ctx, types.NullIDV7{}, usersPkg.Names{
		Title:      in.Title,
		FirstName:  &in.FirstName,
		MiddleName: in.MiddleName,
		LastName:   &in.LastName,
		NickName:   in.NickName,
	}, tx); err != nil {
		return nil, fmt.Errorf("failed to set user names: %w", err)
	}
	if !in.InstanceAdmin {
		return usr, nil
	}
	// Granted by an update rather than at the creation: it is what logs
	// and publishes the new instance admin.
	if usr, err = r.users.Update(ctx, r.auth, usr.ID(), usersPkg.UpdateParams{
		InstanceAdmin: new(true),
		Admin:         &in.Session.User,
	}, tx); err != nil {
		return nil, fmt.Errorf("failed to make the user an instance admin: %w", err)
	}
	return usr, nil
}

// joinError is the REST error of adding a new user to ws, which its
// details name: the user may join several.
func joinError(loc i18n.Locale, ws wsPkg.Workspace, err error) error {
	if errors.Is(err, wsPkg.ErrNoSuchWorkspace) {
		return unknownWorkspaceError(loc)
	}
	err = workspacesResource.AddMemberError(loc, err)
	if restErr, ok := errors.AsType[*resterrors.Error](err); ok {
		// @gettext:%s is the workspace name
		restErr.Details = append(restErr.Details, loc.Get("workspace: %s", ws.Name()))
	}
	return err
}

// unknownWorkspaceError is the REST error of a workspace to join that does
// not exist, or was deleted.
func unknownWorkspaceError(loc i18n.Locale) error {
	restErr := resterrors.NewInvalidRequest(loc.Get("unknown workspace"))
	restErr.FieldError("workspaces", loc.Get("unknown workspace"))
	return restErr
}
