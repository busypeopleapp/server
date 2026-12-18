package home

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/projects"
	workspacesPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Projects counts the caller's due tasks, and their projects' figures.
type Projects interface {
	Pulse(
		ctx context.Context,
		workspace, user types.IDV7,
		weekStart, weekEnd time.Time,
		maxProjects int,
		tx ...pgx.Tx,
	) (projects.PulseFigures, error)
	MyDueTasks(
		ctx context.Context,
		workspace, user types.IDV7,
		today, tomorrow time.Time,
		tx ...pgx.Tx,
	) (projects.DueTasks, error)
}

// Calendars counts the caller's unanswered invitations, and their week.
type Calendars interface {
	Stats(
		ctx context.Context,
		workspace types.IDV7,
		period calendars.Period,
		start time.Time,
		timeZone string,
		actor calendars.Actor,
	) (calendars.PeriodStats, error)
	PendingInvitations(ctx context.Context, workspace, user types.IDV7, now time.Time) (int64, error)
}

// Chats counts the caller's unread mentions.
type Chats interface {
	UnreadMentions(ctx context.Context, workspace, user types.IDV7) (int64, error)
}

// Documents counts the caller's reviews and reminders, and the pages in
// review.
type Documents interface {
	Counts(
		ctx context.Context,
		workspace types.IDV7,
		viewer documents.Viewer,
		today time.Time,
	) (documents.Counts, error)
}

// Notifications counts the caller's unread notifications.
type Notifications interface {
	UnreadCount(ctx context.Context, workspace, user types.IDV7) (int64, error)
}

// WorkHours gives the caller's time zone.
type WorkHours interface {
	Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error)
}

// Workspaces gives the caller's team.
type Workspaces interface {
	Team(ctx context.Context, workspace, user types.IDV7) (workspacesPkg.Team, error)
}
