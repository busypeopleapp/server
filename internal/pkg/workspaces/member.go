package workspaces

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceMemberInfos contains information about a workspace member.
type WorkspaceMemberInfos struct {
	Active bool      // Active indicates if the user is an active member of the workspace.
	Admin  bool      // IsAdmin indicates if the user is an admin of the workspace.
	Since  time.Time // Since indicates when the user became a member of the workspace.
}

// GetMemberInfos gets a user membership information in workspace.
// If the user is not a member, it returns nil.
func (w *WorkspaceInstance) GetMemberInfos(
	ctx context.Context,
	user types.IDV7,
	tx ...pgx.Tx,
) (*WorkspaceMemberInfos, error) {
	var row *repository.UsersWorkspace
	if err := w.cache.Once(
		ctx,
		getWorkspaceMemberInfosCacheKey(user, w.ID()),
		&row,
		workspaceCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(w.db.Read().GetRepository(), tx...).
				SelectUserWorkspaceInfos(ctx, &repository.SelectUserWorkspaceInfosParams{
					Workspace: w.data.ID,
					User:      user,
				})
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, nil
		}
		w.logger.Error(
			"failed to get membership information of a user",
			zap.Error(err),
			zap.String("user_id", user.String()),
		)
		return nil, db.Error(err)
	}

	return &WorkspaceMemberInfos{
		Active: row.Active,
		Admin:  row.IsAdmin,
		Since:  row.AddedOn,
	}, nil
}

// IsMember checks if a user is a member of the workspace specified by a given identifier.
func (i *Instance) IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	w, err := i.Get(ctx, workspace, tx...)
	if err != nil {
		return false, err
	}
	if w == nil {
		return false, nil
	}
	infos, err := w.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	if infos == nil {
		return false, nil
	}
	return infos.Active, nil
}

// IsMember checks if a user is a member of the workspace.
func (w *WorkspaceInstance) IsMember(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	infos, err := w.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	if infos == nil {
		return false, nil
	}
	return infos.Active, nil
}

// IsAdmin tells if the given user identifier is an admin of the workspace specified by a given identifier.
func (i *Instance) IsAdmin(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	w, err := i.Get(ctx, workspace, tx...)
	if err != nil {
		return false, err
	}
	if w == nil {
		return false, nil
	}
	infos, err := w.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	if infos == nil {
		return false, nil
	}
	return infos.Active && infos.Admin, nil
}

// IsAdmin checks if a user is a member of the workspace and admin.
func (w *WorkspaceInstance) IsAdmin(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	infos, err := w.GetMemberInfos(ctx, user, tx...)
	if err != nil {
		return false, err
	}
	if infos == nil {
		return false, nil
	}
	return infos.Active && infos.Admin, nil
}

// AddMemberParams are the parameters of [Instance.AddMember].
type AddMemberParams struct {
	Workspace types.IDV7
	User      types.IDV7
	// Names are the member's workspace names: FirstName and LastName are
	// required, the others optional (nil or "" leaves them unset).
	Names MemberNames
	// Position is the member's position in the workspace; nil or ""
	// leaves it unchanged (a removed member brought back keeps theirs).
	Position *string
	Admin    bool // Admin makes the member a workspace admin.
	// Invited records that an invitation to set a password is sent to
	// the member along with the addition (see [Instance.MarkInvited]).
	Invited bool
	Actor   *types.IDV7 // Actor is who adds the member, nil for the system.
}

// AddMember adds a user to a workspace, with their workspace names, in one
// transaction. A removed member is brought back: their names and project
// and chat memberships were kept dormant. Returns [ErrInvalidMemberName]
// for missing or too long names, [ErrAlreadyMember] when the user already
// is an active member, [ErrQuota] when the plan's users quota is
// reached, and [ErrEmailDomainNotAllowed] when the person's email is
// outside the workspace's allowed email domains (bots are not checked);
// nothing is written then.
func (i *Instance) AddMember(ctx context.Context, params AddMemberParams, tx ...pgx.Tx) error {
	if err := params.Names.validate(true); err != nil {
		return err
	}
	position, err := normalizePosition(params.Position)
	if err != nil {
		return err
	}
	if err = i.CheckNamesUsed(ctx, params.Workspace, params.Names); err != nil {
		return err
	}
	if err = i.checkEmailDomain(ctx, params.Workspace, params.User, tx...); err != nil {
		return err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if err = i.insertMember(ctx, q, params, tx...); err != nil {
		return err
	}
	if err = i.upsertMemberNames(ctx, q, params.Workspace, params.User, params.Names); err != nil {
		return err
	}
	if position != nil {
		if err = i.setMemberPosition(ctx, q, params.Workspace, params.User, position); err != nil {
			return err
		}
	}
	if err = i.publishWorkspaceMember(ctx, tx[0], params.Workspace, params.User, true); err != nil {
		return err
	}
	if err = i.logWorkspaceMember(ctx, tx[0], params.Workspace, params.User, true, params.Actor); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	MembersAddedTotal.Inc()
	i.cache.Delete(ctx, getWorkspaceMemberInfosCacheKey(params.User, params.Workspace))
	return nil
}

// RemoveMember removes a user from a workspace. Idempotent: no error if
// they are not an active member.
//
// The removal is soft: the membership row stays, inactive and without
// admin rights, along with the member's workspace names and their
// project and chat memberships, so adding them back restores everything.
// Their content stays attributed to them.
func (i *Instance) RemoveMember(
	ctx context.Context,
	workspace types.IDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		DeactivateUserWorkspace(ctx, &repository.DeactivateUserWorkspaceParams{User: user, Workspace: workspace})
	if err != nil {
		i.logger.Warn("failed to remove member from workspace", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return db.CommitIfOwned(ctx, &ownTx)
	}
	if err = i.db.Write().GetRepository().WithTx(tx[0]).RevokeGuestInvitationsOf(ctx,
		&repository.RevokeGuestInvitationsOfParams{Workspace: workspace, UserID: user}); err != nil {
		i.logger.Warn("failed to revoke the guest invitations of a removed member", zap.Error(err))
		return db.Error(err)
	}

	if err = i.publishWorkspaceMember(ctx, tx[0], workspace, user, false); err != nil {
		return err
	}
	if err = i.logWorkspaceMember(ctx, tx[0], workspace, user, false, admin); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	MembersRemovedTotal.Inc()
	i.cache.Delete(ctx, getWorkspaceMemberInfosCacheKey(user, workspace))
	return nil
}

// insertMember adds the membership row, or reactivates a removed one,
// after checking the plan's users quota.
func (i *Instance) insertMember(
	ctx context.Context,
	q repository.TXQuerier,
	params AddMemberParams,
	tx ...pgx.Tx,
) error {
	w, err := i.Get(ctx, params.Workspace, tx...)
	if err != nil {
		return err
	}
	if w == nil {
		return ErrNoSuchWorkspace
	}
	member, err := w.IsMember(ctx, params.User, tx...)
	if err != nil {
		return err
	}
	if member {
		return ErrAlreadyMember
	}
	if err = i.checkUserQuota(ctx, w, tx...); err != nil {
		return err
	}

	var invitedAt pgtype.Timestamptz
	if params.Invited {
		invitedAt = db.FromTime(time.Now())
	}
	_, err = q.AddUserWorkspace(ctx, &repository.AddUserWorkspaceParams{
		User:      params.User,
		Workspace: params.Workspace,
		IsAdmin:   params.Admin,
		InvitedAt: invitedAt,
	})
	if db.IsErrNotFound(err) {
		// An active membership was created by a concurrent request
		// between the IsMember read and this upsert.
		return ErrAlreadyMember
	}
	if err != nil {
		i.logger.Warn(
			"failed to add member to workspace",
			zap.String("workspace_id", params.Workspace.String()),
			zap.String("user_id", params.User.String()),
			zap.Error(err),
		)
		return db.Error(err)
	}
	return nil
}

func (i *Instance) publishWorkspaceMember(
	ctx context.Context,
	tx pgx.Tx,
	workspace, user types.IDV7,
	added bool,
) error {
	var msg messages.Message

	if added {
		msg = messages.NewWorkspaceAddedMember(workspace, user)
	} else {
		msg = messages.NewWorkspaceRemovedMember(workspace, user)
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish workspace member message: %w", err)
	}
	return nil
}

func (i *Instance) logWorkspaceMember(
	ctx context.Context,
	tx pgx.Tx,
	workspace, user types.IDV7,
	added bool,
	actor *types.IDV7,
) error {
	var action repository.AdminLogAction

	if added {
		action = repository.AdminLogActionCreate
	} else {
		action = repository.AdminLogActionDelete
	}
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceMembers,
		SubjectID:   workspace.String(),
		Metadata:    map[string]string{"user": user.ID.String()},
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

// SetAdmin sets the admin flag for a workspace member. An invalid (zero)
// NullIDV7 workspace signals an instance-level admin grant: the
// users_workspaces row is not updated, but a `WorkspaceGrantAdmin` event
// (with WorkspaceID.Valid=false) and an admin-log entry with empty subject
// id are emitted.
func (i *Instance) SetAdmin(
	ctx context.Context,
	workspace types.NullIDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleAdmin(ctx, workspace, user, admin, true, tx...)
}

// UnsetAdmin unsets the admin flag for a workspace member. An invalid (zero)
// NullIDV7 workspace signals an instance-level admin revocation, with the
// same "no workspace touched, event + log emitted" semantics as SetAdmin.
func (i *Instance) UnsetAdmin(
	ctx context.Context,
	workspace types.NullIDV7,
	user types.IDV7,
	admin *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.toggleAdmin(ctx, workspace, user, admin, false, tx...)
}

func (i *Instance) toggleAdmin(
	ctx context.Context,
	workspace types.NullIDV7,
	user types.IDV7,
	admin *types.IDV7,
	toggle bool,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if workspace.Valid {
		if err = q.UpdateUserWorkspaceAdmin(ctx, &repository.UpdateUserWorkspaceAdminParams{
			User:      user,
			Workspace: workspace.IDV7,
			IsAdmin:   toggle,
		}); err != nil {
			i.logger.Warn("failed to update workspace admin", zap.Error(err))
			return db.Error(err)
		}
	}

	if err = i.publishWorkspaceAdmin(ctx, tx[0], workspace, user, toggle); err != nil {
		return err
	}

	if err = i.logWorkspaceAdmin(ctx, tx[0], workspace, user, toggle, admin); err != nil {
		return err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	if workspace.Valid {
		i.cache.Delete(ctx, getWorkspaceMemberInfosCacheKey(user, workspace.IDV7))
	}

	return nil
}

func (i *Instance) publishWorkspaceAdmin(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.NullIDV7,
	user types.IDV7,
	admin bool,
) error {
	var msg messages.Message

	if admin {
		msg = messages.NewWorkspaceGrantAdmin(workspace, user)
	} else {
		msg = messages.NewWorkspaceRevokeAdmin(workspace, user)
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish workspace admin message: %w", err)
	}
	return nil
}

func (i *Instance) logWorkspaceAdmin(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.NullIDV7,
	user types.IDV7,
	admin bool,
	actor *types.IDV7,
) error {
	var action repository.AdminLogAction

	if admin {
		action = repository.AdminLogActionCreate
	} else {
		action = repository.AdminLogActionDelete
	}
	subjectID := ""
	if workspace.Valid {
		subjectID = workspace.IDV7.String()
	}
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       actor,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceAdmin,
		SubjectID:   subjectID,
		Metadata:    map[string]string{"user": user.ID.String()},
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}

func getWorkspaceMemberInfosCacheKey(user types.IDV7, workspace types.IDV7) string {
	return fmt.Sprintf("workspace_member_infos:%s:%s", user.String(), workspace.String())
}
