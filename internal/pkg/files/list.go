package files

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ListParams represents the parameters to list a workspace's files.
type ListParams struct {
	// Workspace scopes the listing. Required.
	Workspace types.IDV7
	// Name is a partial match on the file name.
	Name *string
	// MimePrefix selects a media-type tree, e.g. "image/" for every image.
	MimePrefix *string
	// Status restricts the listing to one lifecycle status.
	Status *repository.FileStatus
	// OrderAsc lists oldest first. Newest first is the default.
	OrderAsc bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated list of a workspace's files, newest first.
func (i *Instance) List(ctx context.Context, params ListParams) ([]*File, int64, error) {
	dbParams := &repository.SelectWorkspaceFilesParams{
		Workspace: params.Workspace,
		Limit:     params.Limit,
		Offset:    params.Offset,
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.MimePrefix != nil {
		dbParams.Mime = db.FromString(*params.MimePrefix)
	}
	if params.Status != nil {
		dbParams.Status = repository.NullFileStatus{FileStatus: *params.Status, Valid: true}
	}
	if params.OrderAsc {
		dbParams.Desc = db.FromBool(false)
	}

	rows, err := i.db.Read().GetRepository().SelectWorkspaceFiles(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list files")
		return nil, 0, db.Error(err)
	}

	total := int64(0)
	res := make([]*File, len(rows))
	for j, row := range rows {
		res[j] = FromDB(&repository.File{
			ID:            row.ID,
			Workspace:     row.Workspace,
			Storage:       row.Storage,
			Uploader:      row.Uploader,
			Status:        row.Status,
			Name:          row.Name,
			MimeType:      row.MimeType,
			DeclaredBytes: row.DeclaredBytes,
			SizeBytes:     row.SizeBytes,
			Path:          row.Path,
			ContentHash:   row.ContentHash,
			CreatedAt:     row.CreatedAt,
			UploadedAt:    row.UploadedAt,
		})
		total = row.FullCount
	}

	return res, total, nil
}
