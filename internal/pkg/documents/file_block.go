package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/pkg/types"
)

const (
	// BlockFileAttr is the key under an `image` / `attachment` node's
	// `attrs` map that carries the identifier of the file it embeds.
	BlockFileAttr = "busypeople.file"

	// Server-authoritative attrs written into file blocks from the file
	// row. Whatever the client sent under these keys is overwritten.
	attrWidth    = "width"
	attrHeight   = "height"
	attrName     = "name"
	attrMimeType = "mimeType"
	attrSize     = "size"

	// attrDisplayWidth is the client-owned width, in pixels, an image is
	// displayed at in the document. Absent or null means the original
	// size. It is validated against the file but never written from it.
	attrDisplayWidth = "displayWidth"
)

// isFileBlock reports whether a block type embeds a file.
func isFileBlock(t BlockType) bool {
	return t == BlockTypeImage || t == BlockTypeAttachment
}

// resolveFileBlocks checks every `image` / `attachment` node, at any
// depth, against the file it references, and stamps the file's metadata
// into its attrs. Each block records the files it references (and a
// top-level file block its own, in `documents_blocks.file`).
//
// The referenced file must exist, be `ready`, and belong to the workspace
// of the document — a file from another workspace, of a chat, a call
// background or a profile picture (deleted when replaced) is reported
// exactly like a missing one, so ids cannot be probed. An image must additionally be a raster type a browser may
// render inline and carry known pixel dimensions.
//
// Metadata is copied from the file row rather than trusted from the
// client: `width` / `height` for images, `name` / `mimeType` / `size` for
// attachments. The returned slice is a copy; blocks without files pass
// through untouched.
func (i *Instance) resolveFileBlocks(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	blocks []NewBlock,
) ([]NewBlock, error) {
	r := &fileResolver{i: i, tx: tx, workspace: workspace, cache: map[types.IDV7]*files.File{}}
	out := slices.Clone(blocks)
	for idx := range out {
		if !bytes.Contains(out[idx].Content, []byte(BlockFileAttr)) {
			continue
		}
		node, err := decodeNode(out[idx].Content)
		if err != nil {
			return nil, fmt.Errorf("%w: block %d is not a JSON object", ErrInvalidBlock, idx)
		}
		ids, err := r.walk(ctx, node)
		if err != nil {
			return nil, fmt.Errorf("block %d: %w", idx, err)
		}
		if len(ids) == 0 {
			continue
		}
		content, err := json.Marshal(node)
		if err != nil {
			return nil, fmt.Errorf("failed to encode block %d: %w", idx, err)
		}
		out[idx].Content = content
		out[idx].files = ids
		if isFileBlock(out[idx].BlockType) {
			out[idx].file = types.NewNullIDV7FromIDV7(&ids[0])
		}
	}
	return out, nil
}

// fileResolver resolves the files of a version's blocks, reading each
// file once.
type fileResolver struct {
	i         *Instance
	tx        pgx.Tx
	workspace types.IDV7
	cache     map[types.IDV7]*files.File
}

// walk resolves the file nodes of a node and of what it holds, in
// document order; returns their files, once each.
func (r *fileResolver) walk(ctx context.Context, node map[string]any) ([]types.IDV7, error) {
	var ids []types.IDV7
	typ, _ := node["type"].(string)
	if typ == nodeImage || typ == nodeAttachment {
		id, err := r.resolve(ctx, BlockType(typ), node)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		child, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		childIDs, err := r.walk(ctx, child)
		if err != nil {
			return nil, err
		}
		for _, id := range childIDs {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// resolve checks a file node's file and stamps its metadata; returns the
// file.
func (r *fileResolver) resolve(ctx context.Context, t BlockType, node map[string]any) (types.IDV7, error) {
	attrs, _ := node["attrs"].(map[string]any)
	raw, _ := attrs[BlockFileAttr].(string)
	fileID, err := types.NewIDV7(raw)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("%w: attrs.%s is not a UUIDv7", ErrInvalidBlock, BlockFileAttr)
	}
	f, ok := r.cache[fileID]
	if !ok {
		f, err = r.i.files.Get(ctx, fileID, r.tx)
		if errors.Is(err, files.ErrNoSuchFile) {
			return types.IDV7{}, fmt.Errorf("%w: file %s does not exist", ErrInvalidBlock, fileID)
		}
		if err != nil {
			return types.IDV7{}, err
		}
		r.cache[fileID] = f
	}
	// A chat file is readable by its chat's members only: a document must
	// not expose it to the whole workspace.
	if f.Workspace() != r.workspace || f.Chat().Valid || f.Background() || f.ProfilePicture() || f.Emoji() {
		return types.IDV7{}, fmt.Errorf("%w: file %s does not exist", ErrInvalidBlock, fileID)
	}
	if !f.IsReady() {
		return types.IDV7{}, fmt.Errorf("%w: file %s has no content yet", ErrInvalidBlock, fileID)
	}
	meta, err := fileBlockMeta(t, attrs, f)
	if err != nil {
		return types.IDV7{}, err
	}
	maps.Copy(attrs, meta)
	return fileID, nil
}

// fileBlockMeta returns the attrs a file node carries for `f`. For an
// image it also validates the client-owned display attrs against the file
// (see [checkDisplayWidth]); those are left as sent.
func fileBlockMeta(t BlockType, attrs map[string]any, f *files.File) (map[string]any, error) {
	if t == BlockTypeAttachment {
		return map[string]any{
			attrName:     f.Name(),
			attrMimeType: f.MimeType(),
			attrSize:     f.SizeBytes(),
		}, nil
	}

	if !files.IsInlineSafe(f.MimeType()) {
		return nil, fmt.Errorf("%w: file %s is not an inline image", ErrInvalidBlock, f.ID())
	}
	width, height, ok := f.Dimensions()
	if !ok {
		return nil, fmt.Errorf("%w: file %s has no known dimensions", ErrInvalidBlock, f.ID())
	}
	if err := checkDisplayWidth(attrs[attrDisplayWidth], width); err != nil {
		return nil, err
	}
	return map[string]any{
		attrWidth:  width,
		attrHeight: height,
	}, nil
}

// checkDisplayWidth validates an image's `displayWidth`: when set it must
// be a positive integer no larger than the image's original width. Only an
// integer literal is accepted, so `1.5` and `1e3` are refused.
func checkDisplayWidth(value any, originalWidth int32) error {
	if value == nil {
		return nil
	}
	n, ok := value.(json.Number)
	if !ok {
		return fmt.Errorf("%w: attrs.%s must be a positive integer", ErrInvalidBlock, attrDisplayWidth)
	}
	displayWidth, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil || displayWidth <= 0 {
		return fmt.Errorf("%w: attrs.%s must be a positive integer", ErrInvalidBlock, attrDisplayWidth)
	}
	if displayWidth > int64(originalWidth) {
		return fmt.Errorf("%w: attrs.%s must not exceed the image's original width (%d)",
			ErrInvalidBlock, attrDisplayWidth, originalWidth)
	}
	return nil
}
