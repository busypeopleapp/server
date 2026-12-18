package files

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGet handles the GET request to list and search a workspace's files.
//
// The listing leaves out renditions: fetching them means one query per
// file, which is not worth it for a page of results. A client that needs
// them asks for the file itself.
func (r *Resources) HandleGet(ctx context.Context, in ListInput) (route.Response, error) {
	params := filesPkg.ListParams{
		Workspace: in.WorkspaceID,
		Limit:     in.Limit(),
		Offset:    in.Offset(),
		OrderAsc:  in.OrderAsc,
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if in.Mime != "" {
		prefix := strings.ToLower(in.Mime)
		params.MimePrefix = &prefix
	}
	if in.Status != "" {
		status := repository.FileStatus(in.Status)
		params.Status = &status
	}

	res, total, err := r.files.List(ctx, params)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list files: %w", err)
	}

	list := make([]FileOutput, len(res))
	for i, f := range res {
		list[i] = getFileOutput(f, nil)
	}

	resp, restErr := route.MakePaginatedResponse(
		ctx,
		FilesOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetRoute registers the GET route to list and search files.
func (r *Resources) RegisterGetRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"",
		r.HandleGet,
		route.WithPagination(),
		route.WithPaginatedResponse(&FilesOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Files list")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Gets files")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Gets a list of the workspace's files with optional name, media type and status filters",
		)),
		route.WithScope("files:read"),
	)
}
