package documents

import (
	"context"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// PageFilter is which pages of a workspace a viewer sees, as the
// arguments of the queries listing pages: every page for a workspace
// admin, else those inheriting from a folder they view, owned, or shared
// with one of their principals.
type PageFilter struct {
	AllVisible          bool
	Viewer              types.IDV7
	VisibleFolders      []types.IDV7
	ViewerGroups        []types.IDV7
	ViewerProjects      []types.IDV7
	ViewerAdminProjects []types.IDV7
	ViewerChats         []types.IDV7
}

// PageFilter resolves the pages of a workspace a viewer sees, for queries
// of other packages that list pages.
func (i *Instance) PageFilter(ctx context.Context, workspace types.IDV7, viewer Viewer) (PageFilter, error) {
	filter := &repository.SelectDocumentsParams{Workspace: workspace}
	if err := i.newAccess(workspace, viewer).listFilter(ctx, filter); err != nil {
		return PageFilter{}, err
	}
	return PageFilter{
		AllVisible: filter.AllVisible, Viewer: viewer.User, VisibleFolders: filter.VisibleFolders,
		ViewerGroups: filter.ViewerGroups, ViewerProjects: filter.ViewerProjects,
		ViewerAdminProjects: filter.ViewerAdminProjects, ViewerChats: filter.ViewerChats,
	}, nil
}
