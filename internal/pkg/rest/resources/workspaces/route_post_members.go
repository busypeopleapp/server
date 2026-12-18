package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostMember adds a member to the session workspace by email
// address, in one transaction, with the projects and groups given.
//
// An existing account is added with the given workspace names; it gets the
// "added to workspace" mail. For an unknown address, an account is
// created, without a password, with the names as its instance names too
// and the given locale (else the workspace's default language). Whoever
// has no password yet gets an invitation to choose one instead, or, when
// the instance has mailing disabled, the response carries the link to
// give them.
func (r *Resources) HandlePostMember(ctx context.Context, in PostMemberInput) (route.Response, error) {
	loc := locale.Get(ctx)
	if in.Locale != nil && !in.Locale.Valid() {
		restErr := resterrors.NewInvalidRequest(loc.Get("unknown locale"))
		restErr.FieldError("locale", loc.Get("unknown locale"))
		return route.Response{}, restErr
	}
	joined, err := r.preassigned(ctx, loc, in)
	if err != nil {
		return route.Response{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	usr, err := r.findOrCreateUser(ctx, in, tx[0])
	if err != nil {
		return route.Response{}, err
	}

	invite := !usr.HasPassword()
	mailing := r.mailing.Enabled(ctx)
	err = r.ws.AddMember(ctx, module.AddMemberParams{
		Workspace: in.WorkspaceID,
		User:      usr.ID(),
		Names: module.MemberNames{
			Title:      in.Title,
			FirstName:  &in.FirstName,
			MiddleName: in.MiddleName,
			LastName:   &in.LastName,
			NickName:   in.NickName,
		},
		Position: in.Position,
		Admin:    in.Admin,
		Invited:  invite && mailing,
		Actor:    &in.Session.User,
	}, tx...)
	if err != nil {
		return route.Response{}, addMemberError(loc, err)
	}
	if err = r.join(ctx, in, usr.ID(), joined, tx[0]); err != nil {
		return route.Response{}, err
	}

	var link string
	if invite {
		if link, err = r.invite(
			ctx,
			in.Workspace,
			usr,
			in.Session.User,
			joined.projectNames(),
			mailing,
			tx[0],
		); err != nil {
			return route.Response{}, err
		}
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}

	m, err := r.ws.GetMember(ctx, in.WorkspaceID, usr.ID())
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to read the added member: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response: PostMemberOutput{
			WorkspaceMemberOutput: NewWorkspaceMemberOutput(m),
			ActivationLink:        link,
			Projects:              joined.projects,
			Groups:                joined.groups,
		},
	}, nil
}

// RegisterPostMemberRoute registers POST /members.
func (r *Resources) RegisterPostMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPost, "/members",
		r.HandlePostMember,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &PostMemberOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member added")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Already a member of the workspace")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Workspace user quota reached")),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Invalid names, email address, locale, projects or groups, or an email address outside the workspace's allowed email domains",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add workspace member")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Add a person to the workspace by email address, with their workspace names. An existing account gets a mail telling it was added. For an unknown address, an account is created with these names and the given language (else the workspace's default one), and is invited by mail to choose its password; when the instance has mailing disabled, the response carries the link to give them instead. Adding back a removed member restores their access. The member is also added to the projects (as a member) and groups given, all or nothing: an unknown, archived or other workspace's one is a 422 naming the field.",
		)),
	)
}

// findOrCreateUser returns the account of the email address, creating it
// (without a password, with the names as instance names) when there is
// none.
func (r *Resources) findOrCreateUser(ctx context.Context, in PostMemberInput, tx pgx.Tx) (usersPkg.User, error) {
	usr, err := r.users.GetByEmail(ctx, in.Email, tx)
	if err == nil {
		return usr, nil
	}
	if !errors.Is(err, usersPkg.ErrNoSuchUser) {
		return nil, fmt.Errorf("failed to find user: %w", err)
	}

	userLocale, err := r.newUserLocale(ctx, in)
	if err != nil {
		return nil, err
	}
	if usr, err = r.users.Create(ctx, usersPkg.CreateParams{
		Email:  in.Email,
		Locale: userLocale,
		Admin:  &in.Session.User,
	}, tx); err != nil {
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
	return usr, nil
}

// newUserLocale is the locale of an account created by adding a member:
// the one asked, else the workspace's default language.
func (r *Resources) newUserLocale(ctx context.Context, in PostMemberInput) (repository.Locale, error) {
	if in.Locale != nil {
		return *in.Locale, nil
	}
	v, err := r.wsSettings.String(ctx, in.WorkspaceID, workspacesettings.DefaultLocale)
	if err != nil {
		return "", fmt.Errorf("failed to read the workspace default locale: %w", err)
	}
	return repository.Locale(v), nil
}

// invite mails an invitation to choose a password to a member without
// one, from `inviter`, listing the projects they joined, or, when
// mailing is disabled, returns the link to give them.
func (r *Resources) invite(
	ctx context.Context,
	ws module.Workspace,
	usr usersPkg.User,
	inviter types.IDV7,
	projects []string,
	mailing bool,
	tx pgx.Tx,
) (string, error) {
	if mailing {
		msg, err := mails.WorkspaceInvitation(ctx, r.auth, usr, ws, mails.Invitation{
			Inviter: r.inviterName(ctx, ws, inviter, tx), Projects: projects,
		}, tx)
		if err != nil {
			return "", fmt.Errorf("failed to build invitation mail: %w", err)
		}
		if _, err = r.mailing.NewMail(ctx, msg, tx); err != nil {
			return "", fmt.Errorf("failed to send invitation mail: %w", err)
		}
		return "", nil
	}

	tok, _, err := r.auth.GetValidOneTimeToken(ctx, usr.ID(), mails.ActivateOTTUsage, tx)
	if err != nil {
		return "", fmt.Errorf("failed to get activation token: %w", err)
	}
	base, err := ws.URL(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get workspace URL: %w", err)
	}
	return base + mails.ActivationPath(tok, usr.Locale()), nil
}

// inviterName is how an invitation names who sent it: their name in the
// workspace (their nickname only when the workspace uses them), else
// their email; empty when they cannot be read.
func (r *Resources) inviterName(ctx context.Context, ws module.Workspace, inviter types.IDV7, tx pgx.Tx) string {
	u, err := r.users.Get(ctx, inviter, tx)
	if err != nil {
		return ""
	}
	names, err := u.GetNames(ctx, ws.NullID(), tx)
	if err != nil {
		return u.Email()
	}
	nicknames, err := r.wsSettings.Bool(ctx, ws.ID(), workspacesettings.UseNicknames)
	if err != nil {
		nicknames = true
	}
	return names.DisplayName(u.Email(), nicknames)
}

// addMemberError maps the errors of adding a member to REST errors.
func addMemberError(loc i18n.Locale, err error) error {
	var nameErr *module.MemberNameError
	switch {
	case errors.As(err, &nameErr):
		return memberNameError(loc, nameErr)
	case errors.Is(err, module.ErrAlreadyMember):
		return resterrors.NewConflict(loc.Get("this person already is a member of the workspace"))
	case errors.Is(err, module.ErrQuota):
		return resterrors.NewPlanQuota()
	case errors.Is(err, module.ErrEmailDomainNotAllowed):
		return emailDomainError(loc)
	default:
		return fmt.Errorf("failed to add member: %w", err)
	}
}

// emailDomainError is the REST error of adding a person whose email is
// outside the workspace's allowed email domains.
func emailDomainError(loc i18n.Locale) error {
	restErr := resterrors.NewInvalidRequest(loc.Get("this email address is not in a domain the workspace allows"))
	restErr.FieldError("email", loc.Get("not in a domain the workspace allows"))
	return restErr
}

// memberNameError is the REST error of invalid member names.
func memberNameError(loc i18n.Locale, err *module.MemberNameError) error {
	restErr := resterrors.NewInvalidRequest(loc.Get("invalid member names"))
	if err.Disabled {
		restErr.FieldError(err.Field, loc.Get("not used in this workspace"))
		return restErr
	}
	if err.Max > 0 {
		// @gettext:%d is a number of characters
		restErr.FieldError(err.Field, loc.Get("at most %d characters", err.Max))
	} else {
		restErr.FieldError(err.Field, loc.Get("required"))
	}
	return restErr
}

// joinedTeams are the projects and groups a new member joins.
type joinedTeams struct {
	projects []JoinedProjectOutput
	groups   []JoinedGroupOutput
}

// preassigned checks the projects and groups to add a member to: each must
// be the workspace's, a project not archived. A wrong one is a 422 naming
// the field.
func (r *Resources) preassigned(ctx context.Context, loc i18n.Locale, in PostMemberInput) (joinedTeams, error) {
	joined := joinedTeams{
		projects: make([]JoinedProjectOutput, 0, len(in.Projects)),
		groups:   make([]JoinedGroupOutput, 0, len(in.Groups)),
	}
	for _, id := range distinct(in.Projects) {
		p, err := r.projects.Get(ctx, id)
		switch {
		case errors.Is(err, projects.ErrNoSuchProject) || (err == nil && (p.Workspace() != in.WorkspaceID || p.ArchivedAt() != nil)):
			restErr := resterrors.NewInvalidRequest(loc.Get("unknown or archived project"))
			restErr.FieldError("projects", loc.Get("unknown or archived project"))
			return joinedTeams{}, restErr
		case err != nil:
			return joinedTeams{}, fmt.Errorf("failed to get project: %w", err)
		}
		joined.projects = append(joined.projects, JoinedProjectOutput{ID: p.ID(), Slug: p.Slug(), Name: p.Name()})
	}
	for _, id := range distinct(in.Groups) {
		g, err := r.groups.Get(ctx, in.WorkspaceID, id)
		switch {
		case errors.Is(err, groups.ErrNoSuchGroup):
			restErr := resterrors.NewInvalidRequest(loc.Get("unknown group"))
			restErr.FieldError("groups", loc.Get("unknown group"))
			return joinedTeams{}, restErr
		case err != nil:
			return joinedTeams{}, fmt.Errorf("failed to get group: %w", err)
		}
		joined.groups = append(joined.groups, JoinedGroupOutput{ID: g.ID, Name: g.Name})
	}
	return joined, nil
}

// projectNames are the names of the projects joined.
func (j joinedTeams) projectNames() []string {
	names := make([]string, 0, len(j.projects))
	for _, p := range j.projects {
		names = append(names, p.Name)
	}
	return names
}

// join adds a new member to the projects and groups checked by
// [Resources.preassigned].
func (r *Resources) join(
	ctx context.Context,
	in PostMemberInput,
	user types.IDV7,
	joined joinedTeams,
	tx pgx.Tx,
) error {
	actor := &in.Session.User
	for _, p := range joined.projects {
		if err := r.projects.AddMemberWithWorkspace(ctx, p.ID, user, actor, tx); err != nil {
			return fmt.Errorf("failed to add the member to a project: %w", err)
		}
	}
	for _, g := range joined.groups {
		if err := r.groups.AddMembers(ctx, in.WorkspaceID, g.ID, []types.IDV7{user}, actor, tx); err != nil {
			return fmt.Errorf("failed to add the member to a group: %w", err)
		}
	}
	return nil
}

// distinct is the ids, each once, in their first order.
func distinct(ids []types.IDV7) []types.IDV7 {
	seen := make(map[types.IDV7]struct{}, len(ids))
	out := make([]types.IDV7, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}
