package saas

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// ErrUnknownPlan is returned when a workspace is given a plan no SaaS
// manages under that identifier.
var ErrUnknownPlan = errors.New("unknown managed plan")

// WorkspaceSpec is a managed workspace as the SaaS sends it.
type WorkspaceSpec struct {
	Name string
	Slug string
	// Plan is the external id of its managed plan, nil for none.
	Plan  *string
	State repository.WorkspaceState
	Owner OwnerSpec
}

// Managed is a managed workspace, with the external id of its plan and
// its owner.
type Managed struct {
	Workspace workspaces.Workspace
	// Plan is the external id of its plan, nil without one.
	Plan *string
	// Owner is the owner the SaaS named, nil when there is none (their
	// account was deleted).
	Owner *Owner
}

// PutWorkspace creates the workspace managed under `externalID`, or brings
// it to `spec`, restoring it when it was deleted; true when it was
// created. Its owner becomes an admin of it (see [OwnerSpec]). Sent
// again, the same spec changes nothing. All of it is one transaction.
// [ErrUnknownPlan] for a plan not managed, else the errors of the
// workspaces package as they are ([workspaces.ErrUsedSlug],
// [workspaces.ErrInvalidSlug], [workspaces.ErrInvalidState],
// [workspaces.ErrRestoreTooLate], [workspaces.ErrUsedExternalID] when
// created at the same time, [workspaces.ErrInvalidMemberName],
// [workspaces.ErrQuota] when its plan has no room for the owner).
func (i *Instance) PutWorkspace(ctx context.Context, externalID string, spec WorkspaceSpec) (Managed, bool, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return Managed{}, false, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	plan, err := i.managedPlan(ctx, spec.Plan, tx[0])
	if err != nil {
		return Managed{}, false, err
	}
	w, err := i.workspaces.GetByExternalID(ctx, externalID, tx...)
	created := errors.Is(err, workspaces.ErrNoSuchWorkspace)
	switch {
	case created:
		w, err = i.createWorkspace(ctx, externalID, spec, plan, tx[0])
	case err != nil:
		err = fmt.Errorf("failed to get the workspace: %w", err)
	default:
		w, err = i.updateWorkspace(ctx, w, spec, plan, tx[0])
	}
	if err != nil {
		return Managed{}, false, err
	}

	owner, err := i.ensureOwner(ctx, w, spec.Owner, tx[0])
	if err != nil {
		return Managed{}, false, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Managed{}, false, err
	}
	return Managed{Workspace: w, Plan: spec.Plan, Owner: owner}, created, nil
}

// GetWorkspace returns the workspace managed under `externalID`, deleted
// or not (see [workspaces.Workspace.DeletedAt]).
// [workspaces.ErrNoSuchWorkspace] when there is none, or it was purged.
func (i *Instance) GetWorkspace(ctx context.Context, externalID string) (Managed, error) {
	w, err := i.workspaces.GetByExternalID(ctx, externalID)
	if err != nil {
		return Managed{}, err
	}
	m := Managed{Workspace: w}
	if planID := w.Plan(); planID.Valid {
		p, planErr := i.plans.Get(ctx, planID.IDV7)
		switch {
		case errors.Is(planErr, plans.ErrNoSuchPlan):
		case planErr != nil:
			return Managed{}, fmt.Errorf("failed to get the plan: %w", planErr)
		default:
			m.Plan = p.ExternalID()
		}
	}
	if m.Owner, err = i.currentOwner(ctx, w); err != nil {
		return Managed{}, err
	}
	return m, nil
}

// DeleteWorkspace deletes the workspace managed under `externalID` (see
// [workspaces.Instance.Delete]): purged later, restored by a
// [Instance.PutWorkspace] until then. Nothing when there is none, or it
// already is deleted.
func (i *Instance) DeleteWorkspace(ctx context.Context, externalID string) error {
	w, err := i.workspaces.GetByExternalID(ctx, externalID)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to get the workspace: %w", err)
	}
	if err = i.workspaces.Delete(ctx, w.ID(), nil); err != nil && !errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return fmt.Errorf("failed to delete the workspace: %w", err)
	}
	return nil
}

// managedPlan is the id of the plan managed under `externalID`, invalid
// for none.
func (i *Instance) managedPlan(ctx context.Context, externalID *string, tx pgx.Tx) (types.NullIDV7, error) {
	if externalID == nil {
		return types.NullIDV7{}, nil
	}
	p, err := i.plans.GetByExternalID(ctx, *externalID, tx)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return types.NullIDV7{}, ErrUnknownPlan
	}
	if err != nil {
		return types.NullIDV7{}, fmt.Errorf("failed to get the plan: %w", err)
	}
	return types.NewNullIDV7FromIDV7(new(p.ID())), nil
}

// createWorkspace creates a managed workspace, in its state.
func (i *Instance) createWorkspace(
	ctx context.Context,
	externalID string,
	spec WorkspaceSpec,
	plan types.NullIDV7,
	tx pgx.Tx,
) (workspaces.Workspace, error) {
	w, err := i.workspaces.Create(ctx, workspaces.CreateParams{
		Name:       spec.Name,
		Slug:       spec.Slug,
		Plan:       plan,
		ExternalID: &externalID,
	}, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to create the workspace: %w", err)
	}
	if spec.State == repository.WorkspaceStateActive {
		return w, nil
	}
	if w, err = i.workspaces.Update(ctx, w.ID(), workspaces.UpdateParams{State: &spec.State}, tx); err != nil {
		return nil, fmt.Errorf("failed to set the workspace state: %w", err)
	}
	return w, nil
}

// updateWorkspace restores a deleted managed workspace, then changes what
// differs from `spec`.
func (i *Instance) updateWorkspace(
	ctx context.Context,
	w workspaces.Workspace,
	spec WorkspaceSpec,
	plan types.NullIDV7,
	tx pgx.Tx,
) (workspaces.Workspace, error) {
	var err error
	if w.DeletedAt() != nil {
		if w, err = i.workspaces.Restore(ctx, w.ID(), nil, tx); err != nil {
			return nil, fmt.Errorf("failed to restore the workspace: %w", err)
		}
	}
	params, changed := workspaceUpdate(w, spec, plan)
	if !changed {
		return w, nil
	}
	if w, err = i.workspaces.Update(ctx, w.ID(), params, tx); err != nil {
		return nil, fmt.Errorf("failed to update the workspace: %w", err)
	}
	return w, nil
}

// workspaceUpdate are the changes that bring a workspace to `spec`; false
// when it already is.
func workspaceUpdate(w workspaces.Workspace, spec WorkspaceSpec, plan types.NullIDV7) (workspaces.UpdateParams, bool) {
	var params workspaces.UpdateParams
	changed := false
	if w.Name() != spec.Name {
		params.Name, changed = new(spec.Name), true
	}
	if w.Slug() != spec.Slug {
		params.Slug, changed = new(spec.Slug), true
	}
	current := w.Plan()
	switch {
	case plan.Valid && (!current.Valid || current.IDV7 != plan.IDV7):
		params.Plan, changed = plan, true
	case !plan.Valid && current.Valid:
		params.RemovePlan, changed = true, true
	}
	if w.State() != spec.State {
		params.State, changed = new(spec.State), true
	}
	return params, changed
}
