package files

import (
	"context"
	"fmt"
	"io"

	"busypeople.tech/server/pkg/types"
)

const (
	// EmojiMinSize is the smallest side, in pixels, a custom emoji's image
	// may have.
	EmojiMinSize = 32
	// EmojiMaxSize is the largest side, in pixels, a custom emoji's image
	// may have.
	EmojiMaxSize = 512
	// EmojiMaxBytes is the largest custom emoji image accepted.
	EmojiMaxBytes = 256 << 10 // 256 KiB
	// EmojiStoredSize caps the side of a stored custom emoji.
	EmojiStoredSize = 128
)

// CreateEmoji checks an image is a valid custom emoji, and stores it for a
// workspace: a ready file marked as an emoji, square, at most
// [EmojiStoredSize] pixels wide, re-encoded (its metadata dropped) as JPEG,
// or PNG when it has transparency. It has no renditions.
//
// The rules are those of profile pictures ([PictureError] problems), with
// sides from [EmojiMinSize] to [EmojiMaxSize] and [EmojiMaxBytes] at most.
// [ErrQuota] when the workspace storage cannot hold it, [ErrNoStorage]
// without a usable backend. The caller records the emoji, and deletes the
// file when that fails.
func (i *Instance) CreateEmoji(ctx context.Context, workspace, uploader types.IDV7, body io.Reader) (*File, error) {
	data, err := io.ReadAll(io.LimitReader(body, EmojiMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the emoji: %w", err)
	}
	if len(data) > EmojiMaxBytes {
		return nil, &PictureError{Problem: PictureTooHeavy}
	}
	src, err := decodeSquarePicture(data, EmojiMinSize, EmojiMaxSize)
	if err != nil {
		return nil, err
	}
	renders, err := renderPicture(src, EmojiStoredSize, nil)
	if err != nil {
		return nil, err
	}

	w, storageID, err := i.resolveStorage(ctx, workspace)
	if err != nil {
		return nil, err
	}
	if err = i.checkStorageQuota(ctx, w, renders.bytes()); err != nil {
		return nil, err
	}
	return i.storePicture(ctx, workspace, uploader, storageID, renders, pictureEmoji)
}
