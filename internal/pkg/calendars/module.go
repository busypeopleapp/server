// Package calendars runs the calendars of workspaces: personal ones,
// shared ones (a meeting room...) and project ones, their events and the
// busy view of private calendars. See README.md.
package calendars

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for the calendars.
var Module = fx.Module("calendars",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*workspacesettings.Instance),
			new(*projects.Instance),
			new(*workspaces.Instance),
			new(*users.Instance),
			new(*mailing.Instance),
			new(*workhours.Instance),
			new(*notifications.Instance),
			new(*integrationevents.Instance),
			new(*plans.Instance),
			new(*guests.Instance),
			new(*chats.Instance),
			new(*integrations.Directory),
		),
	)),
	fx.Invoke(registerDescribers),
	fx.Invoke(registerEventCalls),
	fx.Invoke(registerEventLocator),
)

var (
	// ErrDisabled is returned when the workspace does not have calendars.
	ErrDisabled = errors.New("calendars are disabled")
	// ErrNotInPlan is returned when making a feed or an app password in a
	// workspace whose plan does not include [SyncPlanFeature].
	ErrNotInPlan = errors.New("external calendar sync is not in the workspace's plan")
	// ErrSyncDisabled is returned when making a feed or an app password in
	// a workspace whose admins turned [WorkspaceSync] off.
	ErrSyncDisabled = errors.New("external calendar sync is disabled")
	// ErrNoSuchCalendar is returned for an unknown calendar, or one the
	// actor cannot see.
	ErrNoSuchCalendar = errors.New("no such calendar")
	// ErrNoSuchEvent is returned for an unknown event, or one the actor
	// cannot see.
	ErrNoSuchEvent = errors.New("no such event")
	// ErrNoSuchProject is returned for an unknown project, or one the actor
	// cannot read.
	ErrNoSuchProject = errors.New("no such project")
	// ErrForbidden is returned when the actor may see but not change.
	ErrForbidden = errors.New("forbidden")
	// ErrDefaultCalendar is returned when deleting a default calendar.
	ErrDefaultCalendar = errors.New("default calendar cannot be deleted")
	// ErrTooManyCalendars is returned past [MaxCalendars] personal
	// calendars, or [MaxSharedCalendars] shared ones.
	ErrTooManyCalendars = errors.New("too many calendars")
	// ErrTooManyEvents is returned past [MaxEvents] in a calendar.
	ErrTooManyEvents = errors.New("too many events")
	// ErrInvalidCalendar is returned for a missing or too long name, or a
	// malformed color.
	ErrInvalidCalendar = errors.New("invalid calendar")
	// ErrInvalidEvent is returned for a malformed event: title, times,
	// time zone or texts.
	ErrInvalidEvent = errors.New("invalid event")
	// ErrInvalidRecurrence is returned for a repeat rule that cannot be
	// read, or repeats more often than hourly.
	ErrInvalidRecurrence = errors.New("invalid recurrence")
	// ErrInvalidOccurrence is returned for an occurrence a series does not
	// have.
	ErrInvalidOccurrence = errors.New("invalid occurrence")
	// ErrInvalidRange is returned for a date range that is empty or longer
	// than [MaxRange].
	ErrInvalidRange = errors.New("invalid range")
	// ErrOverlap is returned when an event would overlap another busy one
	// of a calendar that refuses overlaps.
	ErrOverlap = errors.New("event overlaps another one")
)

// Calendar live events.
const (
	EventCalendarCreated = "calendar.created"
	EventCalendarUpdated = "calendar.updated"
	EventCalendarDeleted = "calendar.deleted"
	EventEventCreated    = "event.created"
	EventEventUpdated    = "event.updated"
	EventEventDeleted    = "event.deleted"
)

// Actor is who acts: a member of the workspace, maybe one of its admins.
type Actor struct {
	User           types.IDV7
	WorkspaceAdmin bool
}

// Instance runs the calendars.
type Instance struct {
	broker            Broker
	workspaceSettings WorkspaceSettings
	projects          Projects
	workspaces        Workspaces
	users             Users
	mailing           Mailing
	workHours         WorkHours
	notifications     Notifications
	integrations      IntegrationEvents
	plans             Plans
	guests            Guests
	chats             Chats
	callBots          CallBots
	db                db.Handler
	cache             cachestore.Storer
	logger            *zap.Logger
}

// New creates the calendars. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	b Broker,
	ws WorkspaceSettings,
	p Projects,
	w Workspaces,
	u Users,
	m Mailing,
	wh WorkHours,
	n Notifications,
	ie IntegrationEvents,
	pl Plans,
	g Guests,
	c Chats,
	cb CallBots,
	handler db.Handler,
	cache cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		broker:            b,
		workspaceSettings: ws,
		projects:          p,
		workspaces:        w,
		users:             u,
		mailing:           m,
		workHours:         wh,
		notifications:     n,
		integrations:      ie,
		plans:             pl,
		guests:            g,
		chats:             c,
		callBots:          cb,
		db:                handler,
		cache:             cache,
		logger:            log.ComponentLogger(logger, "calendars"),
	}
}

// liveData is what a live event says: identifiers only.
type liveData struct {
	Calendar types.IDV7  `json:"calendar"`
	Event    *types.IDV7 `json:"event,omitempty"`
	// Attendees are the people invited to the event, whose calendars show
	// it too.
	Attendees []types.IDV7 `json:"attendees,omitempty"`
}

// requireEnabled checks the workspace has calendars.
func (i *Instance) requireEnabled(ctx context.Context, workspace types.IDV7) error {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether calendars are enabled: %w", err)
	}
	if !enabled {
		return ErrDisabled
	}
	return nil
}

// requireSync checks the workspace has calendars and their external sync
// (CalDAV and feeds), [WorkspaceSync]: [ErrDisabled] without calendars,
// [ErrNotInPlan] when its plan does not include [SyncPlanFeature],
// [ErrSyncDisabled] when its admins turned it off.
func (i *Instance) requireSync(ctx context.Context, workspace types.IDV7) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	on, err := i.workspaceSettings.Bool(ctx, workspace, WorkspaceSync)
	if err != nil {
		return fmt.Errorf("failed to read whether calendar sync is enabled: %w", err)
	}
	if on {
		return nil
	}
	ent, err := i.plans.Entitlements(ctx, workspace)
	if err != nil {
		return fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	if !ent.Includes(SyncPlanFeature) {
		return ErrNotInPlan
	}
	return ErrSyncDisabled
}

// requireServed checks a workspace serves its calendars to outside
// clients (CalDAV and feeds), which only read them: calendars are turned
// and their sync on, and the workspace is neither locked nor deleted.
// [ErrDisabled], [ErrNotInPlan] or [ErrSyncDisabled] otherwise.
func (i *Instance) requireServed(ctx context.Context, workspace types.IDV7) error {
	if err := i.requireSync(ctx, workspace); err != nil {
		return err
	}
	ws, err := i.workspaces.Get(ctx, workspace)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return ErrDisabled
	}
	if err != nil {
		return fmt.Errorf("failed to read the workspace: %w", err)
	}
	if ws.State() == repository.WorkspaceStateLocked {
		return ErrDisabled
	}
	return nil
}

// op is a transaction begun by [Instance.begin], and its queries.
type op struct {
	tx pgx.Tx
	q  repository.TXQuerier
	// after runs once the transaction commits (metrics).
	after []func()
	// bots tells which members, of those looked at, are bots that join
	// calls.
	bots map[types.IDV7]bool
}

// begin starts a transaction on the primary; the caller rolls it back.
func (i *Instance) begin(ctx context.Context) (*op, error) {
	tx, _, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	return &op{
		tx: tx, q: i.db.Write().GetRepository().WithTx(tx), bots: map[types.IDV7]bool{},
	}, nil
}

// commit commits a transaction begun by [Instance.begin].
func (i *Instance) commit(ctx context.Context, o *op) error {
	if err := db.CommitIfOwned(ctx, &o.tx); err != nil {
		return err
	}
	for _, f := range o.after {
		f()
	}
	return nil
}

// rollback rolls back a transaction begun by [Instance.begin], unless it
// was committed.
func (i *Instance) rollback(ctx context.Context, o *op) {
	db.RollbackIfNeeded(ctx, &o.tx, i.logger)
}

// publish writes a live event to the outbox in the transaction of the
// change, routed by workspace: it goes out once that commits.
func (i *Instance) publish(
	ctx context.Context,
	tx pgx.Tx,
	workspace, calendar types.IDV7,
	eventType string,
	event *types.IDV7,
	attendees ...types.IDV7,
) error {
	data, err := json.Marshal(liveData{Calendar: calendar, Event: event, Attendees: attendees})
	if err != nil {
		return fmt.Errorf("failed to encode a live calendar event: %w", err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelCalendars,
		messages.NewCalendarEvent(workspace, calendar, eventType, data),
		broker.WithTX(tx),
		broker.WithRoutingKey(workspace.String()),
	); err != nil {
		return fmt.Errorf("failed to publish a live calendar event: %w", err)
	}
	return i.integrationChange(ctx, tx, workspace, calendar, eventType, event)
}

// dbErr logs a database failure and returns [db.Error].
func (i *Instance) dbErr(what string, err error) error {
	i.logger.Warn("failed to "+what, zap.Error(err))
	return db.Error(err)
}

// registerEventCalls lets the guests ask where the calls of events stand.
func registerEventCalls(g *guests.Instance, i *Instance) {
	g.SetEventCalls(i)
}

// registerEventLocator lets the actions of the bots' messages open events.
func registerEventLocator(c *chats.Instance, i *Instance) {
	c.SetEventLocator(i.LocateForBot)
}
