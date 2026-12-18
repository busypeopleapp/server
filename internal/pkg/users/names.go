package users

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Names holds the names of a user for a workspace.
type Names struct {
	Title      *string `validate:"omitempty,max=8"`
	FirstName  *string `validate:"omitempty,max=128"`
	MiddleName *string `validate:"omitempty,max=128"`
	LastName   *string `validate:"omitempty,max=128"`
	NickName   *string `validate:"omitempty,max=64"`
}

const namesCacheTTL = 10 * time.Minute

var namesValidator = validator.New()

// DisplayName is how the server names a member in what it writes (mails,
// digests): their nickname when the workspace uses nicknames, else their
// first and last names, else `fallback` (their email).
func (n Names) DisplayName(fallback string, nicknames bool) string {
	if nicknames && n.NickName != nil && strings.TrimSpace(*n.NickName) != "" {
		return *n.NickName
	}
	parts := make([]string, 0, 2)
	for _, p := range []*string{n.FirstName, n.LastName} {
		if p != nil && strings.TrimSpace(*p) != "" {
			parts = append(parts, *p)
		}
	}
	if len(parts) == 0 {
		return fallback
	}
	return strings.Join(parts, " ")
}

// GetAllNames gets all names of user (instance and all workspaces).
func (u *UserInstance) GetAllNames(ctx context.Context, tx ...pgx.Tx) (map[types.NullIDV7]Names, error) {
	rows, err := repository.QWithOptionalTX(u.db.Read().GetRepository(), tx...).
		SelectAllUsersNames(ctx, u.ID())
	if err != nil {
		return nil, fmt.Errorf("failed to select all user names: %w", err)
	}

	result := make(map[types.NullIDV7]Names, len(rows))
	for _, row := range rows {
		result[row.Workspace] = namesFromDB(row)
	}

	return result, nil
}

// GetNames gets names of user for workspace. When no row exists for the
// requested workspace, falls back to the instance-level names
// (workspace = NULL). Calling with a NULL workspace returns the
// instance-level names directly without fallback.
//
// The result is cached under the requested workspace key (instance-level
// names cached for a workspace lookup live under that workspace's key, not
// the NULL key), so updates made via SetNames only invalidate the cache
// entry for the workspace they target.
func (u *UserInstance) GetNames(ctx context.Context, workspace types.NullIDV7, tx ...pgx.Tx) (Names, error) {
	names := Names{}
	if err := u.cache.Once(
		ctx,
		getUserNamesCacheKey(u.ID(), workspace),
		&names,
		namesCacheTTL,
		func(ctx context.Context) (any, error) {
			v, err := repository.QWithOptionalTX(u.db.Read().GetRepository(), tx...).
				SelectUsersNames(ctx, &repository.SelectUsersNamesParams{
					User:      u.ID(),
					Workspace: workspace,
				})
			if err != nil {
				return Names{}, fmt.Errorf("failed to select user names: %w", err)
			}
			return namesFromDB(v), nil
		},
	); err != nil {
		return names, err
	}
	return names, nil
}

// SetNames sets names of user for workspace and return them updated.
// An empty value ("") means REMOVE, nil means do not change.
func (u *UserInstance) SetNames(
	ctx context.Context,
	workspace types.NullIDV7,
	names Names,
	tx ...pgx.Tx,
) (Names, error) {
	if err := namesValidator.Struct(names); err != nil {
		return Names{}, fmt.Errorf("invalid names: %w", err)
	}

	q := repository.QWithOptionalTX(u.db.Write().GetRepository(), tx...)
	dbParams := &repository.UpsertUserNamesParams{
		User:      u.ID(),
		Workspace: workspace,
	}

	changed := applyNameField(names.Title, &dbParams.Title, &dbParams.RemoveTitle)
	changed = applyNameField(names.FirstName, &dbParams.FirstName, &dbParams.RemoveFirstName) || changed
	changed = applyNameField(names.MiddleName, &dbParams.MiddleName, &dbParams.RemoveMiddleName) || changed
	changed = applyNameField(names.LastName, &dbParams.LastName, &dbParams.RemoveLastName) || changed
	changed = applyNameField(names.NickName, &dbParams.Nickname, &dbParams.RemoveNickname) || changed

	if !changed {
		return u.GetNames(ctx, workspace)
	}

	row, err := q.UpsertUserNames(ctx, dbParams)
	if err != nil {
		return Names{}, fmt.Errorf("failed to upsert user names: %w", err)
	}

	u.cache.Delete(ctx, getUserNamesCacheKey(u.ID(), workspace))

	return namesFromDB(row), nil
}

func namesFromDB(row *repository.UsersName) Names {
	return Names{
		Title:      db.ToStringPTR(row.Title),
		FirstName:  db.ToStringPTR(row.FirstName),
		MiddleName: db.ToStringPTR(row.MiddleName),
		LastName:   db.ToStringPTR(row.LastName),
		NickName:   db.ToStringPTR(row.Nickname),
	}
}

func applyNameField(ptr *string, value *pgtype.Text, remove *pgtype.Bool) bool {
	if ptr == nil {
		return false
	}
	if *ptr == "" {
		*remove = db.FromBool(true)
	} else {
		*value = db.FromStringPTR(ptr)
	}
	return true
}

func getUserNamesCacheKey(user types.IDV7, workspace types.NullIDV7) string {
	if workspace.Valid {
		return fmt.Sprintf("user:user_names:%s:%s", user.String(), workspace.String())
	}
	return fmt.Sprintf("user:user_names:%s:instance", user.String())
}
