package calendars

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// Feed is a member's secret .ics feed of a calendar or of a project's
// calendar. Its token is shown only when it is made.
type Feed struct {
	Workspace  types.IDV7
	ID         types.IDV7
	User       types.IDV7
	Calendar   *types.IDV7
	Project    *types.IDV7
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// FeedTarget is what a feed exports: a calendar, or a project's calendar;
// exactly one of them.
type FeedTarget struct {
	Calendar *types.IDV7
	Project  *types.IDV7
}

// ErrNoSuchFeed is returned for a feed that does not exist, and for any
// fetch of a feed that cannot be served: unknown token, calendars
// disabled, sync off or not in the workspace's plan, access lost.
var ErrNoSuchFeed = errors.New("no such feed")

// What a feed holds: the events from a year ago, for five years.
const (
	feedPast   = 366 * 24 * time.Hour
	feedFuture = 5 * 366 * 24 * time.Hour
	// feedTokenBytes is the randomness of a feed token.
	feedTokenBytes = 32
)

// CreateFeed makes the actor's feed of a calendar they may export, or
// replaces its token, which it returns with the feed: only its owner
// exports a personal calendar, anyone who reads its events a shared one,
// anyone who reads the project a project calendar. [ErrNotInPlan] or
// [ErrSyncDisabled] without calendar sync ([WorkspaceSync]).
func (i *Instance) CreateFeed(
	ctx context.Context,
	workspace types.IDV7,
	target FeedTarget,
	actor Actor,
) (Feed, string, error) {
	if err := i.requireSync(ctx, workspace); err != nil {
		return Feed{}, "", err
	}
	if _, err := i.exported(ctx, i.db.Read().GetRepository(), workspace, target, actor); err != nil {
		return Feed{}, "", err
	}
	token, hash, err := newFeedToken()
	if err != nil {
		return Feed{}, "", err
	}
	q := i.db.Write().GetRepository()
	var row *repository.CalendarsFeed
	if target.Calendar != nil {
		row, err = q.UpsertCalendarFeed(ctx, &repository.UpsertCalendarFeedParams{
			Workspace: workspace, UserID: actor.User, Calendar: *target.Calendar, TokenHash: hash,
		})
	} else {
		row, err = q.UpsertProjectFeed(ctx, &repository.UpsertProjectFeedParams{
			Workspace: workspace, UserID: actor.User, Project: *target.Project, TokenHash: hash,
		})
	}
	if err != nil {
		return Feed{}, "", i.dbErr("save a feed", err)
	}
	return feedFromDB(row), token, nil
}

// Feed returns the actor's feed of a calendar, [ErrNoSuchFeed] when they
// have none.
func (i *Instance) Feed(ctx context.Context, workspace types.IDV7, target FeedTarget, actor Actor) (Feed, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Feed{}, err
	}
	q := i.db.Read().GetRepository()
	if _, err := i.exported(ctx, q, workspace, target, actor); err != nil {
		return Feed{}, err
	}
	var (
		row *repository.CalendarsFeed
		err error
	)
	if target.Calendar != nil {
		row, err = q.SelectCalendarFeed(ctx, &repository.SelectCalendarFeedParams{
			Workspace: workspace, UserID: actor.User, Calendar: *target.Calendar,
		})
	} else {
		row, err = q.SelectProjectFeed(ctx, &repository.SelectProjectFeedParams{
			Workspace: workspace, UserID: actor.User, Project: *target.Project,
		})
	}
	if db.IsErrNotFound(err) {
		return Feed{}, ErrNoSuchFeed
	}
	if err != nil {
		return Feed{}, i.dbErr("load a feed", err)
	}
	return feedFromDB(row), nil
}

// DeleteFeed revokes the actor's feed of a calendar: its URL stops
// working.
func (i *Instance) DeleteFeed(ctx context.Context, workspace types.IDV7, target FeedTarget, actor Actor) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	if (target.Calendar == nil) == (target.Project == nil) {
		return ErrNoSuchFeed
	}
	q := i.db.Write().GetRepository()
	var (
		n   int64
		err error
	)
	if target.Calendar != nil {
		n, err = q.DeleteCalendarFeed(ctx, &repository.DeleteCalendarFeedParams{
			Workspace: workspace, UserID: actor.User, Calendar: *target.Calendar,
		})
	} else {
		n, err = q.DeleteProjectFeed(ctx, &repository.DeleteProjectFeedParams{
			Workspace: workspace, UserID: actor.User, Project: *target.Project,
		})
	}
	if err != nil {
		return i.dbErr("delete a feed", err)
	}
	if n == 0 {
		return ErrNoSuchFeed
	}
	return nil
}

// FeedContent is the iCalendar (RFC 5545) document of the feed of a token,
// read as its member would read the calendar now: [ErrNoSuchFeed] for an
// unknown token, or when the workspace turned calendars or their sync off,
// or its plan does not include their sync (the feed is kept, and served
// again once sync is back), or the member left it or lost access.
func (i *Instance) FeedContent(ctx context.Context, token string) ([]byte, error) {
	content, err := i.feedContent(ctx, token)
	switch {
	case err == nil:
		FeedsFetchesTotal.Inc("served")
	case errors.Is(err, ErrNoSuchFeed):
		FeedsFetchesTotal.Inc("not_found")
	default:
		FeedsFetchesTotal.Inc("error")
	}
	return content, err
}

func (i *Instance) feedContent(ctx context.Context, token string) ([]byte, error) {
	q := i.db.Read().GetRepository()
	row, err := q.SelectFeedByToken(ctx, hashFeedToken(token))
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchFeed
	}
	if err != nil {
		return nil, i.dbErr("load a feed", err)
	}
	if err = i.requireServed(ctx, row.Workspace); err != nil {
		return nil, notServed(err)
	}
	member, err := i.workspaces.IsMember(ctx, row.Workspace, row.User)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrNoSuchFeed
	}
	admin, err := i.workspaces.IsAdmin(ctx, row.Workspace, row.User)
	if err != nil {
		return nil, err
	}
	actor := Actor{User: row.User, WorkspaceAdmin: admin}
	x, err := i.exported(ctx, q, row.Workspace, FeedTarget{
		Calendar: idPTR(row.Calendar), Project: idPTR(row.Project),
	}, actor)
	if err != nil {
		return nil, notServed(err)
	}
	u, err := i.users.Get(ctx, row.User)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	w, err := i.document(ctx, q, x, u.Locale(), start)
	if err != nil {
		return nil, err
	}
	if err = i.db.Write().GetRepository().TouchFeed(ctx, &repository.TouchFeedParams{
		Workspace: row.Workspace, ID: row.ID,
	}); err != nil {
		i.logger.Warn("failed to record a feed fetch", zap.Error(err))
	}
	content, err := w.encode()
	FeedsBuildDurationSeconds.Since(start)
	return content, err
}

// export is what a feed exports, as its member reads it.
type export struct {
	calendar Calendar
	project  projects.Project
}

// exported checks the actor may export a feed's calendar, and loads it.
func (i *Instance) exported(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	target FeedTarget,
	actor Actor,
) (export, error) {
	switch {
	case (target.Calendar == nil) == (target.Project == nil):
		return export{}, ErrNoSuchFeed
	case target.Project != nil:
		p, err := i.readableProject(ctx, workspace, *target.Project, actor)
		if err != nil {
			return export{}, err
		}
		return export{project: p}, nil
	}
	c, err := i.calendar(ctx, q, workspace, *target.Calendar, actor, false)
	if err != nil {
		return export{}, err
	}
	if c.Access != AccessFull ||
		c.Kind == repository.CalendarKindPersonal && (c.Owner == nil || *c.Owner != actor.User) {
		return export{}, ErrForbidden
	}
	return export{calendar: c}, nil
}

// notServed makes the reasons a feed cannot be served [ErrNoSuchFeed].
func notServed(err error) error {
	for _, e := range []error{ErrDisabled, ErrNotInPlan, ErrSyncDisabled, ErrNoSuchCalendar, ErrNoSuchProject, ErrForbidden} {
		if errors.Is(err, e) {
			return ErrNoSuchFeed
		}
	}
	return err
}

// newFeedToken makes a feed token and the hash kept of it.
func newFeedToken() (string, []byte, error) {
	b := make([]byte, feedTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	return token, hashFeedToken(token), nil
}

func hashFeedToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func feedFromDB(r *repository.CalendarsFeed) Feed {
	return Feed{
		Workspace: r.Workspace, ID: r.ID, User: r.User, Calendar: idPTR(r.Calendar), Project: idPTR(r.Project),
		CreatedAt: r.CreatedAt, LastUsedAt: db.ToTimePTR(r.LastUsedAt),
	}
}
