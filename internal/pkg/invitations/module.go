// Package invitations invites people who have no password yet to a
// workspace: by email, or with a link to give them when the instance sends
// no mail. See README.md.
package invitations

import (
	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module for the invitations.
var Module = fx.Module("invitations",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*auth.I),
			new(*mailing.Instance),
			new(*users.Instance),
			new(*workspacesettings.Instance),
			new(*workhours.Instance),
		),
	)),
)

// Instance is the invitations handler.
type Instance struct {
	auth       Auth
	mailing    Mailing
	users      Users
	wsSettings WorkspaceSettings
	workHours  WorkHours
}

// New creates the invitations handler.
func New(a Auth, m Mailing, u Users, wsSettings WorkspaceSettings, workHours WorkHours) *Instance {
	return &Instance{auth: a, mailing: m, users: u, wsSettings: wsSettings, workHours: workHours}
}
