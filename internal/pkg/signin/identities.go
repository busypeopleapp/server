package signin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// LinkedIdentity is an identity linked to an account.
type LinkedIdentity struct {
	ID       types.IDV7
	Provider string
	// Email is the one the provider gave at the last sign-in.
	Email    string
	Created  time.Time
	LastUsed *time.Time
	// Removable tells that the account keeps another way to sign in
	// without it.
	Removable bool
	// Connection is the workspace's identity provider of the identity,
	// nil for a social provider. Provider is then its kind.
	Connection *ConnectionRef
}

// ConnectionRef names a workspace's identity provider.
type ConnectionRef struct {
	ID        types.IDV7
	Workspace types.IDV7
	Name      string
}

// Identities lists the identities linked to a user's account, oldest
// first.
func (i *Instance) Identities(ctx context.Context, user users.User) ([]LinkedIdentity, error) {
	rows, err := i.db.Read().GetRepository().SelectAuthIdentitiesByUser(ctx, user.ID())
	if err != nil {
		return nil, db.Error(err)
	}
	removable := user.HasPassword() || len(rows) > 1
	out := make([]LinkedIdentity, 0, len(rows))
	for _, row := range rows {
		id := LinkedIdentity{
			ID:        row.ID,
			Provider:  row.Provider,
			Email:     row.Email,
			Created:   row.Created,
			LastUsed:  db.ToTimePTR(row.LastUsed),
			Removable: removable,
		}
		if kind, connID, ok := connections.ParseMethod(row.Provider); ok {
			id.Provider = kind
			c, errGet := i.connections.GetByID(ctx, connID)
			if errGet != nil && !errors.Is(errGet, connections.ErrNoSuchConnection) {
				return nil, errGet
			}
			id.Connection = &ConnectionRef{ID: connID, Workspace: c.Workspace, Name: c.Name}
		}
		out = append(out, id)
	}
	return out, nil
}

// Unlink removes an identity of a user, never their last way to sign in
// ([ErrLastMethod]): they keep a password or another identity.
func (i *Instance) Unlink(ctx context.Context, user users.User, id types.IDV7) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	count, err := q.CountAuthIdentitiesByUser(ctx, user.ID())
	if err != nil {
		return db.Error(err)
	}
	if !user.HasPassword() && count <= 1 {
		return ErrLastMethod
	}
	providers, err := q.DeleteAuthIdentity(ctx, &repository.DeleteAuthIdentityParams{ID: id, User: user.ID()})
	if err != nil {
		return db.Error(err)
	}
	if len(providers) == 0 {
		return ErrNoSuchIdentity
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	i.notify(ctx, "unlinked", func() (*mailing.Message, error) {
		return mails.SignInMethodUnlinked(ctx, user, types.NullIDV7{}, i.methodLabel(ctx, providers[0]))
	})
	return nil
}

// link links an identity to a signed-in user, from their profile, and
// tells them by mail: the provider's email does not matter there, but a
// connection links only the accounts whose email is on a domain its
// workspace verified. An identity already linked to another account is
// refused.
func (i *Instance) link(ctx context.Context, workspace, user types.IDV7, id Identity) error {
	usr, err := i.users.Get(ctx, user)
	if err != nil {
		return fmt.Errorf("failed to read the account: %w", err)
	}
	if err = i.checkCovered(ctx, workspace, id.Provider, usr.Email()); err != nil {
		return err
	}
	owner, found, err := i.findIdentity(ctx, id)
	if err != nil {
		return err
	}
	if found && owner != user {
		return &FlowError{Code: ErrorIdentityTaken}
	}
	q := i.db.Write().GetRepository()
	if found {
		return i.useIdentity(ctx, q, grant{User: user, Provider: id.Provider, Subject: id.Subject, Email: id.Email,
			RefreshToken: id.RefreshToken})
	}
	if _, err = q.InsertAuthIdentity(ctx, &repository.InsertAuthIdentityParams{
		UserID: user, Provider: id.Provider, Subject: id.Subject, Email: id.Email,
		Connection: connectionID(id.Provider), RefreshToken: db.NullString(id.RefreshToken),
	}); err != nil {
		if db.IsUniqueViolation(err) {
			return &FlowError{Code: ErrorIdentityTaken}
		}
		return fmt.Errorf("failed to link the identity: %w", db.Error(err))
	}
	i.notifyLinked(ctx, usr, types.NewNullIDV7FromIDV7(&workspace), id.Provider)
	return nil
}
