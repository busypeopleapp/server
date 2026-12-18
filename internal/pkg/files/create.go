package files

import (
	"context"
	"errors"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNameInvalid is returned when a file name is empty or too long.
	ErrNameInvalid = errors.New("file name is invalid")
	// ErrNoStorage is returned when neither the workspace nor the
	// instance has a usable storage backend. It is an operator problem,
	// not a client one.
	ErrNoStorage = errors.New("no usable storage")
	// ErrTooLarge is returned when a file exceeds the instance's maximum
	// upload size.
	ErrTooLarge = errors.New("file is too large")
)

// maxFileNameLength matches the files.name column width.
const maxFileNameLength = 255

// CreateParams are the parameters to register a file before its bytes are
// uploaded.
type CreateParams struct {
	// Workspace owns the file and supplies the quota it counts against.
	Workspace types.IDV7
	// Uploader is the user registering the file.
	Uploader types.IDV7
	// Name is the display name. It never reaches the storage backend —
	// the object path is derived from identifiers only.
	Name string
	// MimeType is the media type the client declares. Upload re-checks
	// it against the actual bytes before anything is stored.
	MimeType string
	// DeclaredBytes is the size the client announces, reserved against
	// the quota until the real size is measured.
	DeclaredBytes int64
	// Chat scopes the file to a chat: only its members read it, and it is
	// left out of the workspace listing. The caller checks the uploader
	// may post in that chat.
	Chat *types.IDV7
	// Background marks a call background image: left out of the workspace
	// listing, read by its uploader or, once shared, the workspace. The
	// caller checks it may be one. Never with Chat.
	Background bool
}

// Create registers a file and reserves its announced size, returning a
// `pending` row whose bytes are expected via [Instance.Upload].
//
// Everything cheap is checked here — name, media type, size ceiling,
// quota — so a client learns it will be refused before spending bandwidth
// on the body.
func (i *Instance) Create(ctx context.Context, params CreateParams) (*File, error) {
	name := strings.TrimSpace(params.Name)
	if name == "" || len(name) > maxFileNameLength {
		return nil, ErrNameInvalid
	}
	if params.DeclaredBytes < 0 {
		return nil, ErrTooLarge
	}

	mimeType := NormalizeMIME(params.MimeType)
	if err := i.checkMIME(ctx, mimeType); err != nil {
		return nil, err
	}

	maxSize, err := i.maxUploadSize(ctx)
	if err != nil {
		return nil, err
	}
	if params.DeclaredBytes > maxSize {
		return nil, ErrTooLarge
	}

	w, storageID, err := i.resolveStorage(ctx, params.Workspace)
	if err != nil {
		return nil, err
	}

	if err = i.checkStorageQuota(ctx, w, params.DeclaredBytes); err != nil {
		return nil, err
	}

	id := types.NewIDV7Random()
	row, err := i.db.Write().GetRepository().InsertFile(ctx, &repository.InsertFileParams{
		ID:            id,
		Workspace:     params.Workspace,
		Storage:       storageID,
		Uploader:      types.NewNullIDV7FromIDV7(&params.Uploader),
		Name:          name,
		MimeType:      mimeType,
		DeclaredBytes: params.DeclaredBytes,
		Path:          objectPath(params.Workspace, id),
		Chat:          types.NewNullIDV7FromIDV7(params.Chat),
		Background:    params.Background && params.Chat == nil,
	})
	if err != nil {
		i.logger.Warn("failed to insert file", zap.Error(err))
		return nil, db.Error(err)
	}
	return FromDB(row), nil
}

// maxUploadSize reads the instance ceiling for a single upload.
func (i *Instance) maxUploadSize(ctx context.Context) (int64, error) {
	size, err := i.settings.GetInt64(ctx, settings.FilesCategory, settings.FilesMaxUploadSize)
	if err != nil {
		i.logger.Warn("failed to read max upload size setting", zap.Error(err))
		return 0, err
	}
	return size, nil
}

// resolveStorage picks the backend a workspace's files land in: its own
// storage when one is assigned, the instance default otherwise.
//
// A workspace pointing at a storage whose driver failed to come up is an
// operator problem — falling back to the default would scatter one
// workspace's files across two backends, so it surfaces as [ErrNoStorage]
// instead.
// It returns the loaded workspace alongside the storage identifier so
// the caller can run the quota check without reading the row twice.
func (i *Instance) resolveStorage(
	ctx context.Context,
	workspace types.IDV7,
) (workspaces.Workspace, types.IDV7, error) {
	w, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return nil, types.IDV7{}, err
	}

	if assigned := w.Storage(); assigned.Valid {
		if _, err = i.storage.Driver(assigned.IDV7); err != nil {
			i.logger.Warn(
				"workspace storage is unavailable",
				zap.String("workspace_id", workspace.String()),
				zap.String("storage_id", assigned.IDV7.String()),
				zap.Error(err),
			)
			return nil, types.IDV7{}, ErrNoStorage
		}
		return w, assigned.IDV7, nil
	}

	id, _, err := i.storage.DefaultDriver(ctx)
	if err != nil {
		if errors.Is(err, storage.ErrNoDefaultStorage) || errors.Is(err, storage.ErrStorageUnavailable) {
			return nil, types.IDV7{}, ErrNoStorage
		}
		return nil, types.IDV7{}, err
	}
	return w, id, nil
}
