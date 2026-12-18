package saas

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// OwnerSpec is the owner the SaaS names for a managed workspace, the
// buyer. Their account is found by email, or created without a password,
// with these names and locale; they become an admin of the workspace.
type OwnerSpec struct {
	Email     string
	FirstName string
	LastName  string
	// Locale is the language of an account created for them; nil, the
	// instance's default.
	Locale *repository.Locale
}

// Owner is the owner of a managed workspace.
type Owner struct {
	User  types.IDV7
	Email string
	// Accepted tells whether they chose a password: until then,
	// InvitationLink lets them choose it, until InvitationExpiresAt.
	Accepted            bool
	InvitationLink      string
	InvitationExpiresAt *time.Time
}

// ensureOwner makes the owner of `spec` an admin of the workspace, and
// its owner. An earlier owner who never chose a password is removed from
// the workspace, so their invitation leads nowhere; one who did stays.
func (i *Instance) ensureOwner(
	ctx context.Context,
	w workspaces.Workspace,
	spec OwnerSpec,
	tx pgx.Tx,
) (*Owner, error) {
	usr, err := i.ownerAccount(ctx, spec, tx)
	if err != nil {
		return nil, err
	}
	previous := w.Owner()
	same := previous.Valid && previous.IDV7 == usr.ID()
	if previous.Valid && !same {
		if err = i.revokeOwner(ctx, w, previous.IDV7, tx); err != nil {
			return nil, err
		}
	}

	infos, err := w.GetMemberInfos(ctx, usr.ID(), tx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the owner's membership: %w", err)
	}
	switch {
	case infos == nil || !infos.Active:
		if err = i.workspaces.AddMember(ctx, workspaces.AddMemberParams{
			Workspace: w.ID(),
			User:      usr.ID(),
			Names:     workspaces.MemberNames{FirstName: &spec.FirstName, LastName: &spec.LastName},
			Admin:     true,
		}, tx); err != nil {
			return nil, fmt.Errorf("failed to add the owner: %w", err)
		}
	case !infos.Admin:
		if err = i.workspaces.SetAdmin(ctx, w.NullID(), usr.ID(), nil, tx); err != nil {
			return nil, fmt.Errorf("failed to make the owner an admin: %w", err)
		}
	}
	if !same {
		if err = i.workspaces.SetOwner(ctx, w, types.NewNullIDV7FromIDV7(new(usr.ID())), tx); err != nil {
			return nil, fmt.Errorf("failed to set the owner: %w", err)
		}
	}
	return i.ownerStatus(ctx, w, usr, tx)
}

// ownerAccount finds the account of the owner's email, or creates it
// without a password, with their names.
func (i *Instance) ownerAccount(ctx context.Context, spec OwnerSpec, tx pgx.Tx) (users.User, error) {
	email := strings.ToLower(strings.TrimSpace(spec.Email))
	usr, err := i.users.GetByEmail(ctx, email, tx)
	if err == nil {
		return usr, nil
	}
	if !errors.Is(err, users.ErrNoSuchUser) {
		return nil, fmt.Errorf("failed to find the owner: %w", err)
	}
	params := users.CreateParams{Email: email}
	if spec.Locale != nil {
		params.Locale = *spec.Locale
	}
	if usr, err = i.users.Create(ctx, params, tx); err != nil {
		return nil, fmt.Errorf("failed to create the owner: %w", err)
	}
	if _, err = usr.SetNames(ctx, types.NullIDV7{}, users.Names{
		FirstName: &spec.FirstName,
		LastName:  &spec.LastName,
	}, tx); err != nil {
		return nil, fmt.Errorf("failed to set the owner's names: %w", err)
	}
	return usr, nil
}

// revokeOwner removes from the workspace an earlier owner who never chose
// a password.
func (i *Instance) revokeOwner(ctx context.Context, w workspaces.Workspace, previous types.IDV7, tx pgx.Tx) error {
	usr, err := i.users.Get(ctx, previous, tx)
	if errors.Is(err, users.ErrNoSuchUser) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to get the previous owner: %w", err)
	}
	if usr.HasPassword() {
		return nil
	}
	if err = i.workspaces.RemoveMember(ctx, w.ID(), previous, nil, tx); err != nil {
		return fmt.Errorf("failed to remove the previous owner: %w", err)
	}
	return nil
}

// currentOwner is the owner of a workspace, nil without one.
func (i *Instance) currentOwner(ctx context.Context, w workspaces.Workspace) (*Owner, error) {
	owner := w.Owner()
	if !owner.Valid {
		return nil, nil
	}
	usr, err := i.users.Get(ctx, owner.IDV7)
	if errors.Is(err, users.ErrNoSuchUser) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get the owner: %w", err)
	}
	return i.ownerStatus(ctx, w, usr)
}

// ownerStatus tells whether the owner chose a password, and else gives
// their activation link, the one of the members invited to the workspace.
func (i *Instance) ownerStatus(
	ctx context.Context,
	w workspaces.Workspace,
	usr users.User,
	tx ...pgx.Tx,
) (*Owner, error) {
	owner := &Owner{User: usr.ID(), Email: usr.Email(), Accepted: usr.HasPassword()}
	if owner.Accepted || w.DeletedAt() != nil {
		return owner, nil
	}
	token, expires, err := i.auth.GetValidOneTimeToken(ctx, usr.ID(), mails.ActivateOTTUsage, tx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get the owner's activation token: %w", err)
	}
	base, err := w.URL(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get the workspace URL: %w", err)
	}
	owner.InvitationLink = base + mails.ActivationPath(token, usr.Locale())
	owner.InvitationExpiresAt = &expires
	return owner, nil
}
