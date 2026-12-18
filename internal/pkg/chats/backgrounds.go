package chats

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

// Limits of custom call backgrounds.
const (
	// MaxBackgroundSize is the largest background image, in bytes.
	MaxBackgroundSize = 10 << 20
	// MaxBackgrounds is the most backgrounds a user has in a workspace,
	// shared or not.
	MaxBackgrounds = 5
	// MaxSharedBackgroundsPerUser is the most backgrounds a user shares.
	MaxSharedBackgroundsPerUser = 3
	// MaxSharedBackgrounds is the most backgrounds a workspace shares.
	MaxSharedBackgrounds = 50
)

// BackgroundMIMETypes are the image types a background may be.
var BackgroundMIMETypes = []string{"image/jpeg", "image/png", "image/webp"}

// Background errors.
var (
	// ErrBackgroundsDisabled is returned when the workspace does not allow
	// custom backgrounds.
	ErrBackgroundsDisabled = errors.New("custom backgrounds are disabled")
	// ErrNoSuchBackground is returned for an unknown background, or one the
	// actor cannot see.
	ErrNoSuchBackground = errors.New("no such background")
	// ErrInvalidBackground is returned for a file that cannot be a
	// background: not a ready image of the allowed types and size the actor
	// registered as a background, or already one.
	ErrInvalidBackground = errors.New("invalid background")
	// ErrTooManyBackgrounds is returned past [MaxBackgrounds].
	ErrTooManyBackgrounds = errors.New("too many backgrounds")
	// ErrTooManySharedBackgrounds is returned past
	// [MaxSharedBackgroundsPerUser] or [MaxSharedBackgrounds].
	ErrTooManySharedBackgrounds = errors.New("too many shared backgrounds")
)

// Background is a custom call background: an image file, its owner's,
// shown to the whole workspace once shared. Its ID is its file's.
type Background struct {
	ID        types.IDV7
	Name      string
	MimeType  string
	Size      int64
	Width     *int32
	Height    *int32
	Owner     types.IDV7
	Shared    bool
	CreatedAt time.Time
}

// CheckBackgroundUpload tells whether a file may be registered as a
// background: the workspace allows them, and it is an image of an allowed
// type within [MaxBackgroundSize].
func (i *Instance) CheckBackgroundUpload(ctx context.Context, workspace types.IDV7, mimeType string, size int64) error {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return err
	}
	if err := i.requireBackgrounds(ctx, workspace); err != nil {
		return err
	}
	if !slices.Contains(BackgroundMIMETypes, files.NormalizeMIME(mimeType)) || size > MaxBackgroundSize {
		return ErrInvalidBackground
	}
	return nil
}

// Backgrounds returns the backgrounds the actor sees: the workspace's
// shared ones and their own, newest first.
func (i *Instance) Backgrounds(ctx context.Context, workspace types.IDV7, actor Actor) ([]Background, error) {
	if err := i.requireBackgrounds(ctx, workspace); err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectCallBackgrounds(ctx, &repository.SelectCallBackgroundsParams{
		Workspace: workspace, UserID: actor.User,
	})
	if err != nil {
		i.logger.Warn("failed to list call backgrounds", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Background, 0, len(rows))
	for _, r := range rows {
		out = append(out, backgroundFromDB((*repository.SelectCallBackgroundRow)(r)))
	}
	return out, nil
}

// AddBackground makes a file the actor registered as a background (see
// [CheckBackgroundUpload]) and uploaded one of their backgrounds, shared
// with the workspace or not.
func (i *Instance) AddBackground(
	ctx context.Context,
	workspace, file types.IDV7,
	shared bool,
	actor Actor,
) (Background, error) {
	if err := i.requireBackgrounds(ctx, workspace); err != nil {
		return Background{}, err
	}
	o, err := i.begin(ctx, nil)
	if err != nil {
		return Background{}, err
	}
	defer o.rollback(ctx)

	f, err := o.q.SelectBackgroundFile(ctx, file)
	if db.IsErrNotFound(err) {
		return Background{}, ErrInvalidBackground
	}
	if err != nil {
		i.logger.Warn("failed to load a background file", zap.Error(err))
		return Background{}, db.Error(err)
	}
	if f.Workspace != workspace || !f.Background || !f.Uploader.Valid || f.Uploader.IDV7 != actor.User ||
		f.Status != repository.FileStatusReady || !slices.Contains(BackgroundMIMETypes, f.MimeType) ||
		f.SizeBytes > MaxBackgroundSize {
		return Background{}, ErrInvalidBackground
	}
	if err = i.checkBackgroundLimits(ctx, o, workspace, actor.User, true, shared); err != nil {
		return Background{}, err
	}
	if err = o.q.InsertCallBackground(ctx, &repository.InsertCallBackgroundParams{
		Workspace: workspace, File: file, Owner: actor.User, Shared: shared,
	}); err != nil {
		if db.IsUniqueViolation(err) {
			return Background{}, ErrInvalidBackground
		}
		i.logger.Warn("failed to add a call background", zap.Error(err))
		return Background{}, db.Error(err)
	}
	b, err := i.background(ctx, o.q, workspace, file)
	if err != nil {
		return Background{}, err
	}
	if err = o.commit(ctx); err != nil {
		return Background{}, err
	}
	return b, nil
}

// SetBackgroundShared shares a background with the workspace (its owner,
// within the limits) or stops sharing it (its owner, or a workspace
// admin).
func (i *Instance) SetBackgroundShared(
	ctx context.Context,
	workspace, id types.IDV7,
	shared bool,
	actor Actor,
) (Background, error) {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return Background{}, err
	}
	defer o.rollback(ctx)

	b, err := i.visibleBackground(ctx, o.q, workspace, id, actor)
	if err != nil {
		return Background{}, err
	}
	mine := b.Owner == actor.User
	switch {
	case b.Shared == shared:
		return b, nil
	case shared && !mine, !shared && !mine && !actor.WorkspaceAdmin:
		return Background{}, ErrForbidden
	case shared:
		if err = i.checkBackgroundLimits(ctx, o, workspace, actor.User, false, true); err != nil {
			return Background{}, err
		}
	}
	if _, err = o.q.UpdateCallBackgroundShared(ctx, &repository.UpdateCallBackgroundSharedParams{
		Workspace: workspace, File: id, Shared: shared,
	}); err != nil {
		i.logger.Warn("failed to share a call background", zap.Error(err))
		return Background{}, db.Error(err)
	}
	if err = o.commit(ctx); err != nil {
		return Background{}, err
	}
	b.Shared = shared
	return b, nil
}

// DeleteBackground deletes a background with its file: its owner, or a
// workspace admin for a shared one.
func (i *Instance) DeleteBackground(ctx context.Context, workspace, id types.IDV7, actor Actor) error {
	b, err := i.visibleBackground(ctx, i.db.Read().GetRepository(), workspace, id, actor)
	if err != nil {
		return err
	}
	if b.Owner != actor.User && !actor.WorkspaceAdmin {
		return ErrForbidden
	}
	if err = i.files.Delete(ctx, id); err != nil && !errors.Is(err, files.ErrNoSuchFile) {
		return err
	}
	return nil
}

// CheckBackgroundFileAccess tells whether the actor may read a background
// file: its uploader, and anyone in the workspace once it is a shared
// background. Any refusal is [ErrNoSuchFile].
func (i *Instance) CheckBackgroundFileAccess(
	ctx context.Context,
	workspace, file types.IDV7,
	uploader *types.IDV7,
	actor Actor,
) error {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return err
	}
	if uploader != nil && *uploader == actor.User {
		return nil
	}
	b, err := i.background(ctx, i.db.Read().GetRepository(), workspace, file)
	if errors.Is(err, ErrNoSuchBackground) || err == nil && !b.Shared {
		return ErrNoSuchFile
	}
	return err
}

// requireBackgrounds checks the workspace allows custom backgrounds.
func (i *Instance) requireBackgrounds(ctx context.Context, workspace types.IDV7) error {
	enabled, err := i.workspaceSettings.Bool(ctx, workspace, WorkspaceCallCustomBackgrounds)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrBackgroundsDisabled
	}
	return nil
}

// checkBackgroundLimits checks, under the user's lock, that adding a
// background (`adding`) or sharing one (`sharing`) stays within the limits.
func (i *Instance) checkBackgroundLimits(
	ctx context.Context,
	o *op,
	workspace, user types.IDV7,
	adding, sharing bool,
) error {
	if err := o.q.LockCallBackgroundOwner(ctx, user); err != nil {
		i.logger.Warn("failed to lock call backgrounds", zap.Error(err))
		return db.Error(err)
	}
	n, err := o.q.CountCallBackgrounds(ctx, &repository.CountCallBackgroundsParams{Workspace: workspace, Owner: user})
	if err != nil {
		i.logger.Warn("failed to count call backgrounds", zap.Error(err))
		return db.Error(err)
	}
	switch {
	case adding && n.Owned >= MaxBackgrounds:
		return ErrTooManyBackgrounds
	case sharing && (n.OwnedShared >= MaxSharedBackgroundsPerUser || n.Shared >= MaxSharedBackgrounds):
		return ErrTooManySharedBackgrounds
	}
	return nil
}

// visibleBackground returns a background the actor sees: their own, or a
// shared one.
func (i *Instance) visibleBackground(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
	actor Actor,
) (Background, error) {
	b, err := i.background(ctx, q, workspace, id)
	if err != nil {
		return Background{}, err
	}
	if b.Owner != actor.User && !b.Shared {
		return Background{}, ErrNoSuchBackground
	}
	return b, nil
}

func (i *Instance) background(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
) (Background, error) {
	r, err := q.SelectCallBackground(ctx, &repository.SelectCallBackgroundParams{Workspace: workspace, File: id})
	if db.IsErrNotFound(err) {
		return Background{}, ErrNoSuchBackground
	}
	if err != nil {
		i.logger.Warn("failed to get a call background", zap.Error(err))
		return Background{}, db.Error(err)
	}
	return backgroundFromDB(r), nil
}

func backgroundFromDB(r *repository.SelectCallBackgroundRow) Background {
	return Background{
		ID:        r.File,
		Name:      r.Name,
		MimeType:  r.MimeType,
		Size:      r.SizeBytes,
		Width:     db.ToInt4PTR(r.Width),
		Height:    db.ToInt4PTR(r.Height),
		Owner:     r.Owner,
		Shared:    r.Shared,
		CreatedAt: r.CreatedAt,
	}
}
