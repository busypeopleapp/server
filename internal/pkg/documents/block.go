package documents

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxBlocksPerVersion caps the number of block rows materialized
	// in a single CreateVersion call. Picked to stay well below
	// pgx's parameter-list limit and to keep a single save bounded
	// regardless of editor behavior; bump if you actually hit it.
	MaxBlocksPerVersion = 5000

	// BlockIDAttr is the key under a ProseMirror node's `attrs` map
	// that carries our per-block identity.
	BlockIDAttr = "busypeople.id"
)

// ErrInvalidBlock is returned by [Instance.CreateVersion] when the
// caller's block list violates a structural invariant (empty content,
// invalid block_type, too many blocks).
var ErrInvalidBlock = errors.New("invalid document block")

// BlockType re-exports the generated enum so callers don't have to
// import the repository package directly.
type BlockType = repository.DocumentBlockType

// Block-type constants re-exported for ergonomic call sites.
const (
	BlockTypeParagraph      = repository.DocumentBlockTypeParagraph
	BlockTypeHeading        = repository.DocumentBlockTypeHeading
	BlockTypeBlockquote     = repository.DocumentBlockTypeBlockquote
	BlockTypeBulletList     = repository.DocumentBlockTypeBulletList
	BlockTypeOrderedList    = repository.DocumentBlockTypeOrderedList
	BlockTypeListItem       = repository.DocumentBlockTypeListItem
	BlockTypeCodeBlock      = repository.DocumentBlockTypeCodeBlock
	BlockTypeHardBreak      = repository.DocumentBlockTypeHardBreak
	BlockTypeHorizontalRule = repository.DocumentBlockTypeHorizontalRule
	BlockTypeImage          = repository.DocumentBlockTypeImage
	BlockTypeAttachment     = repository.DocumentBlockTypeAttachment
)

// Block is a flat read-model for a `documents_blocks` row plus its
// position within a version (`Order`, populated when the block is
// loaded via [Instance.GetVersionBlocks]).
type Block struct {
	ID          types.IDV7
	BlockType   BlockType
	Content     []byte
	TextContent *string
	CreatedBy   types.NullIDV7
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// File is the file an `image` / `attachment` block embeds. It is
	// invalid for every other block type, and for a file block whose
	// file has since been deleted.
	File types.NullIDV7
	// Order is the position of the block within its containing
	// version, zero-based. Populated only on reads through the
	// version→blocks join; freshly-inserted Blocks leave it at 0.
	Order int32
}

// NewBlock describes a block to be inserted as part of a version
// snapshot. `Content` carries the structured ProseMirror node; the
// `text_content` column is derived from it via [BlockMarkdown] at
// insert time, so callers don't pass plaintext separately.
//
// `ID` is the caller-supplied block identity coming from the
// ProseMirror node's `attrs[BlockIDAttr]` field. It is optional:
//   - When zero, [Instance.CreateVersion] assigns a fresh UUIDv7 and
//     injects it back into `Content` before insertion.
//   - When set and matching a block id from the previous version,
//     CreateVersion either reuses the row (Markdown and content
//     unchanged) or inserts a new row with a fresh id (anything changed). Either way the
//     resolved id ends up in the stored `Content` so the next read
//     surfaces it inside the ProseMirror JSON.
//   - When set but unknown to the previous version (stale paste from
//     another doc), the supplied id is kept and inserted as-is.
//
// `image` and `attachment` blocks reference a file through
// `attrs[BlockFileAttr]`; CreateVersion validates it and writes the
// file's metadata into the attrs (see [Instance.resolveFileBlocks]).
type NewBlock struct {
	ID        types.NullIDV7
	BlockType BlockType
	Content   json.RawMessage

	// file is resolved from `attrs[BlockFileAttr]` by CreateVersion, for a
	// top-level file block; files are every file the block references, at
	// any depth.
	file  types.NullIDV7
	files []types.IDV7
	// givenID tells the block kept the id its caller gave it, rather than
	// one [CheckBlocks] generated.
	givenID bool
}

func validateNewBlocks(blocks []NewBlock) error {
	if len(blocks) > MaxBlocksPerVersion {
		return fmt.Errorf("%w: too many blocks (%d > %d)",
			ErrInvalidBlock, len(blocks), MaxBlocksPerVersion)
	}
	for i, b := range blocks {
		if !b.BlockType.Valid() {
			return fmt.Errorf("%w: block %d has invalid type %q",
				ErrInvalidBlock, i, b.BlockType)
		}
		if len(b.Content) == 0 {
			return fmt.Errorf("%w: block %d has empty content", ErrInvalidBlock, i)
		}
	}
	return nil
}

// Diff actions stored under `documents_versions.diff` — one of
// `create` / `update` / `delete` per affected block id.
const (
	diffActionCreate = "create"
	diffActionUpdate = "update"
	diffActionDelete = "delete"
)

// blockDiff is the per-block payload of the version diff. `From` is
// populated on `update` / `delete`, `To` on `create` / `update`.
// Pointers are used so an empty-string text (a paragraph edited to
// blank) is still distinguishable from "field not applicable".
type blockDiff struct {
	Action string  `json:"action"`
	From   *string `json:"from,omitempty"`
	To     *string `json:"to,omitempty"`
}

// resolveBlocksAndDiff produces the per-block id assignment and the
// version diff against `prev`.
//
// Inputs are the incoming blocks (carrying optional supplied ids) and
// the ordered slice of the previous version's blocks. Outputs:
//
//   - `resolved`: a copy of `incoming` where every block's `ID` is
//     populated with the final id to store in `documents_blocks` and
//     `Content` has been rewritten so the same id appears in the
//     ProseMirror JSON.
//   - `reusedRowByIdx[i]`: when non-nil, the i-th block reuses an
//     existing row id (no insert needed). The caller links the row
//     to the new version directly.
//   - `diff`: the version diff payload (JSON object). Empty diffs
//     are encoded as `{}` so the column stays NOT NULL.
//
// Matching rule: the supplied `ID` on each incoming block is the only
// key used to align with `prev`. Position is irrelevant.
func resolveBlocksAndDiff(
	incoming []NewBlock,
	prev []Block,
) ([]NewBlock, []*types.IDV7, json.RawMessage, error) {
	prevByID := make(map[types.IDV7]Block, len(prev))
	for _, b := range prev {
		prevByID[b.ID] = b
	}
	matchedPrev := make(map[types.IDV7]struct{}, len(prev))

	resolved := make([]NewBlock, len(incoming))
	reuse := make([]*types.IDV7, len(incoming))
	diff := make(map[string]blockDiff, len(incoming))

	for idx, b := range incoming {
		out, reused, entry, err := resolveBlockAgainstPrev(b, prevByID, matchedPrev)
		if err != nil {
			return nil, nil, nil, err
		}
		resolved[idx] = out
		reuse[idx] = reused
		if entry != nil {
			diff[entry.key] = entry.payload
		}
	}

	// Previous-version blocks not referenced by any incoming block
	// become delete entries.
	for _, p := range prev {
		if _, ok := matchedPrev[p.ID]; ok {
			continue
		}
		from := BlockMarkdown(p.Content)
		diff[p.ID.String()] = blockDiff{Action: diffActionDelete, From: &from}
	}

	payload, err := json.Marshal(diff)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to encode document diff: %w", err)
	}
	return resolved, reuse, payload, nil
}

// diffEntry pairs a block id with its diff payload.
type diffEntry struct {
	key     string
	payload blockDiff
}

// resolveBlockAgainstPrev resolves one incoming block. Returns the
// rewritten block, an optional reuse hint (non-nil row id when the
// existing row can be linked as-is) and an optional diff entry.
//
// Markdown rendition of both sides is derived from the block's JSON
// content via [BlockMarkdown] so the diff text matches what is
// stored in `documents_blocks.text_content` (which is computed from
// the same input on insert).
func resolveBlockAgainstPrev(
	b NewBlock,
	prevByID map[types.IDV7]Block,
	matchedPrev map[types.IDV7]struct{},
) (NewBlock, *types.IDV7, *diffEntry, error) {
	newText := BlockMarkdown(b.Content)

	if b.ID.Valid {
		if prevBlock, ok := prevByID[b.ID.IDV7]; ok {
			matchedPrev[b.ID.IDV7] = struct{}{}
			return resolveMatched(b, prevBlock, newText)
		}
	}
	return resolveAdded(b, newText)
}

// resolveMatched handles a block whose supplied id is in the prev
// version: reuse the row when the block is unchanged, otherwise insert
// a new row with a fresh server id and emit an `update` diff entry
// carrying both `from` (prev text) and `to` (new text).
//
// A block is unchanged only when both its Markdown and its JSON content
// are (see [sameBlockContent]). The Markdown alone misses attrs it does
// not render, such as an image's `displayWidth`: such an edit still gets
// a new row and an `update` entry, whose `from` and `to` are then equal.
func resolveMatched(b NewBlock, prev Block, newText string) (NewBlock, *types.IDV7, *diffEntry, error) {
	prevText := BlockMarkdown(prev.Content)
	if prevText == newText && sameBlockContent(prev.Content, b.Content) {
		reuseID := prev.ID
		return b, &reuseID, nil, nil
	}
	newID := types.NewIDV7Random()
	rewritten, err := injectBlockID(b.Content, newID)
	if err != nil {
		return NewBlock{}, nil, nil, err
	}
	out := b
	out.ID = types.NewNullIDV7FromIDV7(&newID)
	out.Content = rewritten
	return out, nil, &diffEntry{
		key:     newID.String(),
		payload: blockDiff{Action: diffActionUpdate, From: &prevText, To: &newText},
	}, nil
}

// sameBlockContent reports whether two ProseMirror nodes hold the same
// content. The comparison is canonical, so key order and whitespace are
// ignored: stored content comes back from JSONB, which reorders keys.
// `attrs[BlockIDAttr]` is ignored too, since a reused row and the
// incoming node may disagree on it (a legacy row predates the attr), and
// an `attrs` object left empty by that removal counts as absent.
//
// Server-stamped file attrs need no special case: CreateVersion stamps
// them on incoming blocks before this comparison, and the stored content
// was stamped the same way when it was written.
//
// Content that does not decode never compares equal, so it is stored
// rather than silently dropped.
func sameBlockContent(a, b []byte) bool {
	ca, ok := canonicalBlockContent(a)
	if !ok {
		return false
	}
	cb, ok := canonicalBlockContent(b)
	if !ok {
		return false
	}
	return jsonEqual(ca, cb)
}

// canonicalBlockContent decodes a node for [sameBlockContent], dropping
// its block id.
func canonicalBlockContent(content []byte) (any, bool) {
	var node any
	if err := json.Unmarshal(content, &node); err != nil {
		return nil, false
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return node, true
	}
	if attrs, isObject := obj["attrs"].(map[string]any); isObject {
		delete(attrs, BlockIDAttr)
		if len(attrs) == 0 {
			delete(obj, "attrs")
		}
	}
	return obj, true
}

// jsonEqual reports whether two values decoded by [json.Unmarshal] into
// `any` are structurally equal. Only the types such decoding produces
// are handled (objects, arrays, strings, numbers, booleans and null);
// any other type never compares equal. Object key order is irrelevant.
func jsonEqual(a, b any) bool {
	switch va := a.(type) {
	case nil:
		return b == nil
	case bool:
		vb, ok := b.(bool)
		return ok && va == vb
	case float64:
		vb, ok := b.(float64)
		return ok && va == vb
	case string:
		vb, ok := b.(string)
		return ok && va == vb
	case []any:
		vb, ok := b.([]any)
		return ok && jsonArrayEqual(va, vb)
	case map[string]any:
		vb, ok := b.(map[string]any)
		return ok && jsonObjectEqual(va, vb)
	default:
		return false
	}
}

// jsonArrayEqual reports whether two decoded JSON arrays are equal
// element by element (see [jsonEqual]).
func jsonArrayEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !jsonEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

// jsonObjectEqual reports whether two decoded JSON objects hold the same
// keys with equal values (see [jsonEqual]).
func jsonObjectEqual(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, exists := b[k]
		if !exists || !jsonEqual(av, bv) {
			return false
		}
	}
	return true
}

// resolveAdded handles a block that has no match in the prev version
// (missing id, or a stale supplied id). The supplied id is kept when
// valid; otherwise the server generates one. Emits a `create` diff
// entry carrying `to` (new text) under the resolved id.
func resolveAdded(b NewBlock, newText string) (NewBlock, *types.IDV7, *diffEntry, error) {
	finalID := b.ID.IDV7
	if !b.ID.Valid {
		finalID = types.NewIDV7Random()
	}
	rewritten, err := injectBlockID(b.Content, finalID)
	if err != nil {
		return NewBlock{}, nil, nil, err
	}
	out := b
	out.ID = types.NewNullIDV7FromIDV7(&finalID)
	out.Content = rewritten
	return out, nil, &diffEntry{
		key:     finalID.String(),
		payload: blockDiff{Action: diffActionCreate, To: &newText},
	}, nil
}

// injectBlockID rewrites a ProseMirror top-level node's JSON so its
// `attrs[BlockIDAttr]` field reflects the resolved block id.
// Idempotent: when the existing attr already matches `id` the input
// is returned unchanged so the caller's JSON formatting (key order,
// whitespace, other attrs) is preserved — important on the read path
// where we don't want a transparent normalization to mutate stored
// bytes. Existing mismatching values are overwritten; other attrs
// and node fields are preserved verbatim modulo lexicographic key
// ordering imposed by `encoding/json` on map marshalling.
func injectBlockID(content json.RawMessage, id types.IDV7) (json.RawMessage, error) {
	if alreadyHasBlockID(content, id) {
		return content, nil
	}
	return setBlockAttrs(content, map[string]any{BlockIDAttr: id.String()})
}

// setBlockAttrs rewrites a ProseMirror top-level node's JSON so each
// key of `values` is set under its `attrs` map, overwriting existing
// values. Other attrs and node fields are preserved verbatim modulo
// lexicographic key ordering imposed by `encoding/json` on map
// marshalling.
func setBlockAttrs(content json.RawMessage, values map[string]any) (json.RawMessage, error) {
	var node map[string]json.RawMessage
	if err := json.Unmarshal(content, &node); err != nil {
		return nil, fmt.Errorf("%w: block content must be a JSON object: %w", ErrInvalidBlock, err)
	}
	if node == nil {
		node = make(map[string]json.RawMessage, 1)
	}
	var attrs map[string]json.RawMessage
	if rawAttrs, ok := node["attrs"]; ok && len(rawAttrs) > 0 {
		if err := json.Unmarshal(rawAttrs, &attrs); err != nil {
			return nil, fmt.Errorf("%w: block attrs must be a JSON object: %w", ErrInvalidBlock, err)
		}
	}
	if attrs == nil {
		attrs = make(map[string]json.RawMessage, len(values))
	}
	for key, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("failed to encode block attr %q: %w", key, err)
		}
		attrs[key] = encoded
	}

	encodedAttrs, err := json.Marshal(attrs)
	if err != nil {
		return nil, fmt.Errorf("failed to encode block attrs: %w", err)
	}
	node["attrs"] = encodedAttrs
	return json.Marshal(node)
}

// alreadyHasBlockID returns true when the JSON object in `content`
// has `attrs[BlockIDAttr]` equal to `id.String()`. Used as the
// fast-path in [injectBlockID]; on the read side this avoids a
// round-trip rewrite for blocks that were inserted with the right id
// already baked into their attrs.
func alreadyHasBlockID(content json.RawMessage, id types.IDV7) bool {
	var probe struct {
		Attrs map[string]string `json:"attrs"`
	}
	if err := json.Unmarshal(content, &probe); err != nil {
		return false
	}
	return probe.Attrs[BlockIDAttr] == id.String()
}

func pgTextToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}
