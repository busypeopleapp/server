package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxNameLength is the most characters of a group name.
	MaxNameLength = 128
	// MaxDescriptionLength is the most characters of a group description.
	MaxDescriptionLength = 1024
	// MaxMembersPerCall is the most users added to a group at once.
	MaxMembersPerCall = 500
)

var (
	// ErrNoSuchGroup is returned for a group that is not in the workspace.
	ErrNoSuchGroup = errors.New("no such group")
	// ErrInvalidName is returned for an empty or too long group name, or a
	// too long description.
	ErrInvalidName = errors.New("invalid group name or description")
	// ErrUsedName is returned when another group of the workspace has the
	// name, whatever its case.
	ErrUsedName = errors.New("group name already used")
	// ErrInvalidMembers is returned when some users to add are not active
	// members of the workspace.
	ErrInvalidMembers = errors.New("users are not members of the workspace")
)

// Group is a group of members of a workspace.
type Group struct {
	ID          types.IDV7
	Workspace   types.IDV7
	Name        string
	Description *string
	// MembersCount counts the group's members who are active members of
	// the workspace.
	MembersCount int64
	CreatedBy    types.NullIDV7
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Member is a member of a group.
type Member struct {
	User    types.IDV7
	AddedOn time.Time
}

// CreateParams are the parameters of [Instance.Create].
type CreateParams struct {
	Workspace   types.IDV7
	Name        string
	Description *string
	Members     []types.IDV7 // Members are added with the group, at most MaxMembersPerCall.
	Actor       *types.IDV7
}

// UpdateParams changes a group: a nil field is left, an empty description
// clears it.
type UpdateParams struct {
	Name        *string
	Description *string
	Actor       *types.IDV7
}

// ListParams are the parameters of [Instance.List].
type ListParams struct {
	Workspace types.IDV7
	Text      *string      // Text is a partial, case-insensitive match on the name.
	IDs       []types.IDV7 // IDs restricts the list to these groups.
	Limit     int32
	Offset    int32
}

// Create creates a group, with its first members.
func (i *Instance) Create(ctx context.Context, params CreateParams, tx ...pgx.Tx) (Group, error) {
	name := strings.TrimSpace(params.Name)
	description := trimmedPTR(params.Description)
	if err := validate(&name, description); err != nil {
		return Group{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Group{}, err
	}
	readTx := afterCommit(ownTx, tx)
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	row, err := q.InsertGroup(ctx, &repository.InsertGroupParams{
		Workspace:   params.Workspace,
		Name:        name,
		Description: db.FromStringPTR(description),
		CreatedBy:   types.NewNullIDV7FromIDV7(params.Actor),
	})
	if db.IsUniqueViolation(err) {
		return Group{}, ErrUsedName
	}
	if err != nil {
		i.logger.Warn("failed to create group", zap.Error(err))
		return Group{}, db.Error(err)
	}
	if err = i.addMembers(ctx, q, row.Workspace, row.ID, params.Members, tx...); err != nil {
		return Group{}, err
	}
	if err = i.log(ctx, tx[0], repository.AdminLogActionCreate, row.ID, params.Actor, nil); err != nil {
		return Group{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Group{}, err
	}
	GroupsCreatedTotal.Inc()
	return i.Get(ctx, params.Workspace, row.ID, readTx...)
}

// Get returns a group of a workspace.
func (i *Instance) Get(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (Group, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectGroup(ctx, &repository.SelectGroupParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return Group{}, ErrNoSuchGroup
	}
	if err != nil {
		i.logger.Warn("failed to get group", zap.Error(err))
		return Group{}, db.Error(err)
	}
	return groupFromDB(&row.WorkspacesGroup, row.MembersCount), nil
}

// List returns the groups of a workspace by name, and their total.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]Group, int64, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectGroups(ctx, &repository.SelectGroupsParams{
			Workspace: params.Workspace,
			Limit:     params.Limit,
			Offset:    params.Offset,
			Text:      db.FromStringPTR(params.Text),
			Ids:       params.IDs,
		})
	if err != nil {
		i.logger.Warn("failed to list groups", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectGroupsRow) Group {
		return groupFromDB(&r.WorkspacesGroup, r.MembersCount)
	}), total, nil
}

// Update changes the name or description of a group.
func (i *Instance) Update(
	ctx context.Context,
	workspace, id types.IDV7,
	params UpdateParams,
	tx ...pgx.Tx,
) (Group, error) {
	name := trimmedPTR(params.Name)
	description := trimmedPTR(params.Description)
	if name != nil || description != nil {
		if err := validate(name, description); err != nil {
			return Group{}, err
		}
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Group{}, err
	}
	readTx := afterCommit(ownTx, tx)
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	dbParams := &repository.UpdateGroupParams{ID: id, Workspace: workspace, Name: db.FromStringPTR(name)}
	if description != nil {
		if *description == "" {
			dbParams.ClearDescription = true
		} else {
			dbParams.Description = db.FromString(*description)
		}
	}
	_, err = repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).UpdateGroup(ctx, dbParams)
	switch {
	case db.IsErrNotFound(err):
		return Group{}, ErrNoSuchGroup
	case db.IsUniqueViolation(err):
		return Group{}, ErrUsedName
	case err != nil:
		i.logger.Warn("failed to update group", zap.Error(err))
		return Group{}, db.Error(err)
	}
	if err = i.log(ctx, tx[0], repository.AdminLogActionUpdate, id, params.Actor, nil); err != nil {
		return Group{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Group{}, err
	}
	return i.Get(ctx, workspace, id, readTx...)
}

// Delete deletes a group. What it gave access to is no longer given.
func (i *Instance) Delete(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		DeleteGroup(ctx, &repository.DeleteGroupParams{ID: id, Workspace: workspace})
	if err != nil {
		i.logger.Warn("failed to delete group", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchGroup
	}
	if err = i.log(ctx, tx[0], repository.AdminLogActionDelete, id, actor, nil); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	GroupsDeletedTotal.Inc()
	return nil
}

// AddMembers adds active members of the workspace to a group; those
// already in it are skipped. Returns [ErrInvalidMembers] when some users
// are not active members of the workspace, adding none.
func (i *Instance) AddMembers(
	ctx context.Context,
	workspace, id types.IDV7,
	users []types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	if _, err := i.Get(ctx, workspace, id, tx...); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if err = i.addMembers(ctx, q, workspace, id, users, tx...); err != nil {
		return err
	}
	if err = i.log(ctx, tx[0], repository.AdminLogActionUpdate, id, actor, map[string]string{
		"added": slicesteroid.CSV(users),
	}); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// RemoveMember removes a user from a group. Idempotent.
func (i *Instance) RemoveMember(
	ctx context.Context,
	workspace, id, user types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	if _, err := i.Get(ctx, workspace, id, tx...); err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		DeleteGroupMember(ctx, &repository.DeleteGroupMemberParams{Group: id, User: user})
	if err != nil {
		i.logger.Warn("failed to remove group member", zap.Error(err))
		return db.Error(err)
	}
	if n > 0 {
		if err = i.log(ctx, tx[0], repository.AdminLogActionUpdate, id, actor,
			map[string]string{"removed": user.String()}); err != nil {
			return err
		}
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// Members returns the members of a group who are active members of the
// workspace, oldest first, and their total.
func (i *Instance) Members(
	ctx context.Context,
	workspace, id types.IDV7,
	limit, offset int32,
	tx ...pgx.Tx,
) ([]Member, int64, error) {
	if _, err := i.Get(ctx, workspace, id, tx...); err != nil {
		return nil, 0, err
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectGroupMembers(ctx, &repository.SelectGroupMembersParams{Group: id, Limit: limit, Offset: offset})
	if err != nil {
		i.logger.Warn("failed to list group members", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectGroupMembersRow) Member {
		return Member{User: r.User, AddedOn: r.AddedOn}
	}), total, nil
}

// UserGroups returns the groups of a workspace a user belongs to.
func (i *Instance) UserGroups(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error) {
	ids, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectUserGroupIDs(ctx, &repository.SelectUserGroupIDsParams{User: user, Workspace: workspace})
	if err != nil {
		i.logger.Warn("failed to list user groups", zap.Error(err))
		return nil, db.Error(err)
	}
	return ids, nil
}

// addMembers checks the users are active members of the workspace, then
// adds them.
func (i *Instance) addMembers(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) error {
	if len(users) == 0 {
		return nil
	}
	if len(users) > MaxMembersPerCall {
		return fmt.Errorf("%w: at most %d at once", ErrInvalidMembers, MaxMembersPerCall)
	}
	users = unique(users)
	active, err := i.workspaces.ActiveMembersIn(ctx, workspace, users, tx...)
	if err != nil {
		return err
	}
	if len(active) != len(users) {
		return ErrInvalidMembers
	}
	if _, err = q.InsertGroupMembers(ctx, &repository.InsertGroupMembersParams{Group: id, Users: users}); err != nil {
		i.logger.Warn("failed to add group members", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// log writes an admin log entry for a change of a group.
func (i *Instance) log(
	ctx context.Context,
	tx pgx.Tx,
	action repository.AdminLogAction,
	id types.IDV7,
	actor *types.IDV7,
	metadata map[string]string,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceGroup,
		SubjectID:   id.String(),
		Metadata:    metadata,
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

// validate checks a group's name and description.
func validate(name, description *string) error {
	if name != nil && (*name == "" || utf8.RuneCountInString(*name) > MaxNameLength) {
		return ErrInvalidName
	}
	if description != nil && utf8.RuneCountInString(*description) > MaxDescriptionLength {
		return ErrInvalidName
	}
	return nil
}

// unique drops duplicate users, keeping the first occurrence.
func unique(users []types.IDV7) []types.IDV7 {
	seen := make(map[types.IDV7]struct{}, len(users))
	out := make([]types.IDV7, 0, len(users))
	for _, u := range users {
		if _, ok := seen[u]; !ok {
			seen[u] = struct{}{}
			out = append(out, u)
		}
	}
	return out
}

// trimmedPTR trims a string pointer.
func trimmedPTR(s *string) *string {
	if s == nil {
		return nil
	}
	return new(strings.TrimSpace(*s))
}

// afterCommit is the transaction to read in once a write is done: none
// when the write commits its own, the caller's otherwise. Call it before
// committing, which forgets the owned transaction.
func afterCommit(ownTx pgx.Tx, tx []pgx.Tx) []pgx.Tx {
	if ownTx != nil {
		return nil
	}
	return tx
}

// groupFromDB maps a group row.
func groupFromDB(r *repository.WorkspacesGroup, members int64) Group {
	return Group{
		ID:           r.ID,
		Workspace:    r.Workspace,
		Name:         r.Name,
		Description:  db.ToStringPTR(r.Description),
		MembersCount: members,
		CreatedBy:    r.CreatedBy,
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
}
