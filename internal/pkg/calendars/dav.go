package calendars

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrDavUnauthorized is returned for CalDAV credentials that do not
	// sign in: an unknown app password, an email that is not its member's,
	// a member who left, or a workspace without calendars or their sync.
	ErrDavUnauthorized = errors.New("unauthorized")
	// ErrInvalidSyncToken is returned for a sync token the server does not
	// know (anymore): the client syncs the collection again in full.
	ErrInvalidSyncToken = errors.New("invalid sync token")
)

// DavProjectPrefix starts the name of a project's collection.
const DavProjectPrefix = "project-"

// DavAccount is who a CalDAV request is read as: a member of a workspace,
// signed in with one of their app passwords.
type DavAccount struct {
	Workspace      types.IDV7
	User           types.IDV7
	Email          string
	WorkspaceAdmin bool
	// Locale is the member's language, for the names of default
	// calendars and busy slots.
	Locale i18n.Locale
}

// DavCollection is a calendar of a CalDAV account: a personal or shared
// calendar (named by its id) or a project's (DavProjectPrefix and its id).
type DavCollection struct {
	Name        string
	DisplayName string
	Color       string
}

// DavObject is a calendar object: an event or series with its changed
// occurrences, one iCalendar document named after its UID.
type DavObject struct {
	Name string
	// ETag changes with the object's content, quotes left out.
	ETag string
	Data []byte
}

// DavSnapshot is what a collection holds now, as its account reads it,
// with the sync token of that state.
type DavSnapshot struct {
	Collection DavCollection
	// Token is the collection's sync token (a URI), and CTag its short
	// form (getctag).
	Token   string
	CTag    string
	Objects []DavObject
}

// DavSignIn signs a CalDAV client in with an app password and its
// member's email (any case), [ErrDavUnauthorized] otherwise.
func (i *Instance) DavSignIn(ctx context.Context, username, password string) (DavAccount, error) {
	if password == "" {
		return DavAccount{}, ErrDavUnauthorized
	}
	row, err := i.db.Read().GetRepository().SelectAppPasswordByToken(ctx, hashFeedToken(password))
	if db.IsErrNotFound(err) {
		return DavAccount{}, ErrDavUnauthorized
	}
	if err != nil {
		return DavAccount{}, i.dbErr("load an app password", err)
	}
	if err = i.requireServed(ctx, row.Workspace); errors.Is(err, ErrDisabled) || errors.Is(err, ErrNotInPlan) ||
		errors.Is(err, ErrSyncDisabled) {
		return DavAccount{}, ErrDavUnauthorized
	} else if err != nil {
		return DavAccount{}, err
	}
	member, err := i.workspaces.IsMember(ctx, row.Workspace, row.User)
	if err != nil {
		return DavAccount{}, err
	}
	if !member {
		return DavAccount{}, ErrDavUnauthorized
	}
	u, err := i.users.Get(ctx, row.User)
	if err != nil {
		return DavAccount{}, err
	}
	if !u.Active() || !strings.EqualFold(u.Email(), strings.TrimSpace(username)) {
		return DavAccount{}, ErrDavUnauthorized
	}
	admin, err := i.workspaces.IsAdmin(ctx, row.Workspace, row.User)
	if err != nil {
		return DavAccount{}, err
	}
	if err = i.db.Write().GetRepository().TouchAppPassword(ctx, &repository.TouchAppPasswordParams{
		Workspace: row.Workspace, ID: row.ID,
	}); err != nil {
		i.logger.Warn("failed to record an app password use", zap.Error(err))
	}
	return DavAccount{
		Workspace: row.Workspace, User: row.User, Email: u.Email(), WorkspaceAdmin: admin, Locale: u.Locale(),
	}, nil
}

// DavCollections lists the calendars of a CalDAV account: the member's
// personal calendars (their default one made if needed), the shared ones
// in their list (subscribed or managed) they read in full, and their
// projects'.
func (i *Instance) DavCollections(ctx context.Context, acc DavAccount) ([]DavCollection, error) {
	calendars, err := i.Calendars(ctx, acc.Workspace, acc.actor())
	if err != nil {
		return nil, err
	}
	var out []DavCollection
	for _, c := range calendars {
		mine := c.Kind == repository.CalendarKindPersonal && c.Owner != nil && *c.Owner == acc.User
		shared := c.Kind == repository.CalendarKindShared && c.Access == AccessFull
		if mine || shared {
			out = append(out, calendarCollection(c, acc.Locale))
		}
	}
	projects, err := i.projects.GetUserProjectsInWorkspace(ctx, acc.User, acc.Workspace)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		out = append(out, DavCollection{Name: DavProjectPrefix + p.ID().String(), DisplayName: p.Name()})
	}
	return out, nil
}

// DavSnapshot reads a collection of a CalDAV account now, and keeps the
// state of its sync token: [ErrNoSuchCalendar] for a collection the
// account cannot read.
func (i *Instance) DavSnapshot(ctx context.Context, acc DavAccount, name string) (DavSnapshot, error) {
	target, ok := davTarget(name)
	if !ok {
		return DavSnapshot{}, ErrNoSuchCalendar
	}
	if err := i.requireEnabled(ctx, acc.Workspace); err != nil {
		return DavSnapshot{}, err
	}
	q := i.db.Read().GetRepository()
	x, err := i.exported(ctx, q, acc.Workspace, target, acc.actor())
	if errors.Is(notServed(err), ErrNoSuchFeed) {
		return DavSnapshot{}, ErrNoSuchCalendar
	}
	if err != nil {
		return DavSnapshot{}, err
	}
	w, err := i.document(ctx, q, x, acc.Locale, time.Now())
	if err != nil {
		return DavSnapshot{}, err
	}
	objects, err := davObjects(w.cal)
	if err != nil {
		return DavSnapshot{}, err
	}
	s := DavSnapshot{Objects: objects}
	s.CTag = davCTag(objects)
	s.Token = "urn:busypeople:sync:" + s.CTag
	if x.project != nil {
		s.Collection = DavCollection{Name: name, DisplayName: x.project.Name()}
	} else {
		s.Collection = calendarCollection(x.calendar, acc.Locale)
	}
	names, etags := make([]string, len(objects)), make([]string, len(objects))
	for k, o := range objects {
		names[k], etags[k] = o.Name, o.ETag
	}
	if err = i.db.Write().GetRepository().UpsertSyncState(ctx, &repository.UpsertSyncStateParams{
		Workspace: acc.Workspace, UserID: acc.User, Collection: name, Token: s.Token, Names: names, Etags: etags,
	}); err != nil {
		return DavSnapshot{}, i.dbErr("keep a sync state", err)
	}
	return s, nil
}

// DavChanges are the objects of a snapshot changed or added since the
// state of an earlier sync token of the collection, and the names of
// those gone: [ErrInvalidSyncToken] for a token the server does not
// know.
func (i *Instance) DavChanges(
	ctx context.Context,
	acc DavAccount,
	s DavSnapshot,
	since string,
) ([]DavObject, []string, error) {
	row, err := i.db.Read().GetRepository().SelectSyncState(ctx, &repository.SelectSyncStateParams{
		Workspace: acc.Workspace, UserID: acc.User, Collection: s.Collection.Name, Token: since,
	})
	if db.IsErrNotFound(err) {
		return nil, nil, ErrInvalidSyncToken
	}
	if err != nil {
		return nil, nil, i.dbErr("load a sync state", err)
	}
	before := make(map[string]string, len(row.Names))
	for k, name := range row.Names {
		if k < len(row.Etags) {
			before[name] = row.Etags[k]
		}
	}
	var updated []DavObject
	for _, o := range s.Objects {
		if etag, ok := before[o.Name]; !ok || etag != o.ETag {
			updated = append(updated, o)
		}
		delete(before, o.Name)
	}
	deleted := make([]string, 0, len(before))
	for name := range before {
		deleted = append(deleted, name)
	}
	slices.Sort(deleted)
	return updated, deleted, nil
}

// actor is who an account reads as.
func (acc DavAccount) actor() Actor {
	return Actor{User: acc.User, WorkspaceAdmin: acc.WorkspaceAdmin}
}

// document writes what an export holds now, read as its member.
func (i *Instance) document(
	ctx context.Context,
	q repository.Querier,
	x export,
	loc i18n.Locale,
	now time.Time,
) (*feedWriter, error) {
	w := newFeedWriter(loc, now)
	var err error
	if x.project != nil {
		err = i.writeProjectFeed(ctx, w, x.project)
	} else {
		err = i.writeCalendarFeed(ctx, q, w, x.calendar)
	}
	return w, err
}

// calendarCollection describes a calendar as a collection; a default
// calendar never renamed is named "Default" in the member's language.
func calendarCollection(c Calendar, loc i18n.Locale) DavCollection {
	name := c.Name
	if name == "" && c.Default {
		name = loc.Get("Default")
	}
	return DavCollection{Name: c.ID.String(), DisplayName: name, Color: c.Color}
}

// davTarget reads what a collection name exports.
func davTarget(name string) (FeedTarget, bool) {
	project, isProject := strings.CutPrefix(name, DavProjectPrefix)
	id, err := types.NewIDV7(project)
	if !isProject {
		id, err = types.NewIDV7(name)
	}
	if err != nil {
		return FeedTarget{}, false
	}
	if isProject {
		return FeedTarget{Project: &id}, true
	}
	return FeedTarget{Calendar: &id}, true
}

// davObjects splits a document into its calendar objects: the events
// sharing a UID (a series and its changed occurrences) go together, named
// after it.
func davObjects(cal *ical.Calendar) ([]DavObject, error) {
	var uids []string
	groups := map[string][]*ical.Component{}
	for _, c := range cal.Children {
		if c.Name != ical.CompEvent {
			continue
		}
		uid := c.Props.Get(ical.PropUID).Value
		if _, ok := groups[uid]; !ok {
			uids = append(uids, uid)
		}
		groups[uid] = append(groups[uid], c)
	}
	out := make([]DavObject, 0, len(uids))
	for _, uid := range uids {
		doc := ical.NewCalendar()
		doc.Props.SetText(ical.PropVersion, "2.0")
		doc.Props.SetText(ical.PropProductID, feedProductID)
		doc.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
		doc.Children = groups[uid]
		var buf bytes.Buffer
		if err := ical.NewEncoder(&buf).Encode(doc); err != nil {
			return nil, fmt.Errorf("failed to write a calendar object: %w", err)
		}
		data := fold(buf.Bytes())
		out = append(out, DavObject{Name: url.PathEscape(uid) + ".ics", ETag: davETag(data), Data: data})
	}
	return out, nil
}

// davETag is the hash of an object's content but its DTSTAMP, which some
// objects (project items) take from the time they are read.
func davETag(data []byte) string {
	h := sha256.New()
	for line := range bytes.SplitSeq(data, []byte("\r\n")) {
		if !bytes.HasPrefix(line, []byte(ical.PropDateTimeStamp+":")) {
			h.Write(line)
			h.Write([]byte("\n"))
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// davCTag is the hash of a collection's objects and their etags.
func davCTag(objects []DavObject) string {
	sorted := slices.SortedFunc(
		slices.Values(objects),
		func(a, b DavObject) int { return strings.Compare(a.Name, b.Name) },
	)
	h := sha256.New()
	for _, o := range sorted {
		h.Write([]byte(o.Name + " " + o.ETag + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}
