package workspaces

import (
	"context"
	"fmt"

	"busypeople.tech/server/internal/pkg/integrations"
	module "busypeople.tech/server/internal/pkg/workspaces"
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
	for idx, m := range members {
		locale, localeErr := r.wsSettings.MemberLocale(ctx, workspace, m.Locale)
		if localeErr != nil {
			return nil, fmt.Errorf("failed to read a member's language: %w", localeErr)
		}
		out[idx].EffectiveLocale = string(locale)
		zone, zoneErr := r.workHours.Location(ctx, workspace, m.TimeZone)
		if zoneErr != nil {
			return nil, fmt.Errorf("failed to read a member's time zone: %w", zoneErr)
		}
		out[idx].EffectiveTimeZone = zone.String()
	}
	return out, nil
}
