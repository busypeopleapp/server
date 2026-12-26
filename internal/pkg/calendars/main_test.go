package calendars_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	calendarsMocks "busypeople.tech/server/testhelpers/mocks/internals/calendars"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

type mocks struct {
	broker            *calendarsMocks.Broker
	projects          *calendarsMocks.Projects
	workspaceSettings *calendarsMocks.WorkspaceSettings
	workspaces        *calendarsMocks.Workspaces
	users             *calendarsMocks.Users
	mailing           *calendarsMocks.Mailing
	workHours         *calendarsMocks.WorkHours
	notifications     *calendarsMocks.Notifications
	integrations      *calendarsMocks.IntegrationEvents
	plans             *calendarsMocks.Plans
	guests            *calendarsMocks.Guests
	chats             *calendarsMocks.Chats
	callBots          *calendarsMocks.CallBots
	cache             *cachestoreMocks.Storer
	read              pgxmock.PgxConnIface
	write             pgxmock.PgxConnIface
	// bots are the members who are bots that join calls.
	bots []types.IDV7
}

func (m *mocks) botsAmong(
	_ context.Context,
	_ types.IDV7,
	users []types.IDV7,
	_ ...pgx.Tx,
) (map[types.IDV7]integrations.Integration, error) {
	out := map[types.IDV7]integrations.Integration{}
	for _, u := range users {
		if slices.Contains(m.bots, u) {
			out[u] = integrations.Integration{Bot: u}
		}
	}
	return out, nil
}

func getInstance(t testing.TB) (*calendars.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		broker:            calendarsMocks.NewBroker(t),
		projects:          calendarsMocks.NewProjects(t),
		workspaceSettings: calendarsMocks.NewWorkspaceSettings(t),
		workspaces:        calendarsMocks.NewWorkspaces(t),
		users:             calendarsMocks.NewUsers(t),
		mailing:           calendarsMocks.NewMailing(t),
		workHours:         calendarsMocks.NewWorkHours(t),
		notifications:     calendarsMocks.NewNotifications(t),
		integrations:      calendarsMocks.NewIntegrationEvents(t),
		plans:             calendarsMocks.NewPlans(t),
		guests:            calendarsMocks.NewGuests(t),
		chats:             calendarsMocks.NewChats(t),
		callBots:          calendarsMocks.NewCallBots(t),
		cache:             cachestoreMocks.NewStorer(t),
		read:              read,
		write:             write,
	}
	// Integration changes are tested where they are published.
	m.integrations.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	// Working hours restrict nothing unless a test says otherwise.
	m.workHours.On("CheckEvent", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(nil).Maybe()
	// Calls going on are tested with the calls of events.
	m.chats.On("EndEventCalls", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).
		Maybe()
	// Attendees are people unless a test makes some bots.
	m.callBots.EXPECT().CallBots(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(m.botsAmong).
		Maybe()
	m.callBots.EXPECT().CallBots(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(m.botsAmong).Maybe()
	// Nicknames are used unless a test says otherwise.
	m.workspaceSettings.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).
		Return(true, nil).
		Maybe()
	return calendars.New(m.broker, m.workspaceSettings, m.projects, m.workspaces, m.users, m.mailing, m.workHours,
		m.notifications, m.integrations, m.plans, m.guests, m.chats, m.callBots, dbDriver, m.cache, zap.NewNop()), m
}

// enabled expects calendars to be read as on (or off) for a workspace.
func enabled(m *mocks, ws types.IDV7, on bool) {
	m.workspaceSettings.On("Bool", mock.Anything, ws, calendars.WorkspaceEnabled).Return(on, nil).Once()
}

// sync is whether a workspace has calendar sync, and why not.
type sync int

const (
	syncOn sync = iota
	syncOffByPlan
	syncOffByAdmin
)

// synced expects calendars on for a workspace, and its calendar sync read:
// on, off because its plan does not include it, or turned off.
func synced(m *mocks, ws types.IDV7, s sync) {
	enabled(m, ws, true)
	m.workspaceSettings.On("Bool", mock.Anything, ws, calendars.WorkspaceSync).Return(s == syncOn, nil).Once()
	if s == syncOn {
		return
	}
	features := []plans.Feature{calendars.PlanFeature}
	if s == syncOffByAdmin {
		features = append(features, calendars.SyncPlanFeature)
	}
	m.plans.On("Entitlements", mock.Anything, ws).
		Return(plans.NewEntitlements(plans.NewPlan(&repository.Plan{}, features, nil)), nil).
		Once()
}

// served expects calendars on for a workspace in a state, with their sync
// in its plan, as CalDAV and feeds check them.
func served(t *testing.T, m *mocks, ws types.IDV7, state repository.WorkspaceState) {
	t.Helper()
	synced(m, ws, syncOn)
	w := workspacesMocks.NewWorkspace(t)
	w.On("State").Return(state).Maybe()
	m.workspaces.On("Get", mock.Anything, ws).Return(w, nil).Once()
}

// expectLive expects a live event published in the transaction.
func expectLive(m *mocks, eventType string) {
	m.broker.On("Publish", mock.Anything, broker.ChannelCalendars, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.CalendarEvent)
		return ok && e.EventType == eventType
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

var calendarColumns = []string{
	"workspace", "id", "kind", "owner", "name", "color", "is_default", "visibility", "members_can_edit",
	"no_overlap", "created_at", "updated_at", "description",
}

// testCalendar describes a calendar row for the mocks.
type testCalendar struct {
	ws, id         types.IDV7
	owner          *types.IDV7
	name           *string
	isDefault      bool
	private        bool
	membersCanEdit bool
	noOverlap      bool
	description    *string
}

func (c testCalendar) values() []any {
	kind, visibility := repository.CalendarKindShared, repository.CalendarVisibilityPublic
	if c.owner != nil {
		kind = repository.CalendarKindPersonal
	}
	if c.private {
		visibility = repository.CalendarVisibilityPrivate
	}
	name := pgtypeText(c.name)
	return []any{
		c.ws, c.id, kind, types.NewNullIDV7FromIDV7(c.owner), name, pgtypeText(nil), c.isDefault, visibility,
		c.membersCanEdit, c.noOverlap, time.Now(), time.Now(), pgtypeText(c.description),
	}
}

func (c testCalendar) rows(conn pgxmock.PgxConnIface) *pgxmock.Rows {
	return conn.NewRows(calendarColumns).AddRow(c.values()...)
}

var eventColumns = []string{
	"workspace", "id", "calendar", "uid", "parent", "recurrence_id", "starts_at", "ends_at", "last_ends_at",
	"time_zone", "all_day", "busy", "private", "status", "rrule", "exdates", "title", "description", "location",
	"meeting", "call_url", "revision", "created_by", "created_at", "updated_at",
	"created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name", "call_enabled",
}

// eventRows builds event rows from events.
func eventRows(conn pgxmock.PgxConnIface, events ...calendars.Event) *pgxmock.Rows {
	rows := conn.NewRows(eventColumns)
	for _, e := range events {
		status := e.Status
		if status == "" {
			status = repository.CalendarEventStatusConfirmed
		}
		tz := e.TimeZone
		if tz == "" {
			tz = "UTC"
		}
		exdates := e.ExDates
		if exdates == nil {
			exdates = []time.Time{}
		}
		uid := e.UID
		if uid == "" {
			uid = e.ID.String()
		}
		var rule *string
		if e.Recurrence != "" {
			rule = &e.Recurrence
		}
		rows.AddRow(e.Workspace, e.ID, e.Calendar, uid, types.NewNullIDV7FromIDV7(e.Parent),
			pgtypeTime(e.RecurrenceID), e.Start, e.End, pgtypeTime(e.LastEnd), tz, e.AllDay, e.Busy, e.Private,
			status, pgtypeText(rule), exdates, e.Title, e.Description, e.Location, pgtypeText(nil), pgtypeText(nil),
			int32(0), types.NewNullIDV7FromIDV7(e.CreatedBy), time.Now(), time.Now(),
			types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, e.CallEnabled)
	}
	return rows
}

func pgtypeText(s *string) any {
	return db.FromStringPTR(s)
}

func pgtypeTime(t *time.Time) any {
	return db.FromTimePTR(t)
}

var errNoRows = pgx.ErrNoRows

var attendeeColumns = []string{
	"workspace", "event", "user", "occurrence", "answer", "comment", "hidden", "answered_at", "created_at",
}

// expectAttendees expects the attendees of an event to be read: `users`,
// with their answers to all of it.
func expectAttendees(conn pgxmock.PgxConnIface, ws, event types.IDV7, users map[types.IDV7]repository.CalendarAnswer) {
	rows := conn.NewRows(attendeeColumns)
	for u, a := range users {
		rows.AddRow(ws, event, u, pgtypeTime(nil), a, "", false, pgtypeTime(nil), time.Now())
	}
	conn.ExpectQuery("-- name: SelectEventAttendees").WithArgs(ws, []types.IDV7{event}).WillReturnRows(rows)
}

var externalColumns = []string{
	"workspace", "id", "event", "email", "title", "answer", "comment", "asked_again", "answered_at",
	"cancelled_at", "created_at", "can_join_call",
}

// externalRows builds rows of people invited to an event by email; a nil
// event is a withdrawn invitation.
func externalRows(
	conn pgxmock.PgxConnIface,
	ws types.IDV7,
	event *types.IDV7,
	list ...calendars.ExternalAttendee,
) *pgxmock.Rows {
	rows := conn.NewRows(externalColumns)
	for _, a := range list {
		rows.AddRow(ws, a.ID, types.NewNullIDV7FromIDV7(event), a.Email, "Review", a.Answer, a.Comment,
			a.AskedAgain, pgtypeTime(a.AnsweredAt), pgtypeTime(nil), time.Now(), db.FromBoolPTR(a.CanJoinCall))
	}
	return rows
}

// expectExternal expects who is invited to an event by email to be read:
// nobody.
func expectExternal(conn pgxmock.PgxConnIface, ws, event types.IDV7) {
	conn.ExpectQuery("-- name: SelectExternalAttendees").WithArgs(ws, []types.IDV7{event}).
		WillReturnRows(externalRows(conn, ws, &event))
}
