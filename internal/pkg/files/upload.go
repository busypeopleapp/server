package files

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNotPending is returned when the bytes for a file have already
	// landed, or the row was never awaiting them.
	ErrNotPending = errors.New("file is not awaiting an upload")
	// ErrContentMismatch is returned when the uploaded bytes sniff as a
	// media type the instance refuses, whatever the client declared.
	ErrContentMismatch = errors.New("uploaded content does not match an accepted media type")
)

// sniffLen is how many leading bytes [http.DetectContentType] inspects.
const sniffLen = 512

// Upload streams a pending file's bytes into its storage and marks the
// row ready.
//
// The body is measured and hashed as it passes, and its leading bytes are
// sniffed *before* anything is written: a client that declares `image/png`
// and sends HTML is refused without that HTML ever reaching the backend.
// The size ceiling is re-enforced here too, because the length announced
// at registration is a claim, not a guarantee.
//
// A failure after the first byte is written leaves the row `pending` and
// best-effort deletes the partial object; the cleaner collects whatever
// survives. Nothing is credited to the storage counter until the row
// actually flips, so a retry cannot double-count.
func (i *Instance) Upload(ctx context.Context, id types.IDV7, body io.Reader) (*File, error) {
	return i.meteredUpload(ctx, id, body, 0)
}

// meteredUpload is [Instance.Upload], counted in the upload metrics. A
// positive limit caps the body below the instance ceiling.
func (i *Instance) meteredUpload(ctx context.Context, id types.IDV7, body io.Reader, limit int64) (*File, error) {
	file, err := i.upload(ctx, id, body, limit)
	switch {
	case err == nil:
		UploadsTotal.Inc("ok")
		UploadsSizeBytes.Observe(float64(file.SizeBytes()))
	case errors.Is(err, ErrTooLarge):
		UploadsTotal.Inc("too_large")
	case errors.Is(err, ErrContentMismatch), errors.Is(err, ErrNotPending), errors.Is(err, ErrQuota),
		errors.Is(err, ErrNoSuchFile), errors.Is(err, ErrUnsupportedMIME):
		UploadsTotal.Inc("refused")
	default:
		UploadsTotal.Inc("error")
	}
	return file, err
}

func (i *Instance) upload(ctx context.Context, id types.IDV7, body io.Reader, limit int64) (*File, error) {
	f, err := i.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.Status() != repository.FileStatusPending {
		return nil, ErrNotPending
	}

	drv, err := i.storage.Driver(f.Storage())
	if err != nil {
		i.logger.Warn(
			"storage is unavailable for upload",
			zap.String("file_id", id.String()),
			zap.String("storage_id", f.Storage().String()),
			zap.Error(err),
		)
		return nil, ErrNoStorage
	}

	maxSize, err := i.maxUploadSize(ctx)
	if err != nil {
		return nil, err
	}
	if limit > 0 {
		maxSize = min(maxSize, limit)
	}

	// One byte past the ceiling is enough to prove the body is over it.
	counter := &countingReader{reader: io.LimitReader(body, maxSize+1)}
	hasher := sha256.New()
	buffered := bufio.NewReaderSize(io.TeeReader(counter, hasher), sniffLen)

	if err = sniff(buffered, f.MimeType()); err != nil {
		return nil, err
	}

	// Images have their pixel dimensions read off the stream on the
	// way to the backend, so the header is parsed without a second read.
	var stored io.Reader = buffered
	var probe *dimensionsProbe
	if strings.HasPrefix(f.MimeType(), "image/") {
		probe = newDimensionsProbe()
		stored = io.TeeReader(buffered, probe)
	}

	err = drv.Put(ctx, f.Path(), stored)
	width, height := probe.result(err)
	if err != nil {
		i.discardObject(ctx, f)
		return nil, fmt.Errorf("failed to store file content: %w", err)
	}

	size := counter.count
	if size > maxSize {
		i.discardObject(ctx, f)
		return nil, ErrTooLarge
	}

	// The announced size was what the quota reserved. A body that came
	// in heavier has to clear the difference before it is kept.
	if extra := size - f.DeclaredBytes(); extra > 0 {
		w, wsErr := i.workspaces.Get(ctx, f.Workspace())
		if wsErr != nil {
			i.discardObject(ctx, f)
			return nil, wsErr
		}
		if err = i.checkStorageQuota(ctx, w, extra); err != nil {
			i.discardObject(ctx, f)
			return nil, err
		}
	}

	if err = i.markReady(ctx, f, size, hasher.Sum(nil), width, height); err != nil {
		i.discardObject(ctx, f)
		return nil, err
	}

	updated, err := i.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	i.generateThumbnails(ctx, updated)
	return i.Get(ctx, id)
}

// countingReader tallies the bytes read through it, giving the measured
// length of a body that arrived without a trustworthy Content-Length.
type countingReader struct {
	reader io.Reader
	count  int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.count += int64(n)
	return n, err
}

// discardObject removes whatever a failed upload left in the backend. The
// row stays `pending`, so a client may retry and the cleaner will collect
// it otherwise. Failures are logged only — the caller's error is the one
// worth propagating.
func (i *Instance) discardObject(ctx context.Context, f *File) {
	drv, err := i.storage.Driver(f.Storage())
	if err != nil {
		return
	}
	if err = drv.Delete(ctx, f.Path()); err != nil {
		i.logger.Warn(
			"failed to discard partial upload",
			zap.String("file_id", f.ID().String()),
			zap.String("path", f.Path()),
			zap.Error(err),
		)
	}
}

// markReady flips the row and credits the storage counter in one
// transaction.
//
// MarkFileReady is a compare-and-set on `status = 'pending'`: if a
// concurrent upload won the race it reports zero rows, and the rollback
// keeps the byte counter from being credited twice for the same object.
func (i *Instance) markReady(
	ctx context.Context,
	f *File,
	size int64,
	contentHash []byte,
	width, height pgtype.Int4,
) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...)

	rows, err := q.MarkFileReady(ctx, &repository.MarkFileReadyParams{
		ID:          f.ID(),
		SizeBytes:   size,
		ContentHash: contentHash,
		Width:       width,
		Height:      height,
	})
	if err != nil {
		i.logger.Warn("failed to mark file ready", zap.String("file_id", f.ID().String()), zap.Error(err))
		return db.Error(err)
	}
	if rows == 0 {
		return ErrNotPending
	}

	if err = i.addStorageBytes(ctx, q, f.Storage(), size); err != nil {
		return err
	}
	if err = i.fileChange(ctx, txs[0], f, integrationevents.FileCreated, size); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// addStorageBytes applies a signed delta to a storage's byte counter.
func (i *Instance) addStorageBytes(
	ctx context.Context,
	q repository.TXQuerier,
	storageID types.IDV7,
	delta int64,
) error {
	if delta == 0 {
		return nil
	}
	if err := q.AddStorageUsedBytes(ctx, &repository.AddStorageUsedBytesParams{
		ID:        storageID,
		UsedBytes: delta,
	}); err != nil {
		i.logger.Warn(
			"failed to update storage used bytes",
			zap.String("storage_id", storageID.String()),
			zap.Int64("delta", delta),
			zap.Error(err),
		)
		return db.Error(err)
	}
	return nil
}

// sniff inspects the leading bytes of a body without consuming them and
// refuses content whose real nature contradicts what was declared.
//
// It deliberately does not re-run the instance allowlist.
// [http.DetectContentType] is coarse — most document formats come back as
// `application/octet-stream` and every text format as `text/plain` — so
// matching it against an operator's allowlist would reject a pile of
// legitimate uploads. What it is reliable at is spotting the two things
// that matter: content that is executable in a browser, and content
// claiming to be an image while being something else. Those are the cases
// where a wrong guess turns into stored XSS, so those are the ones
// enforced here.
func sniff(buffered *bufio.Reader, declared string) error {
	head, err := buffered.Peek(sniffLen)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return fmt.Errorf("failed to read file content: %w", err)
	}
	if len(head) == 0 {
		return nil
	}

	detected := NormalizeMIME(http.DetectContentType(head))
	if _, denied := deniedMIMEs[detected]; denied {
		return ErrContentMismatch
	}

	// Anything we would hand a browser inline has to actually be an
	// image; otherwise it gets served as an attachment at worst.
	if IsInlineSafe(declared) && !strings.HasPrefix(detected, "image/") {
		return ErrContentMismatch
	}
	return nil
}
