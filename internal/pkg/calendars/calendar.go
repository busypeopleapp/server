package calendars

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Limits of calendars.
const (
	// MaxCalendars is the most personal calendars a user has in a
	// workspace, the default one included.
	MaxCalendars = 10
	// MaxSharedCalendars is the most shared calendars of a workspace.
	MaxSharedCalendars = 100
	// MaxCalendarNameLength bounds a calendar name, in characters.
	MaxCalendarNameLength = 100
	// MaxCalendarDescriptionLength bounds a calendar description, in
	// characters.
	MaxCalendarDescriptionLength = 1000
)

// Access is what a reader sees of a calendar's events.
type Access string

const (
	// AccessFull shows the events, but the details of private events to
	// anyone but who manages the calendar.
	AccessFull Access = "full"
	// AccessBusy shows only when the calendar is busy.
	AccessBusy Access = "busy"
)

// Calendar is a personal or shared calendar, as a reader sees it.
type Calendar struct {
	Workspace types.IDV7
	ID        types.IDV7
	Kind      repository.CalendarKind
	// Owner is the owner of a personal calendar.
	Owner *types.IDV7
	// Name is empty for a default calendar never renamed (clients show
	// their own "Default"), and for another's private calendar.
	Name string
	// Color is a "#rrggbb" color, or empty.
	Color string
	// Description is empty when there is none, and for another's private
	// calendar.
	Description    string
	Default        bool
	Visibility     repository.CalendarVisibility
	MembersCanEdit bool
	NoOverlap      bool
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// Access is what the reader sees of its events.
	Access Access
	// CanEdit tells whether the reader may change its events, and
	// CanManage the calendar itself.
	CanEdit   bool
	CanManage bool
	// Hidden and PrefColor are the reader's prefs of a calendar that is
	// not theirs.
	Hidden    bool
	PrefColor string
	// Subscribed tells the calendar is in the reader's list by their
	// choice: always for their own calendars.
	Subscribed bool
}

// CalendarParams create a calendar: a personal one, or a shared one
// (workspace admins).
type CalendarParams struct {
	Name        string
	Color       string
	Description string
	// Visibility defaults to private for a personal calendar, public for a
	// shared one.
	Visibility *repository.CalendarVisibility
	Shared     bool
	// MembersCanEdit and NoOverlap are options of shared calendars.
	MembersCanEdit bool
	NoOverlap      bool
}

// UpdateCalendarParams change a calendar: nil leaves a field as it is, an
// empty color clears it, and an empty name clears a default calendar's.
type UpdateCalendarParams struct {
	Name *string
	// Description is cleared when empty.
	Description    *string
	Color          *string
	Visibility     *repository.CalendarVisibility
	MembersCanEdit *bool
	NoOverlap      *bool
}

// Calendars returns the calendars the actor lists: their own (their
// default one first, created the first time), the shared ones they
// subscribed to and those they manage, and the members' calendars they
// subscribed to (see [Instance.Subscribe]).
func (i *Instance) Calendars(ctx context.Context, workspace types.IDV7, actor Actor) ([]Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	q := i.db.Write().GetRepository()
	if err := q.EnsureDefaultCalendar(ctx, &repository.EnsureDefaultCalendarParams{
		Workspace: workspace, Owner: actor.User,
	}); err != nil {
		return nil, i.dbErr("create a default calendar", err)
	}
	rows, err := q.SelectUserCalendars(ctx, &repository.SelectUserCalendarsParams{
		Workspace: workspace, UserID: actor.User, Manager: actor.WorkspaceAdmin,
	})
	if err != nil {
		return nil, i.dbErr("list calendars", err)
	}
	out := make([]Calendar, 0, len(rows))
	for _, r := range rows {
		c := calendarFor(calendarRow(r), actor)
		c.Hidden, c.PrefColor = r.PrefHidden, db.ToString(r.PrefColor)
		c.Subscribed = r.Subscribed || c.Owner != nil && *c.Owner == actor.User
		out = append(out, c)
	}
	return out, nil
}

// SharedCalendars returns the shared calendars of the workspace, by name,
// as the actor sees them (their name and description hidden when they see
// only busy slots), with whether they subscribed: a page of them, and how
// many there are. `search` matches the names the actor may read.
func (i *Instance) SharedCalendars(
	ctx context.Context,
	workspace types.IDV7,
	search string,
	offset, limit int32,
	actor Actor,
) ([]Calendar, int64, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, 0, err
	}
	params := &repository.SelectSharedCalendarsParams{
		Workspace: workspace, UserID: actor.User, Manager: actor.WorkspaceAdmin, Off: offset, Lim: limit,
	}
	if search = strings.TrimSpace(search); search != "" {
		params.Search = db.FromString(likeEscaper.Replace(search))
	}
	rows, err := i.db.Read().GetRepository().SelectSharedCalendars(ctx, params)
	if err != nil {
		return nil, 0, i.dbErr("list shared calendars", err)
	}
	var total int64
	out := make([]Calendar, 0, len(rows))
	for _, r := range rows {
		c := calendarFor(&repository.Calendar{
			Workspace: r.Workspace, ID: r.ID, Kind: r.Kind, Owner: r.Owner, Name: r.Name, Color: r.Color,
			IsDefault: r.IsDefault, Visibility: r.Visibility, MembersCanEdit: r.MembersCanEdit,
			NoOverlap: r.NoOverlap, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Description: r.Description,
		}, actor)
		c.Hidden, c.PrefColor, c.Subscribed = r.PrefHidden, db.ToString(r.PrefColor), r.Subscribed
		out = append(out, c)
		total = r.FullCount
	}
	return out, total, nil
}

// Subscribe adds a calendar the actor may see to their list: a shared
// one, or a member's; their prefs are kept when it is there already. Their
// own calendars are always listed.
func (i *Instance) Subscribe(ctx context.Context, workspace, id types.IDV7, actor Actor) (Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Calendar{}, err
	}
	q := i.db.Write().GetRepository()
	c, err := i.calendar(ctx, q, workspace, id, actor, false)
	if err != nil {
		return Calendar{}, err
	}
	if c.Owner != nil && *c.Owner == actor.User {
		c.Subscribed = true
		return c, nil
	}
	row, err := q.SubscribeCalendar(ctx, &repository.SubscribeCalendarParams{
		Workspace: workspace, Calendar: id, UserID: actor.User,
	})
	if err != nil {
		return Calendar{}, i.dbErr("subscribe to a calendar", err)
	}
	c.Hidden, c.PrefColor, c.Subscribed = row.Hidden, db.ToString(row.Color), true
	return c, nil
}

// MemberCalendars returns the personal calendars of a member, as the
// actor sees them, to add one to their list.
func (i *Instance) MemberCalendars(ctx context.Context, workspace, owner types.IDV7, actor Actor) ([]Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectOwnerCalendars(ctx, &repository.SelectOwnerCalendarsParams{
		Workspace: workspace, Owner: owner,
	})
	if err != nil {
		return nil, i.dbErr("list a member's calendars", err)
	}
	out := make([]Calendar, 0, len(rows))
	for _, r := range rows {
		out = append(out, calendarFor(r, actor))
	}
	return out, nil
}

// Calendar returns a calendar as the actor sees it.
func (i *Instance) Calendar(ctx context.Context, workspace, id types.IDV7, actor Actor) (Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Calendar{}, err
	}
	return i.calendar(ctx, i.db.Read().GetRepository(), workspace, id, actor, false)
}

// CreateCalendar creates a personal calendar of the actor, within
// [MaxCalendars], or a shared one (workspace admins, within
// [MaxSharedCalendars]).
func (i *Instance) CreateCalendar(
	ctx context.Context,
	workspace types.IDV7,
	params CalendarParams,
	actor Actor,
) (Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Calendar{}, err
	}
	insert, lockOn, err := calendarInsert(workspace, params, actor)
	if err != nil {
		return Calendar{}, err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return Calendar{}, err
	}
	defer i.rollback(ctx, o)
	q := o.q

	if err = q.LockCalendarOwner(ctx, lockOn); err != nil {
		return Calendar{}, i.dbErr("lock calendars", err)
	}
	if err = i.checkCalendarLimit(ctx, q, workspace, params.Shared, actor.User); err != nil {
		return Calendar{}, err
	}
	row, err := q.InsertCalendar(ctx, insert)
	if err != nil {
		return Calendar{}, i.dbErr("create a calendar", err)
	}
	if params.Shared {
		if _, err = q.SubscribeCalendar(ctx, &repository.SubscribeCalendarParams{
			Workspace: workspace, Calendar: row.ID, UserID: actor.User,
		}); err != nil {
			return Calendar{}, i.dbErr("subscribe to a calendar", err)
		}
	}
	if err = i.publish(ctx, o.tx, workspace, row.ID, EventCalendarCreated, nil); err != nil {
		return Calendar{}, err
	}
	if err = i.commit(ctx, o); err != nil {
		return Calendar{}, err
	}
	c := calendarFor(row, actor)
	c.Subscribed = true
	return c, nil
}

// UpdateCalendar changes a calendar: its owner, or the workspace admins
// for a shared one (which alone has the edit and overlap options).
func (i *Instance) UpdateCalendar(
	ctx context.Context,
	workspace, id types.IDV7,
	params UpdateCalendarParams,
	actor Actor,
) (Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Calendar{}, err
	}
	update, err := calendarUpdate(workspace, id, params)
	if err != nil {
		return Calendar{}, err
	}

	o, err := i.begin(ctx)
	if err != nil {
		return Calendar{}, err
	}
	defer i.rollback(ctx, o)
	q := o.q

	c, err := i.calendar(ctx, q, workspace, id, actor, true)
	if err != nil {
		return Calendar{}, err
	}
	if !c.CanManage {
		return Calendar{}, ErrForbidden
	}
	if c.Kind != repository.CalendarKindShared && (params.MembersCanEdit != nil || params.NoOverlap != nil) ||
		update.ClearName && !c.Default {
		return Calendar{}, ErrInvalidCalendar
	}
	row, err := q.UpdateCalendar(ctx, update)
	if err != nil {
		return Calendar{}, i.dbErr("update a calendar", err)
	}
	if err = i.publish(ctx, o.tx, workspace, id, EventCalendarUpdated, nil); err != nil {
		return Calendar{}, err
	}
	if err = i.commit(ctx, o); err != nil {
		return Calendar{}, err
	}
	return calendarFor(row, actor), nil
}

// DeleteCalendar deletes a calendar with its events: its owner, or the
// workspace admins for a shared one. A default calendar stays.
func (i *Instance) DeleteCalendar(ctx context.Context, workspace, id types.IDV7, actor Actor) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return err
	}
	defer i.rollback(ctx, o)
	q := o.q

	c, err := i.calendar(ctx, q, workspace, id, actor, true)
	if err != nil {
		return err
	}
	if !c.CanManage {
		return ErrForbidden
	}
	if c.Default {
		return ErrDefaultCalendar
	}
	if _, err = q.DeleteCalendar(ctx, &repository.DeleteCalendarParams{Workspace: workspace, ID: id}); err != nil {
		return i.dbErr("delete a calendar", err)
	}
	if err = i.publish(ctx, o.tx, workspace, id, EventCalendarDeleted, nil); err != nil {
		return err
	}
	return i.commit(ctx, o)
}

// SetPrefs adds a calendar to the actor's list, or changes how they show
// it: hidden, in their own color (empty: the calendar's).
func (i *Instance) SetPrefs(
	ctx context.Context,
	workspace, id types.IDV7,
	hidden bool,
	color string,
	actor Actor,
) (Calendar, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Calendar{}, err
	}
	if err := checkColor(color); err != nil {
		return Calendar{}, err
	}
	q := i.db.Write().GetRepository()
	c, err := i.calendar(ctx, q, workspace, id, actor, false)
	if err != nil {
		return Calendar{}, err
	}
	if err = q.UpsertCalendarPrefs(ctx, &repository.UpsertCalendarPrefsParams{
		Workspace: workspace, Calendar: id, UserID: actor.User, Hidden: hidden, Color: db.NullString(color),
	}); err != nil {
		return Calendar{}, i.dbErr("set calendar prefs", err)
	}
	c.Hidden, c.PrefColor = hidden, color
	return c, nil
}

// RemovePrefs takes a calendar that is not the actor's out of their list:
// it unsubscribes, from a shared calendar too (which stays listed while
// they manage it).
func (i *Instance) RemovePrefs(ctx context.Context, workspace, id types.IDV7, actor Actor) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	if err := i.db.Write().GetRepository().DeleteCalendarPrefs(ctx, &repository.DeleteCalendarPrefsParams{
		Workspace: workspace, Calendar: id, UserID: actor.User,
	}); err != nil {
		return i.dbErr("remove calendar prefs", err)
	}
	return nil
}

// calendar loads a calendar as the actor sees it, locked for a change.
func (i *Instance) calendar(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
	actor Actor,
	lock bool,
) (Calendar, error) {
	var (
		row *repository.Calendar
		err error
	)
	if lock {
		row, err = q.SelectCalendarForUpdate(ctx, &repository.SelectCalendarForUpdateParams{
			Workspace: workspace, ID: id,
		})
	} else {
		row, err = q.SelectCalendar(ctx, &repository.SelectCalendarParams{Workspace: workspace, ID: id})
	}
	if db.IsErrNotFound(err) {
		return Calendar{}, ErrNoSuchCalendar
	}
	if err != nil {
		return Calendar{}, i.dbErr("load a calendar", err)
	}
	return calendarFor(row, actor), nil
}

// checkCalendarLimit refuses a calendar past the limits, under the lock.
func (i *Instance) checkCalendarLimit(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	shared bool,
	user types.IDV7,
) error {
	var (
		n     int64
		err   error
		limit int64 = MaxCalendars
	)
	if shared {
		limit = MaxSharedCalendars
		n, err = q.CountSharedCalendars(ctx, workspace)
	} else {
		n, err = q.CountOwnerCalendars(ctx, &repository.CountOwnerCalendarsParams{Workspace: workspace, Owner: user})
	}
	if err != nil {
		return i.dbErr("count calendars", err)
	}
	if n >= limit {
		return ErrTooManyCalendars
	}
	return nil
}

// calendarInsert checks the params of a new calendar and builds its row,
// with what its limit is locked on: the actor, or the workspace for a
// shared one (workspace admins).
func calendarInsert(
	workspace types.IDV7,
	params CalendarParams,
	actor Actor,
) (*repository.InsertCalendarParams, types.IDV7, error) {
	name, err := checkCalendarName(params.Name)
	if err != nil {
		return nil, types.IDV7{}, err
	}
	if err = checkColor(params.Color); err != nil {
		return nil, types.IDV7{}, err
	}
	description, err := checkDescription(params.Description)
	if err != nil {
		return nil, types.IDV7{}, err
	}
	kind, visibility, owner := repository.CalendarKindPersonal, repository.CalendarVisibilityPrivate, &actor.User
	lockOn := actor.User
	if params.Shared {
		if !actor.WorkspaceAdmin {
			return nil, types.IDV7{}, ErrForbidden
		}
		kind, visibility, owner, lockOn = repository.CalendarKindShared, repository.CalendarVisibilityPublic, nil, workspace
	} else if params.MembersCanEdit || params.NoOverlap {
		return nil, types.IDV7{}, ErrInvalidCalendar
	}
	if params.Visibility != nil {
		if !params.Visibility.Valid() {
			return nil, types.IDV7{}, ErrInvalidCalendar
		}
		visibility = *params.Visibility
	}
	return &repository.InsertCalendarParams{
		Workspace: workspace, Kind: kind, Owner: types.NewNullIDV7FromIDV7(owner), Name: db.FromString(name),
		Color: db.NullString(params.Color), Visibility: visibility,
		MembersCanEdit: params.MembersCanEdit, NoOverlap: params.NoOverlap,
		Description: db.NullString(description),
	}, lockOn, nil
}

// calendarUpdate checks a change of a calendar and builds its query
// params.
func calendarUpdate(workspace, id types.IDV7, params UpdateCalendarParams) (*repository.UpdateCalendarParams, error) {
	update := &repository.UpdateCalendarParams{Workspace: workspace, ID: id}
	if params.Name != nil {
		if strings.TrimSpace(*params.Name) == "" {
			update.ClearName = true
		} else {
			name, err := checkCalendarName(*params.Name)
			if err != nil {
				return nil, err
			}
			update.Name = db.FromString(name)
		}
	}
	if params.Color != nil {
		if err := checkColor(*params.Color); err != nil {
			return nil, err
		}
		update.Color = db.FromString(*params.Color)
	}
	if params.Description != nil {
		description, err := checkDescription(*params.Description)
		if err != nil {
			return nil, err
		}
		update.Description = db.FromString(description)
	}
	if params.Visibility != nil {
		if !params.Visibility.Valid() {
			return nil, ErrInvalidCalendar
		}
		update.Visibility = repository.NullCalendarVisibility{CalendarVisibility: *params.Visibility, Valid: true}
	}
	update.MembersCanEdit = db.FromBoolPTR(params.MembersCanEdit)
	update.NoOverlap = db.FromBoolPTR(params.NoOverlap)
	return update, nil
}

// calendarFor builds a calendar as the actor sees it, with what they may
// do: everything for its owner, or the workspace admins for a shared one;
// the events of a public calendar for others, and only when a private one
// is busy (its name hidden too). Members change a shared calendar's events
// when it lets them.
func calendarFor(r *repository.Calendar, actor Actor) Calendar {
	c := Calendar{
		Workspace:      r.Workspace,
		ID:             r.ID,
		Kind:           r.Kind,
		Owner:          idPTR(r.Owner),
		Name:           db.ToString(r.Name),
		Color:          db.ToString(r.Color),
		Description:    db.ToString(r.Description),
		Default:        r.IsDefault,
		Visibility:     r.Visibility,
		MembersCanEdit: r.MembersCanEdit,
		NoOverlap:      r.NoOverlap,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
		Access:         AccessFull,
	}
	mine := r.Owner.Valid && r.Owner.IDV7 == actor.User
	managed := r.Kind == repository.CalendarKindShared && actor.WorkspaceAdmin
	switch {
	case mine || managed:
		c.CanEdit, c.CanManage = true, true
	case r.Visibility == repository.CalendarVisibilityPrivate:
		c.Access, c.Description = AccessBusy, ""
		if !c.Default {
			c.Name = ""
		}
	}
	if r.Kind == repository.CalendarKindShared && r.MembersCanEdit {
		c.CanEdit = true
	}
	return c
}

// calendarRow is the calendar part of a listed row.
func calendarRow(r *repository.SelectUserCalendarsRow) *repository.Calendar {
	return &repository.Calendar{
		Workspace: r.Workspace, ID: r.ID, Kind: r.Kind, Owner: r.Owner, Name: r.Name, Color: r.Color,
		IsDefault: r.IsDefault, Visibility: r.Visibility, MembersCanEdit: r.MembersCanEdit, NoOverlap: r.NoOverlap,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Description: r.Description,
	}
}

// likeEscaper escapes the wildcards of a LIKE pattern (ESCAPE '\').
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// checkDescription trims a calendar description and checks its length;
// empty is none.
func checkDescription(description string) (string, error) {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > MaxCalendarDescriptionLength {
		return "", ErrInvalidCalendar
	}
	return description, nil
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// checkCalendarName trims a calendar name and checks its length.
func checkCalendarName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxCalendarNameLength {
		return "", ErrInvalidCalendar
	}
	return name, nil
}

// checkColor checks a "#rrggbb" color; empty is none.
func checkColor(color string) error {
	if color != "" && !colorPattern.MatchString(color) {
		return ErrInvalidCalendar
	}
	return nil
}

func idPTR(id types.NullIDV7) *types.IDV7 {
	if !id.Valid {
		return nil
	}
	return new(id.IDV7)
}
