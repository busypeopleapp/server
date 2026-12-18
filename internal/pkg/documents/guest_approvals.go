package documents

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ApproveAsGuestParams carries the decision on a page version of someone
// from outside the workspace.
type ApproveAsGuestParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	Version   int32
	Guest     ApprovalGuest
	Decision  Decision
	Note      *string
}

// ApproveAsGuest records the decision on the latest version of a page of
// someone from outside the workspace, replacing theirs, and notifies the
// page's owners. Whether they may approve it is checked by the guests; the
// page's reviewers do not stop them. [ErrNotLatestVersion] when the page
// changed since, [ErrNotAllowed] when the workspace has no approvals.
func (i *Instance) ApproveAsGuest(ctx context.Context, params ApproveAsGuestParams) (Approval, error) {
	if !params.Decision.Valid() || (params.Note != nil && len([]rune(*params.Note)) > MaxApprovalNote) {
		return Approval{}, ErrInvalidDecision
	}
	if err := i.Allowed(ctx, params.Workspace, WorkspaceApprovals); err != nil {
		return Approval{}, err
	}
	var out Approval
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, params.Workspace, params.Document); err != nil {
			return err
		}
		latest, err := q.SelectMaxDocumentVersion(ctx, params.Document)
		if err != nil {
			i.logger.Warn("failed to read the latest document version", zap.Error(err))
			return db.Error(err)
		}
		if params.Version != latest {
			return ErrNotLatestVersion
		}
		row, err := q.UpsertGuestApproval(ctx, &repository.UpsertGuestApprovalParams{
			Document: params.Document, Version: params.Version, Guest: params.Guest.ID, Name: params.Guest.Name,
			Email: params.Guest.Email, Decision: params.Decision, Note: db.FromStringPTR(params.Note),
		})
		if err != nil {
			i.logger.Warn("failed to record a guest's approval", zap.Error(err))
			return db.Error(err)
		}
		out = guestApprovalFromDB(row)
		if err = i.notifyApproval(ctx, q, tx, params.Workspace, out); err != nil {
			return err
		}
		if err = i.pageApproved(ctx, tx, params.Workspace, out); err != nil {
			return err
		}
		return i.live(ctx, tx, params.Workspace, EventApprovalsChanged, documentEvent(params.Document))
	})
	return out, err
}

// GuestApproval returns the decision on a page version of someone from
// outside the workspace, nil without one, and whether the page takes
// approvals at all now.
func (i *Instance) GuestApproval(
	ctx context.Context,
	workspace, document types.IDV7,
	version int32,
	guest types.IDV7,
) (*Approval, bool, error) {
	q := i.db.Read().GetRepository()
	list, err := i.guestApprovals(ctx, q, document, version, &guest)
	if err != nil {
		return nil, false, err
	}
	var own *Approval
	if len(list) > 0 {
		own = &list[0]
	}
	if err = i.Allowed(ctx, workspace, WorkspaceApprovals); errors.Is(err, ErrNotAllowed) {
		return own, false, nil
	} else if err != nil {
		return nil, false, err
	}
	_, err = i.changeablePage(ctx, i.db.Write().GetRepository(), workspace, document)
	if errors.Is(err, projects.ErrProjectArchived) {
		return own, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return own, version > 0, nil
}

// guestApprovals lists the guests' decisions on a page version, of one of
// them when given.
func (i *Instance) guestApprovals(
	ctx context.Context,
	q repository.Querier,
	document types.IDV7,
	version int32,
	guest *types.IDV7,
) ([]Approval, error) {
	rows, err := q.SelectGuestApprovals(ctx, &repository.SelectGuestApprovalsParams{
		Document: document, Version: version, Guest: types.NewNullIDV7FromIDV7(guest),
	})
	if err != nil {
		i.logger.Warn("failed to list guests' approvals", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, guestApprovalFromDB), nil
}

func guestApprovalFromDB(r *repository.DocumentsGuestsApproval) Approval {
	return Approval{
		Document: r.Document, Version: r.Version, Guest: &ApprovalGuest{ID: r.Guest, Name: r.Name, Email: r.Email},
		Decision: r.Decision, Note: db.ToStringPTR(r.Note), CreatedAt: r.CreatedAt,
	}
}
