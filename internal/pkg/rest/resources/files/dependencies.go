package files

import (
	"context"
	"io"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

// Chats is the subset of the chats handler deciding who may use chat
// files and call background images.
type Chats interface {
	CheckUpload(ctx context.Context, workspace, chat types.IDV7, mimeType string, actor chats.Actor) error
	CheckFileAccess(ctx context.Context, f chats.ChatFile, actor chats.Actor) error
	CheckBackgroundUpload(ctx context.Context, workspace types.IDV7, mimeType string, size int64) error
	CheckBackgroundFileAccess(
		ctx context.Context,
		workspace, file types.IDV7,
		uploader *types.IDV7,
		actor chats.Actor,
	) error
}

// Files is the subset of the files handler used by the files resource.
type Files interface {
	Create(ctx context.Context, params filesPkg.CreateParams) (*filesPkg.File, error)
	Delete(ctx context.Context, id types.IDV7) error
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*filesPkg.File, error)
	GetContent(ctx context.Context, f *filesPkg.File) (io.ReadCloser, error)
	GetVariant(
		ctx context.Context,
		file types.IDV7,
		kind repository.FileVariantKind,
		width int32,
	) (*filesPkg.Variant, error)
	GetVariantContent(ctx context.Context, f *filesPkg.File, v *filesPkg.Variant) (io.ReadCloser, error)
	GetVariants(ctx context.Context, file types.IDV7, tx ...pgx.Tx) ([]*filesPkg.Variant, error)
	List(ctx context.Context, params filesPkg.ListParams) ([]*filesPkg.File, int64, error)
	Upload(ctx context.Context, id types.IDV7, body io.Reader) (*filesPkg.File, error)
	UploadWithToken(ctx context.Context, token string, body io.Reader) (*filesPkg.File, error)
}
