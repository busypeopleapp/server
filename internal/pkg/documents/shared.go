package documents

import (
	"context"
	"maps"
	"slices"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// SharedParams carries what [Instance.Shared] lists.
type SharedParams struct {
	Workspace types.IDV7
	Viewer    Viewer
	// Limit and Offset page the pages; the folders come all at once.
	Limit  int32
	Offset int32
}

// SharedItems is what [Instance.Shared] lists, with the viewer's level on
// each.
type SharedItems struct {
	Folders   []Folder
	Documents []Document
	// Total counts the pages of every page.
	Total  int64
	Levels map[types.IDV7]Level
}

// Shared lists what a viewer reaches outside their tree ("shared with
// me"): the folders and pages they see, not trashed, whose parent folder
// (a page's home) they do not see. Folders come all at once, by name;
// pages a page at a time, by name, with their total. A workspace admin
// sees every folder, so nothing is shared with them.
func (i *Instance) Shared(ctx context.Context, params SharedParams) (SharedItems, error) {
	out := SharedItems{Folders: []Folder{}, Documents: []Document{}, Levels: map[types.IDV7]Level{}}
	if params.Viewer.Admin {
		return out, nil
	}
	a := i.newAccess(params.Workspace, params.Viewer)
	if err := a.load(ctx); err != nil {
		return SharedItems{}, err
	}
	var hidden []types.IDV7
	for id, f := range a.folders {
		if a.folderLevel(id, 0) < LevelView {
			hidden = append(hidden, id)
			continue
		}
		if !f.Parent.Valid || a.folderLevel(f.Parent.IDV7, 0) >= LevelView {
			continue
		}
		folder, err := i.GetFolder(ctx, params.Workspace, id)
		if err != nil {
			return SharedItems{}, err
		}
		if folder.TrashedAt == nil {
			out.Folders = append(out.Folders, folder)
			out.Levels[id] = a.folderLevel(id, 0)
		}
	}
	slices.SortFunc(out.Folders, func(x, y Folder) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	if len(hidden) == 0 {
		return out, nil
	}
	p := a.principals()
	rows, err := i.db.Read().GetRepository().SelectSharedDocuments(ctx, &repository.SelectSharedDocumentsParams{
		Workspace:           params.Workspace,
		Limit:               params.Limit,
		Offset:              params.Offset,
		HiddenFolders:       hidden,
		Viewer:              params.Viewer.User,
		ViewerGroups:        p.groups,
		ViewerProjects:      p.projects,
		ViewerAdminProjects: p.adminProjects,
		ViewerChats:         p.chats,
	})
	if err != nil {
		i.logger.Warn("failed to list shared documents", zap.Error(err))
		return SharedItems{}, db.Error(err)
	}
	if len(rows) > 0 {
		out.Total = rows[0].FullCount
	}
	out.Documents = slicesteroid.Map(rows, func(r *repository.SelectSharedDocumentsRow) Document {
		return documentFromDB(&repository.Document{
			ID: r.ID, Project: r.Project, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, Workspace: r.Workspace, Profile: r.Profile,
			Folder: r.Folder, Rank: r.Rank, Restricted: r.Restricted, TrashedAt: r.TrashedAt, TrashedBy: r.TrashedBy,
			CreatedViaApp: r.CreatedViaApp, CreatedViaAppName: r.CreatedViaAppName,
			UpdatedViaApp: r.UpdatedViaApp, UpdatedViaAppName: r.UpdatedViaAppName,
		})
	})
	levels, err := a.documentLevels(ctx, out.Documents)
	if err != nil {
		return SharedItems{}, err
	}
	maps.Copy(out.Levels, levels)
	return out, nil
}
