package calendars

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Limits of app passwords.
const (
	// MaxAppPasswords is the most app passwords of a member in a
	// workspace.
	MaxAppPasswords = 20
	// MaxAppPasswordNameLength bounds the name of an app password, in
	// characters.
	MaxAppPasswordNameLength = 100
)

var (
	// ErrNoSuchAppPassword is returned for an app password the actor does
	// not have.
	ErrNoSuchAppPassword = errors.New("no such app password")
	// ErrTooManyAppPasswords is returned past [MaxAppPasswords].
	ErrTooManyAppPasswords = errors.New("too many app passwords")
	// ErrInvalidAppPassword is returned for a missing or too long name.
	ErrInvalidAppPassword = errors.New("invalid app password")
)

// AppPassword is a password a member gives a calendar app to read their
// calendars of a workspace over CalDAV, read-only. The password itself is
// shown only when it is made.
type AppPassword struct {
	Workspace  types.IDV7
	ID         types.IDV7
	User       types.IDV7
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// CreateAppPassword makes an app password of the actor, named after the
// app or device it is for; it returns it with the password. [ErrNotInPlan]
// or [ErrSyncDisabled] without calendar sync ([WorkspaceSync]).
func (i *Instance) CreateAppPassword(
	ctx context.Context,
	workspace types.IDV7,
	name string,
	actor Actor,
) (AppPassword, string, error) {
	if err := i.requireSync(ctx, workspace); err != nil {
		return AppPassword{}, "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxAppPasswordNameLength {
		return AppPassword{}, "", ErrInvalidAppPassword
	}
	q := i.db.Write().GetRepository()
	n, err := q.CountAppPasswords(ctx, &repository.CountAppPasswordsParams{Workspace: workspace, UserID: actor.User})
	if err != nil {
		return AppPassword{}, "", i.dbErr("count app passwords", err)
	}
	if n >= MaxAppPasswords {
		return AppPassword{}, "", ErrTooManyAppPasswords
	}
	password, hash, err := newFeedToken()
	if err != nil {
		return AppPassword{}, "", err
	}
	row, err := q.InsertAppPassword(ctx, &repository.InsertAppPasswordParams{
		Workspace: workspace, UserID: actor.User, Name: name, TokenHash: hash,
	})
	if err != nil {
		return AppPassword{}, "", i.dbErr("save an app password", err)
	}
	return appPasswordFromDB(row), password, nil
}

// AppPasswords lists the actor's app passwords, oldest first.
func (i *Instance) AppPasswords(ctx context.Context, workspace types.IDV7, actor Actor) ([]AppPassword, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectAppPasswords(ctx, &repository.SelectAppPasswordsParams{
		Workspace: workspace, UserID: actor.User,
	})
	if err != nil {
		return nil, i.dbErr("list app passwords", err)
	}
	out := make([]AppPassword, 0, len(rows))
	for _, r := range rows {
		out = append(out, appPasswordFromDB(r))
	}
	return out, nil
}

// DeleteAppPassword revokes an app password of the actor: apps using it
// can no longer sign in.
func (i *Instance) DeleteAppPassword(ctx context.Context, workspace, id types.IDV7, actor Actor) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	n, err := i.db.Write().GetRepository().DeleteAppPassword(ctx, &repository.DeleteAppPasswordParams{
		Workspace: workspace, UserID: actor.User, ID: id,
	})
	if err != nil {
		return i.dbErr("delete an app password", err)
	}
	if n == 0 {
		return ErrNoSuchAppPassword
	}
	return nil
}

func appPasswordFromDB(r *repository.CalendarsAppPassword) AppPassword {
	return AppPassword{
		Workspace: r.Workspace, ID: r.ID, User: r.User, Name: r.Name, CreatedAt: r.CreatedAt,
		LastUsedAt: db.ToTimePTR(r.LastUsedAt),
	}
}
