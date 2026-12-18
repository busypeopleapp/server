package erasures

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrLastAdmin is returned when the member is the last active admin of
	// a workspace that has other members: another admin must be named
	// first.
	ErrLastAdmin = errors.New("last admin of the workspace")
	// ErrNotMember is returned when the user has no membership in the
	// workspace, nor an erasure waiting.
	ErrNotMember = errors.New("not a member of the workspace")
)

// RequestParams names the member to erase from a workspace.
type RequestParams struct {
	// Workspace is the workspace to erase the member from.
	Workspace types.IDV7
	// User is the member erased.
	User types.IDV7
	// RequestedBy is who asked: the member themself, or an instance admin
	// (whose request is written to the admin log).
	RequestedBy types.IDV7
}

// Request records the erasure of a member's data from a workspace, and
// closes their membership at once: they are gone from the workspace's
// lists and sockets, and are no longer its SaaS owner. The job erases the
// rest within minutes. Requesting an erasure already waiting does nothing
// more.
//
// Returns [workspaces.ErrNoSuchWorkspace], [ErrNotMember], or
// [ErrLastAdmin] for the last active admin of a workspace with other
// members.
func (i *Instance) Request(ctx context.Context, params RequestParams) error {
	w, err := i.workspaces.Get(ctx, params.Workspace)
	if err != nil {
		return err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])

	check, err := q.SelectErasureCheck(ctx, &repository.SelectErasureCheckParams{
		Workspace: params.Workspace, UserID: params.User,
	})
	if err != nil {
		i.logger.Warn("failed to check an erasure", zap.Error(err))
		return db.Error(err)
	}
	if !check.Known {
		return ErrNotMember
	}
	if check.Admin && check.OtherAdmins == 0 && check.OtherMembers > 0 {
		return ErrLastAdmin
	}

	var requestedBy *types.IDV7
	if params.RequestedBy != params.User {
		requestedBy = &params.RequestedBy
	}
	if err = q.InsertWorkspaceErasure(ctx, &repository.InsertWorkspaceErasureParams{
		Workspace:   params.Workspace,
		UserID:      params.User,
		RequestedBy: types.NewNullIDV7FromIDV7(&params.RequestedBy),
	}); err != nil {
		i.logger.Warn("failed to record an erasure", zap.Error(err))
		return db.Error(err)
	}
	if err = i.workspaces.RemoveMember(ctx, params.Workspace, params.User, requestedBy, tx...); err != nil {
		return err
	}
	if w.Owner().Valid && w.Owner().IDV7 == params.User {
		if err = i.workspaces.SetOwner(ctx, w, types.NullIDV7{}, tx...); err != nil {
			return err
		}
	}
	if requestedBy != nil {
		if err = i.logRequest(ctx, tx[0], params); err != nil {
			return err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	ErasuresRequestedTotal.Inc()
	return nil
}

// logRequest writes an instance admin's erasure request to the admin log:
// the member's id only.
func (i *Instance) logRequest(ctx context.Context, tx pgx.Tx, params RequestParams) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &params.RequestedBy,
		Action:      repository.AdminLogActionDelete,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceMembers,
		SubjectID:   params.Workspace.String(),
		Metadata:    map[string]string{"user": params.User.String(), "data": "erased"},
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
