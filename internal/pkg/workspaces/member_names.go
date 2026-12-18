package workspaces

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxMemberNameLength is the most characters of a member's first,
	// middle or last name, as the `users_names` columns hold.
	MaxMemberNameLength = 128
	// MaxMemberTitleLength is the most characters of a member's title
	// (civility).
	MaxMemberTitleLength = 8
	// MaxMemberNicknameLength is the most characters of a member's
	// nickname.
	MaxMemberNicknameLength = 64
	// MaxMemberPositionLength is the most characters of a member's
	// position.
	MaxMemberPositionLength = 100
)

var (
	// ErrInvalidMemberName is returned when a member's names are invalid:
	// a first or last name missing or blank, or a name too long. The
	// error says which field.
	ErrInvalidMemberName = errors.New("invalid workspace member name")
	// ErrAlreadyMember is returned by [Instance.AddMember] when the user
	// already is an active member of the workspace.
	ErrAlreadyMember = errors.New("user already is a member of this workspace")
)

// MemberNames are the workspace names of a member. A nil field is left
// unchanged; an empty one is cleared. First and last names cannot be
// cleared: every member has them in the workspace.
type MemberNames struct {
	Title      *string
	FirstName  *string
	MiddleName *string
	LastName   *string
	NickName   *string
}

// MemberNameError tells which name of a member is invalid. It wraps
// [ErrInvalidMemberName].
type MemberNameError struct {
	Field string // Field is the JSON name of the field: first_name, title...
	// Max is the most characters of the field when it is too long; 0
	// when it is missing or blank.
	Max int
	// Disabled tells the workspace does not use this name (its civility
	// or nickname setting is off).
	Disabled bool
}

// Error implements error.
func (e *MemberNameError) Error() string {
	if e.Disabled {
		return fmt.Sprintf("%s: %s: not used in this workspace", ErrInvalidMemberName, e.Field)
	}
	if e.Max > 0 {
		return fmt.Sprintf("%s: %s: at most %d characters", ErrInvalidMemberName, e.Field, e.Max)
	}
	return fmt.Sprintf("%s: %s: required", ErrInvalidMemberName, e.Field)
}

// Unwrap returns [ErrInvalidMemberName].
func (e *MemberNameError) Unwrap() error {
	return ErrInvalidMemberName
}

// MemberUpdate changes a member of a workspace: their workspace names
// (see [MemberNames]) and their position. A nil Position is left
// unchanged; an empty one (once trimmed) clears it.
type MemberUpdate struct {
	Names    MemberNames
	Position *string
}

// UpdateMember changes the workspace names and the position of an active
// member, in one transaction, and tells the workspace's sockets
// (`WorkspaceMemberUpdated`) when something changed. Returns
// [ErrNotMember] when the user is not an active member, and
// [ErrInvalidMemberName] (a [*MemberNameError]) for invalid names or a
// position too long.
func (i *Instance) UpdateMember(
	ctx context.Context,
	workspace types.IDV7,
	user types.IDV7,
	update MemberUpdate,
	tx ...pgx.Tx,
) error {
	if err := update.Names.validate(false); err != nil {
		return err
	}
	position, err := normalizePosition(update.Position)
	if err != nil {
		return err
	}
	if err = i.CheckNamesUsed(ctx, workspace, update.Names); err != nil {
		return err
	}
	member, err := i.IsMember(ctx, workspace, user, tx...)
	if err != nil {
		return err
	}
	if !member {
		return ErrNotMember
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if err = i.upsertMemberNames(ctx, q, workspace, user, update.Names); err != nil {
		return err
	}
	if update.Position != nil {
		if err = i.setMemberPosition(ctx, q, workspace, user, position); err != nil {
			return err
		}
	}
	if update.Position != nil || update.Names != (MemberNames{}) {
		if err = i.publishMemberUpdated(ctx, tx[0], workspace, user); err != nil {
			return err
		}
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// CheckNamesUsed refuses setting a civility or a nickname the workspace
// does not use: a [*MemberNameError] with Disabled. Clearing them is
// allowed.
func (i *Instance) CheckNamesUsed(ctx context.Context, workspace types.IDV7, names MemberNames) error {
	field, err := i.wsSettings.DisabledNameField(ctx, workspace, names.Title, names.NickName)
	if err != nil {
		return fmt.Errorf("failed to read which names the workspace uses: %w", err)
	}
	if field != "" {
		return &MemberNameError{Field: field, Disabled: true}
	}
	return nil
}

// validate checks the names; adding requires the first and last names.
func (n MemberNames) validate(adding bool) error {
	for _, f := range []struct {
		field    string
		value    *string
		required bool
		max      int
	}{
		{"title", n.Title, false, MaxMemberTitleLength},
		{fieldFirstName, n.FirstName, true, MaxMemberNameLength},
		{"middle_name", n.MiddleName, false, MaxMemberNameLength},
		{"last_name", n.LastName, true, MaxMemberNameLength},
		{"nickname", n.NickName, false, MaxMemberNicknameLength},
	} {
		if f.value == nil {
			if adding && f.required {
				return &MemberNameError{Field: f.field}
			}
			continue
		}
		if f.required && strings.TrimSpace(*f.value) == "" {
			return &MemberNameError{Field: f.field}
		}
		if utf8.RuneCountInString(*f.value) > f.max {
			return &MemberNameError{Field: f.field, Max: f.max}
		}
	}
	return nil
}

// upsertMemberNames writes the workspace names of a member in the given
// query handle, and drops their cached names.
func (i *Instance) upsertMemberNames(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, user types.IDV7,
	names MemberNames,
) error {
	params := &repository.UpsertUserNamesParams{
		User:      user,
		Workspace: types.NewNullIDV7FromIDV7(&workspace),
	}
	changed := setMemberName(names.Title, &params.Title, &params.RemoveTitle)
	changed = setMemberName(names.FirstName, &params.FirstName, &params.RemoveFirstName) || changed
	changed = setMemberName(names.MiddleName, &params.MiddleName, &params.RemoveMiddleName) || changed
	changed = setMemberName(names.LastName, &params.LastName, &params.RemoveLastName) || changed
	changed = setMemberName(names.NickName, &params.Nickname, &params.RemoveNickname) || changed
	if !changed {
		return nil
	}
	if _, err := q.UpsertUserNames(ctx, params); err != nil {
		i.logger.Warn(
			"failed to upsert workspace member names",
			zap.String("workspace_id", workspace.String()),
			zap.String("user_id", user.String()),
			zap.Error(err),
		)
		return db.Error(err)
	}
	// The key mirrors `users.getUserNamesCacheKey` for a workspace:
	// importing `users` here would be circular.
	i.cache.Delete(ctx, fmt.Sprintf("user:user_names:%s:%s", user.String(), workspace.String()))
	return nil
}

// setMemberPosition sets the position of an active member; nil clears it.
func (i *Instance) setMemberPosition(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, user types.IDV7,
	position *string,
) error {
	n, err := q.SetUserWorkspacePosition(ctx, &repository.SetUserWorkspacePositionParams{
		Position: db.FromStringPTR(position), UserID: user, Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to set a member's position", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNotMember
	}
	return nil
}

// publishMemberUpdated tells the workspace's sockets a member's names,
// position or picture changed, with them after the change.
func (i *Instance) publishMemberUpdated(ctx context.Context, tx pgx.Tx, workspace, user types.IDV7) error {
	m, err := i.GetMember(ctx, workspace, user, tx)
	if err != nil {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelChat, &messages.WorkspaceMemberUpdated{
		WorkspaceID: workspace, UserID: user, Title: m.Title, FirstName: m.FirstName, MiddleName: m.MiddleName,
		LastName: m.LastName, Nickname: m.Nickname, Position: m.Position, Picture: pictureMessage(m.Picture),
		Bot: m.Bot,
	}, broker.WithTX(tx), broker.WithRoutingKey(workspace.String())); err != nil {
		i.logger.Warn("failed to publish a member update", zap.Error(err))
		return err
	}
	return nil
}

// normalizePosition trims a position and puts its whitespace runs, line
// breaks included, on one space: nil stays nil (unchanged), empty is nil
// (cleared). A [*MemberNameError] when it is too long.
func normalizePosition(position *string) (*string, error) {
	if position == nil {
		return nil, nil
	}
	v := strings.Join(strings.Fields(*position), " ")
	if utf8.RuneCountInString(v) > MaxMemberPositionLength {
		return nil, &MemberNameError{Field: "position", Max: MaxMemberPositionLength}
	}
	if v == "" {
		return nil, nil
	}
	return &v, nil
}

// setMemberName fills an upsert field: nil leaves it, "" clears it.
func setMemberName(value *string, field *pgtype.Text, remove *pgtype.Bool) bool {
	if value == nil {
		return false
	}
	v := strings.TrimSpace(*value)
	if v == "" {
		*remove = db.FromBool(true)
		return true
	}
	*field = db.FromString(v)
	return true
}
