package workspacesettings

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// Cut is a setting a plan change turned off, or lowered.
type Cut struct {
	Key   Key
	Kind  Kind
	Title string
	// Before and After are its effective values, as strings.
	Before string
	After  string
	// Feature or Limit is what it needs of the plan.
	Feature plans.Feature
	Limit   plans.LimitKey
	// Customized is true when the workspace set its value, false when it
	// has the default one.
	Customized bool
}

// Cuts lists the settings of a workspace that go from on to off, or down,
// when its plan allows `after` instead of `before`. Only settings a plan
// gates or limits can be cut.
func (i *Instance) Cuts(ctx context.Context, workspace types.IDV7, before, after plans.Entitlements) ([]Cut, error) {
	rows, err := i.rows(ctx, workspace)
	if err != nil {
		return nil, err
	}
	was, err := i.listWith(ctx, rows, before)
	if err != nil {
		return nil, err
	}
	is, err := i.listWith(ctx, rows, after)
	if err != nil {
		return nil, err
	}
	var out []Cut
	for n, s := range is {
		spec, ok := getSpec(s.Key)
		if !ok || spec.Feature == "" && spec.PlanLimit == "" || !lower(s.Kind, was[n].Value, s.Value) {
			continue
		}
		out = append(out, Cut{Key: s.Key, Kind: s.Kind, Title: s.Title, Before: was[n].Value, After: s.Value,
			Feature: spec.Feature, Limit: spec.PlanLimit, Customized: s.Customized})
	}
	return out, nil
}

const (
	handlerPlanUpdated          = "workspace settings cut by a plan update"
	handlerWorkspacePlanChanged = "workspace settings cut by a plan change"
)

// HandlePlanUpdated reports the settings an updated plan cut in each of
// its workspaces.
func (i *Instance) HandlePlanUpdated(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.PlanUpdated](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	workspaces, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspacesByPlan(ctx, msg.PlanID)
	if err != nil {
		i.logger.Warn("failed to list the workspaces of a plan", zap.Error(err))
		return db.Error(err)
	}
	before, after := plans.EntitlementsFromSnapshot(msg.Before), plans.EntitlementsFromSnapshot(msg.After)
	for _, ws := range workspaces {
		if err = i.reportCuts(ctx, tx, ws, before, after); err != nil {
			return err
		}
	}
	return nil
}

// HandleWorkspacePlanChanged reports the settings the new plan of a
// workspace cut.
func (i *Instance) HandleWorkspacePlanChanged(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspacePlanChanged](env)
	if err != nil {
		return fmt.Errorf("failed to parse envelope: %w", err)
	}
	return i.reportCuts(ctx, tx, msg.WorkspaceID,
		plans.EntitlementsFromSnapshot(msg.Before), plans.EntitlementsFromSnapshot(msg.After))
}

// reportCuts records each setting a plan change cut in the admin log, and
// publishes them for the workspace's admins to be emailed.
func (i *Instance) reportCuts(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	before, after plans.Entitlements,
) error {
	cuts, err := i.Cuts(ctx, workspace, before, after)
	if err != nil || len(cuts) == 0 {
		return err
	}
	settings := make([]messages.SettingCut, 0, len(cuts))
	for _, c := range cuts {
		if _, err = i.adminLogs.Create(ctx, adminlogs.CreateParams{
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeWorkspace,
			SubjectID:   workspace.String(),
			Metadata: map[string]string{
				"setting": string(c.Key), "value": c.After, "before": c.Before, "reason": "plan",
			},
		}, tx); err != nil {
			return fmt.Errorf("failed to log a setting cut by the plan: %w", err)
		}
		settings = append(settings, messages.SettingCut{
			Key: string(c.Key), Title: c.Title, Kind: string(c.Kind), Before: c.Before, After: c.After,
		})
	}
	admins, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspaceAdmins(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list the workspace admins", zap.Error(err))
		return db.Error(err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewWorkspaceSettingsCut(workspace, admins, settings), broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish the settings cut by the plan: %w", err)
	}
	return nil
}

// lower tells whether a value went off (bool) or down (int).
func lower(kind Kind, before, after string) bool {
	switch kind {
	case KindBool:
		return before == "true" && after == "false"
	case KindInt:
		b, errB := strconv.ParseInt(before, 10, 64)
		a, errA := strconv.ParseInt(after, 10, 64)
		return errB == nil && errA == nil && a < b
	case KindString:
	}
	return false
}
