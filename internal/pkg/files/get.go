package files

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchFile is returned when a file is not found by ID.
	ErrNoSuchFile = errors.New("no such file")
	// ErrNoSuchVariant is returned when a file has no rendition of the
	// requested kind and width.
	ErrNoSuchVariant = errors.New("no such variant")
	// ErrNotReady is returned when the content of a file is requested
	// before its bytes have landed.
	ErrNotReady = errors.New("file content is not available yet")
)

// Get retrieves a file by its identifier.
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*File, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectFileByID(ctx, id)
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchFile
		}
		i.logger.Warn("failed to get file by id", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	return FromDB(row), nil
}

// GetContent opens the stored bytes of a ready file. The caller owns the
// returned reader and must close it.
func (i *Instance) GetContent(ctx context.Context, f *File) (io.ReadCloser, error) {
	if !f.IsReady() {
		return nil, ErrNotReady
	}
	r, err := i.openObject(ctx, f.Storage(), f.Path())
	if err != nil {
		return nil, err
	}
	DownloadsTotal.Inc("content")
	return meterDownload(r, "content"), nil
}

// GetVariant retrieves one rendition of a file.
func (i *Instance) GetVariant(
	ctx context.Context,
	file types.IDV7,
	kind repository.FileVariantKind,
	width int32,
) (*Variant, error) {
	row, err := i.db.Read().GetRepository().SelectFileVariant(ctx, &repository.SelectFileVariantParams{
		File:  file,
		Kind:  kind,
		Width: width,
	})
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchVariant
		}
		i.logger.Warn("failed to get file variant", zap.String("file_id", file.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	return VariantFromDB(row), nil
}

// GetVariantContent opens the stored bytes of a rendition. The caller
// owns the returned reader and must close it.
func (i *Instance) GetVariantContent(ctx context.Context, f *File, v *Variant) (io.ReadCloser, error) {
	r, err := i.openObject(ctx, f.Storage(), v.Path())
	if err != nil {
		return nil, err
	}
	DownloadsTotal.Inc("variant")
	return meterDownload(r, "variant"), nil
}

// GetVariants lists every rendition of a file.
func (i *Instance) GetVariants(ctx context.Context, file types.IDV7, tx ...pgx.Tx) ([]*Variant, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectFileVariants(ctx, file)
	if err != nil {
		i.logger.Warn("failed to list file variants", zap.String("file_id", file.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	res := make([]*Variant, 0, len(rows))
	for _, row := range rows {
		res = append(res, VariantFromDB(row))
	}
	return res, nil
}

// openObject resolves a storage driver and opens one object from it.
func (i *Instance) openObject(ctx context.Context, storageID types.IDV7, path string) (io.ReadCloser, error) {
	drv, err := i.storage.Driver(storageID)
	if err != nil {
		i.logger.Warn(
			"storage is unavailable for read",
			zap.String("storage_id", storageID.String()),
			zap.Error(err),
		)
		return nil, ErrNoStorage
	}

	rc, err := drv.Get(ctx, path)
	if err != nil {
		i.logger.Warn(
			"failed to open file content",
			zap.String("storage_id", storageID.String()),
			zap.String("path", path),
			zap.Error(err),
		)
		return nil, fmt.Errorf("failed to open file content: %w", err)
	}
	return rc, nil
}

// meterDownload counts the bytes read from a download, by kind.
func meterDownload(r io.ReadCloser, kind string) io.ReadCloser {
	return &downloadReader{ReadCloser: r, kind: kind}
}

// downloadReader adds the bytes read through it to the downloaded bytes.
type downloadReader struct {
	io.ReadCloser

	kind string
}

// WriteTo copies the download to w, counting the bytes: [io.Copy] uses it,
// and it hands the underlying reader to w as is, so a local file is still
// sent with sendfile.
func (c *downloadReader) WriteTo(w io.Writer) (int64, error) {
	n, err := io.Copy(w, c.ReadCloser)
	if n > 0 {
		DownloadsBytesTotal.Add(float64(n), c.kind)
	}
	return n, err
}

// Read reads from the download, counting the bytes.
func (c *downloadReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 {
		DownloadsBytesTotal.Add(float64(n), c.kind)
	}
	return n, err
}
