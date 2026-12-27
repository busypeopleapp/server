package workspaces

import (
	"context"
	"fmt"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// memberOutputs is what the member routes open to integrations answer:
// the members, with their bot block and, for an integration only, the
// language and time zone to write to them in.
func (r *Resources) memberOutputs(
	ctx context.Context,
	workspace types.IDV7,
	members []module.WorkspaceMember,
) ([]WorkspaceMemberOutput, error) {
	out, err := r.withBots(ctx, workspace, slicesteroid.Map(members, NewWorkspaceMemberOutput))
	if err != nil {
		return nil, err
	}
	if _, ok := integrations.GetAccess(ctx); !ok || len(members) == 0 {
		return out, nil
	}
	fallback, err := r.defaultLocale(ctx, workspace)
	if err != nil {
		return nil, err
	}
	for idx, m := range members {
		out[idx].EffectiveLocale = string(fallback)
		if repository.Locale(m.Locale).Valid() {
			out[idx].EffectiveLocale = m.Locale
		}
		zone, zoneErr := r.workHours.Location(ctx, workspace, m.TimeZone)
		if zoneErr != nil {
			return nil, fmt.Errorf("failed to read a member's time zone: %w", zoneErr)
		}
		out[idx].EffectiveTimeZone = zone.String()
	}
	return out, nil
}

// defaultLocale is the language of the members of a workspace who have
// none: the workspace's, else the server's.
func (r *Resources) defaultLocale(ctx context.Context, workspace types.IDV7) (repository.Locale, error) {
	v, err := r.wsSettings.String(ctx, workspace, workspacesettings.DefaultLocale)
	if err != nil {
		return "", fmt.Errorf("failed to read the workspace default locale: %w", err)
	}
	if l := repository.Locale(v); l.Valid() {
		return l, nil
	}
	return i18n.DefaultLocale.Code(), nil
}
