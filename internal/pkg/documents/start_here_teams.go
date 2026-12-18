package documents

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// StartHereTeam is a group or a project whose members read pages first:
// build it with [GroupStartHere] or [ProjectStartHere].
type StartHereTeam struct {
	group   types.NullIDV7
	project types.NullIDV7
}

// GroupStartHere is the list of pages of a group.
func GroupStartHere(group types.IDV7) StartHereTeam {
	return StartHereTeam{group: types.NewNullIDV7FromIDV7(&group)}
}

// ProjectStartHere is the list of pages of a project.
func ProjectStartHere(project types.IDV7) StartHereTeam {
	return StartHereTeam{project: types.NewNullIDV7FromIDV7(&project)}
}

// PinTeamStartHere pins a page of a workspace last in the list of a group
// or a project of that workspace (the caller checks it is); a page pinned
// already stays where it is. ErrNoSuchDocument for a page of another
// workspace or trashed, ErrNotPage for a description or a comment,
// ErrTooManyStartHere past [MaxStartHere].
func (i *Instance) PinTeamStartHere(
	ctx context.Context,
	workspace types.IDV7,
	team StartHereTeam,
	document, actor types.IDV7,
) error {
	q := i.db.Write().GetRepository()
	row, err := q.SelectDocumentByID(ctx, document)
	if db.IsErrNotFound(err) {
		return ErrNoSuchDocument
	}
	if err != nil {
		i.logger.Warn("failed to read a page to pin", zap.Error(err))
		return db.Error(err)
	}
	d := documentFromDB(row)
	if d.Workspace != workspace || d.TrashedAt != nil {
		return ErrNoSuchDocument
	}
	if !d.IsPage() {
		return ErrNotPage
	}
	pinned, err := q.PinTeamStartHere(ctx, &repository.PinTeamStartHereParams{
		Team: team.id(), Document: document, Workspace: workspace, GroupID: team.group, ProjectID: team.project,
		PinnedBy: types.NewNullIDV7FromIDV7(&actor), Max: MaxStartHere,
	})
	if err != nil {
		i.logger.Warn("failed to pin a page for a team", zap.Error(err))
		return db.Error(err)
	}
	if !pinned.Bool {
		return ErrTooManyStartHere
	}
	return nil
}

// UnpinTeamStartHere unpins a page of the list of a group or a project;
// nothing when it is not pinned.
func (i *Instance) UnpinTeamStartHere(ctx context.Context, team StartHereTeam, document types.IDV7) error {
	if err := i.db.Write().GetRepository().UnpinTeamStartHere(ctx, &repository.UnpinTeamStartHereParams{
		Team: team.id(), Document: document,
	}); err != nil {
		i.logger.Warn("failed to unpin a page for a team", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// OrderTeamStartHere orders the pages pinned for a group or a project, as
// [Instance.OrderStartHere] does.
func (i *Instance) OrderTeamStartHere(ctx context.Context, team StartHereTeam, documents []types.IDV7) error {
	q := i.db.Write().GetRepository()
	pinned, err := q.SelectTeamStartHereIDs(ctx, team.id())
	if err != nil {
		i.logger.Warn("failed to list the pages pinned for a team", zap.Error(err))
		return db.Error(err)
	}
	order, err := startHereOrder(pinned, documents)
	if err != nil {
		return err
	}
	if err = q.SetTeamStartHereOrder(ctx, &repository.SetTeamStartHereOrderParams{
		Team: team.id(), Documents: order,
	}); err != nil {
		i.logger.Warn("failed to order the pages pinned for a team", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// TeamStartHere lists the pages pinned for a group or a project of a
// workspace that the viewer can open, not trashed, by position, with their
// labels.
func (i *Instance) TeamStartHere(
	ctx context.Context,
	workspace types.IDV7,
	team StartHereTeam,
	viewer Viewer,
) ([]StartHerePage, error) {
	filter, err := i.PageFilter(ctx, workspace, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectTeamStartHere(ctx, &repository.SelectTeamStartHereParams{
		Team: team.id(), Workspace: workspace, Viewer: filter.Viewer, AllVisible: filter.AllVisible,
		VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to list the pages pinned for a team", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.startHerePages(ctx, rows)
}

// TeamStartHereAll lists every page pinned for a group or a project,
// trashed or not, by position, with their labels, for those who manage the
// list.
func (i *Instance) TeamStartHereAll(ctx context.Context, team StartHereTeam) ([]StartHerePage, error) {
	rows, err := i.db.Read().GetRepository().SelectTeamStartHereAll(ctx, team.id())
	if err != nil {
		i.logger.Warn("failed to list every page pinned for a team", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.startHerePages(ctx, rows)
}

// id is the identifier of the group or the project.
func (t StartHereTeam) id() types.IDV7 {
	if t.group.Valid {
		return t.group.IDV7
	}
	return t.project.IDV7
}
