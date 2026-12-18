package documents

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Counts are what a viewer has waiting among the pages they see: the
// pages they review whose review date has come, the pages in review, and
// their overdue reminders.
type Counts struct {
	ReviewsDue       int64
	InReview         int64
	RemindersOverdue int64
}

// Counts counts what a viewer has waiting in a workspace: the pages, not
// trashed, they see and review whose review date is on or before `today`
// (their local date), the pages in review they see, and their overdue
// reminders as [Instance.CountReminders] counts them. Their access is
// resolved once for all.
func (i *Instance) Counts(ctx context.Context, workspace types.IDV7, viewer Viewer, today time.Time) (Counts, error) {
	filter := &repository.SelectDocumentsParams{Workspace: workspace}
	if err := i.newAccess(workspace, viewer).listFilter(ctx, filter); err != nil {
		return Counts{}, err
	}
	q := i.db.Read().GetRepository()
	reviews, err := q.CountVisibleReviews(ctx, &repository.CountVisibleReviewsParams{
		Workspace: workspace, Viewer: viewer.User, Today: db.FromDate(today),
		AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to count reviews", zap.Error(err))
		return Counts{}, db.Error(err)
	}
	zone, err := i.workspaceZone(ctx, workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return Counts{}, err
	}
	rows, err := q.SelectUserReminders(ctx, &repository.SelectUserRemindersParams{
		Workspace: workspace, Viewer: viewer.User, State: string(ReminderOverdue), WorkspaceZone: zone.String(),
		Limit: 1, AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders,
		ViewerGroups: filter.ViewerGroups, ViewerProjects: filter.ViewerProjects,
		ViewerAdminProjects: filter.ViewerAdminProjects, ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to count reminders", zap.Error(err))
		return Counts{}, db.Error(err)
	}
	out := Counts{ReviewsDue: reviews.ReviewsDue, InReview: reviews.InReview}
	if len(rows) > 0 {
		out.RemindersOverdue = rows[0].FullCount
	}
	return out, nil
}
