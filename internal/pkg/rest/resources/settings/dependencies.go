package settings

import (
	"context"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// Settings is the subset of the settings handler used by the settings resource.
type Settings interface {
	Inspect(ctx context.Context, category, key module.Key, forceGetValue ...bool) *module.Setting
	Public(ctx context.Context) (map[module.Key][]*module.Setting, error)
	Search(
		ctx context.Context,
		loc i18n.Locale,
		categories []module.Key,
		text string,
		onlyModified bool,
		offset, limit int32,
	) (map[module.Key][]*module.Setting, int64, map[module.Key]int64, error)
	Set(ctx context.Context, category, key module.Key, value any) error
}

// Feature tells whether live updates (realtime) run on the instance.
type Feature interface {
	Enabled() bool
}

// Service tells whether an instance service is available: emails
// (mailing), PDF exports (gotenberg).
type Service interface {
	Enabled(ctx context.Context) bool
}

// AppVersions gives the minimum version in force of each app kind that
// has one.
type AppVersions interface {
	MinVersions(ctx context.Context) map[auth.ClientKind]string
}

// MFA tells whether a user has a second factor, which an instance admin
// needs before requiring one from all instance admins.
type MFA interface {
	HasFactor(ctx context.Context, user types.IDV7) (bool, error)
}
