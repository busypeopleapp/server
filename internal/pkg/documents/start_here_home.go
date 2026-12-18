package documents

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// MaxHomeStartHere caps the pages of [Instance.HomeStartHere].
const MaxHomeStartHere = 100

// StartHereSourceKind is the kind of list a page to read first comes from.
type StartHereSourceKind string

const (
	// StartHereFromWorkspace is the workspace's list, for everyone.
	StartHereFromWorkspace StartHereSourceKind = "workspace"
	// StartHereFromGroup is a group's list, for its members.
	StartHereFromGroup StartHereSourceKind = "group"
	// StartHereFromProject is a project's list, for its members.
	StartHereFromProject StartHereSourceKind = "project"
)

// StartHereSource is a list a page to read first comes from.
type StartHereSource struct {
	Kind StartHereSourceKind
	// ID, Name and, for a project, Slug are those of the group or the
	// project; empty for the workspace.
	ID   types.IDV7
	Name string
	Slug string
}

// HomeStartHerePage is a page the viewer reads first, with the lists it
// comes from.
type HomeStartHerePage struct {
	StartHerePage

	From []StartHereSource
}

// HomeStartHere lists what the viewer reads first: the workspace's pages,
// then those of each group the viewer is in (by name), then those of each
// of their projects not archived (by name), each list in its own order. A
// page in several lists comes once, at its first place, with every list.
// Only pages the viewer can open, not trashed; at most [MaxHomeStartHere].
func (i *Instance) HomeStartHere(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
) ([]HomeStartHerePage, error) {
	filter, err := i.PageFilter(ctx, workspace, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectHomeStartHere(ctx, &repository.SelectHomeStartHereParams{
		Workspace: workspace, Viewer: filter.Viewer, AllVisible: filter.AllVisible,
		VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to list the pages to read first", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]HomeStartHerePage, 0, min(len(rows), MaxHomeStartHere))
	at := make(map[types.IDV7]int, len(rows))
	for _, r := range rows {
		from := StartHereSource{Kind: StartHereSourceKind(r.Kind)}
		if r.Team.Valid {
			from.ID, from.Name, from.Slug = r.Team.IDV7, r.TeamName, r.TeamSlug
		}
		if k, ok := at[r.Document.ID]; ok {
			out[k].From = append(out[k].From, from)
			continue
		}
		if len(out) == MaxHomeStartHere {
			continue // Later lists may still name a page already listed.
		}
		at[r.Document.ID] = len(out)
		out = append(out, HomeStartHerePage{
			Document: documentFromDB(&r.Document),
			From:     []StartHereSource{from},
		})
	}
	pages := make([]StartHerePage, len(out))
	for k := range out {
		pages[k] = out[k].StartHerePage
	}
	if err = i.withLabels(ctx, pages); err != nil {
		return nil, err
	}
	for k := range out {
		out[k].Labels = pages[k].Labels
	}
	return out, nil
}
