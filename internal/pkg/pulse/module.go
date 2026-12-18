// Package pulse reads what changed in a workspace, for its Pulse page:
// tasks, sprints and milestones of the viewer's projects, pages, members.
// See README.md.
package pulse

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for Pulse.
var Module = fx.Module("pulse",
	fx.Provide(fx.Annotate(New, fx.From(new(*documents.Instance), new(*workspacesettings.Instance)))),
)

// EventType is what happened.
type EventType string

const (
	// TaskCreated is a top-level task created.
	TaskCreated EventType = "task.created"
	// TaskCompleted is a top-level task completed.
	TaskCompleted EventType = "task.completed"
	// TaskClosed is a top-level task closed: done without being
	// completed.
	TaskClosed EventType = "task.closed"
	// TaskReopened is a top-level task reopened (completed or closed).
	TaskReopened EventType = "task.reopened"
	// SprintStarted is a sprint started (the previous one closed).
	SprintStarted EventType = "sprint.started"
	// SprintClosed is a sprint closed.
	SprintClosed EventType = "sprint.closed"
	// MilestoneCompleted is a milestone completed.
	MilestoneCompleted EventType = "milestone.completed"
	// PageCreated is a page created.
	PageCreated EventType = "page.created"
	// PagePublished is a page approved, by a member or a guest.
	PagePublished EventType = "page.published"
	// MemberJoined is a member who joined the workspace.
	MemberJoined EventType = "member.joined"
)

// TargetKind is what an event is about.
type TargetKind string

const (
	// TargetTask is a task.
	TargetTask TargetKind = "task"
	// TargetSprint is a sprint of a project.
	TargetSprint TargetKind = "sprint"
	// TargetMilestone is a milestone.
	TargetMilestone TargetKind = "milestone"
	// TargetDocument is a page.
	TargetDocument TargetKind = "document"
	// TargetMember is a member of the workspace.
	TargetMember TargetKind = "member"
)

// Project names the project of an event.
type Project struct {
	ID   types.IDV7
	Name string
	Slug string
}

// Target is what an event is about.
type Target struct {
	Kind TargetKind
	// ID is the task, milestone, page or member; nil for a sprint.
	ID   *types.IDV7
	Name string
	// Number is a task's or a sprint's; 0 for others.
	Number int64
}

// Guest is someone from outside the workspace, invited by email.
type Guest struct {
	ID   types.IDV7
	Name string
}

// Event is something that changed in a workspace.
type Event struct {
	ID   types.IDV7
	Type EventType
	// Actor is who did it; nil when unknown (a page imported), or for a
	// guest.
	Actor *types.IDV7
	// Guest did it, from outside the workspace; nil for anyone else.
	Guest *Guest
	At    time.Time
	// Project is the event's project; nil outside projects.
	Project *Project
	Target  Target
}

// FeedParams are what [Instance.Feed] lists.
type FeedParams struct {
	Workspace types.IDV7
	Viewer    documents.Viewer
	// Since keeps the events after it, when set.
	Since  *time.Time
	Limit  int32
	Offset int32
}

// FeedCacheTTL is how long a viewer's page of the feed is kept: Pulse is
// read often, and may lag that much.
const FeedCacheTTL = 30 * time.Second

// Instance reads the Pulse of workspaces.
type Instance struct {
	documents Documents
	settings  WorkspaceSettings
	db        db.Handler
	store     cachestore.Storer
	logger    *zap.Logger
}

// New creates Pulse. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	d Documents,
	ws WorkspaceSettings,
	handler db.Handler,
	store cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		documents: d,
		settings:  ws,
		db:        handler,
		store:     store,
		logger:    log.ComponentLogger(logger, "pulse"),
	}
}

// Feed lists the latest events of a workspace the viewer may see, newest
// first, with their total: tasks created, completed and reopened, sprints
// started and closed, milestones completed, in the projects they are a
// member of; pages created and published (approved) they can open,
// not trashed; members who joined. One query besides the viewer's access
// to pages, each page of each viewer cached for [FeedCacheTTL].
func (i *Instance) Feed(ctx context.Context, params FeedParams) ([]Event, int64, error) {
	var page feedPage
	if err := i.store.Once(ctx, feedKey(params), &page, FeedCacheTTL, func(ctx context.Context) (any, error) {
		events, total, err := i.feed(ctx, params)
		return feedPage{Events: events, Total: total}, err
	}); err != nil {
		return nil, 0, err
	}
	if page.Events == nil {
		page.Events = []Event{}
	}
	return page.Events, page.Total, nil
}

// feedPage is a page of the feed, as cached.
type feedPage struct {
	Events []Event `json:"events"`
	Total  int64   `json:"total"`
}

// feedKey is the cache key of a page of a viewer's feed.
func feedKey(p FeedParams) string {
	since := ""
	if p.Since != nil {
		since = strconv.FormatInt(p.Since.UnixMicro(), 10)
	}
	return fmt.Sprintf("pulse:feed:%s:%s:%t:%s:%d:%d", p.Workspace, p.Viewer.User, p.Viewer.Admin, since,
		p.Limit, p.Offset)
}

// feed reads a page of the feed.
func (i *Instance) feed(ctx context.Context, params FeedParams) ([]Event, int64, error) {
	filter, err := i.documents.PageFilter(ctx, params.Workspace, params.Viewer)
	if err != nil {
		return nil, 0, err
	}
	nicknames, err := i.settings.Bool(ctx, params.Workspace, workspacesettings.UseNicknames)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read whether the workspace uses nicknames: %w", err)
	}
	rows, err := i.db.Read().GetRepository().SelectWorkspaceActivity(ctx, &repository.SelectWorkspaceActivityParams{
		Workspace: params.Workspace, Viewer: params.Viewer.User, Since: db.FromTimePTR(params.Since),
		AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats, Limit: params.Limit, Offset: params.Offset, UseNicknames: nicknames,
	})
	if err != nil {
		i.logger.Warn("failed to read the workspace activity", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Event, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.FullCount
		out = append(out, eventFromRow(r))
	}
	return out, total, nil
}

// eventFromRow reads an activity row, its empty columns as missing.
func eventFromRow(r *repository.SelectWorkspaceActivityRow) Event {
	e := Event{
		ID:    r.ID,
		Type:  EventType(r.Type),
		Actor: idOf(r.Actor),
		At:    r.At,
		Target: Target{
			Kind:   TargetKind(r.TargetKind),
			ID:     idOf(r.TargetID),
			Name:   r.TargetName,
			Number: r.TargetNumber,
		},
	}
	if guest := idOf(r.GuestID); guest != nil {
		e.Guest = &Guest{ID: *guest, Name: r.GuestName}
	}
	if project := idOf(r.ProjectID); project != nil {
		e.Project = &Project{ID: *project, Name: r.ProjectName, Slug: r.ProjectSlug}
	}
	return e
}

// idOf parses an identifier; nil for an empty or invalid one.
func idOf(raw string) *types.IDV7 {
	if raw == "" {
		return nil
	}
	id, err := types.NewIDV7(raw)
	if err != nil {
		return nil
	}
	return &id
}
