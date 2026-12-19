package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

func Test_GetDocument_Version(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	page := testPage()
	m.documents.On("AccessDocument", mock.Anything, mock.Anything, mock.Anything, page.ID, documents.LevelView).
		Return(page, documents.LevelEdit, nil).Once()
	m.documents.On("PageVersion", mock.Anything, page.ID, int32(0)).
		Return(int32(3), testPageBlocks(t, "## Plans\n\nShip it"), nil).Once()
	m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{}, nil).Once()

	var out mcp.Document
	res := call(t, h, "get_document", map[string]any{"document": page.ID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, int32(3), out.Version)
	assert.Equal(t, "## Plans\n\nShip it", out.Markdown)
	assert.True(t, out.CanEdit)
}

func Test_UpdateDocument(t *testing.T) {
	page := testPage()
	access := func(m *mocks) {
		m.documents.On("AccessDocument", mock.Anything, mock.Anything, mock.Anything, page.ID, documents.LevelEdit).
			Return(page, documents.LevelEdit, nil).Once()
	}
	current := func(t *testing.T, m *mocks) []documents.Block {
		blocks := testPageBlocks(t, "## Plans\n\nOld\n\n## Notes\n\nKeep")
		m.documents.On("PageVersion", mock.Anything, page.ID, int32(3)).Return(int32(3), blocks, nil).Once()
		m.documents.On("LinkBase", mock.Anything, mock.Anything).Return(documents.LinkBase{}, nil).Once()
		return blocks
	}

	t.Run("a section replaced, the rest kept as it was", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		access(m)
		blocks := current(t, m)
		m.documents.On("UpdatePage", mock.Anything, mock.MatchedBy(func(p documents.UpdatePageParams) bool {
			if p.Document != page.ID || p.Version != 3 || p.Name != nil || p.Blocks == nil || len(*p.Blocks) != 4 {
				return false
			}
			got := *p.Blocks
			// The headings and the other section are the page's blocks.
			return got[0].ID.IDV7 == blocks[0].ID && !got[1].ID.Valid && got[2].ID.IDV7 == blocks[2].ID &&
				got[3].ID.IDV7 == blocks[3].ID && *p.Actor == userID
		})).Return(page, int32(4), nil).Once()

		var out mcp.Document
		res := call(t, h, "update_document", map[string]any{
			"document": page.ID.String(), "version": 3,
			"edits": []map[string]any{{
				"action": "replace_section", "heading": "Plans", "markdown": "## Plans\n\nNew",
			}},
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, int32(4), out.Version)
		assert.Equal(t, &oauth.Target{Type: "document", ID: page.ID.String(), Label: "Spec"}, m.calls[0].Target)
	})

	t.Run("a rename alone reads no content", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		access(m)
		m.documents.On("UpdatePage", mock.Anything, mock.MatchedBy(func(p documents.UpdatePageParams) bool {
			return p.Name != nil && *p.Name == "Plan" && p.Blocks == nil && p.Version == 3
		})).Return(page, int32(3), nil).Once()

		res := call(t, h, "update_document", map[string]any{
			"document": page.ID.String(), "version": 3, "name": " Plan ",
		}, nil)
		require.False(t, res.IsError, toolText(res))
	})

	t.Run("an edit that cannot apply", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		access(m)
		current(t, m)

		res := call(t, h, "update_document", map[string]any{
			"document": page.ID.String(), "version": 3,
			"edits": []map[string]any{{"action": "remove_section", "heading": "Risks"}},
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), `edit 1: no heading reads "Risks"`)
	})

	t.Run("a page changed since", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		access(m)
		m.documents.On("UpdatePage", mock.Anything, mock.Anything).
			Return(documents.Document{}, int32(0), documents.ErrVersionConflict).Once()

		res := call(t, h, "update_document", map[string]any{
			"document": page.ID.String(), "version": 3, "name": "Plan",
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "read it again with get_document")
	})

	t.Run("members editing live", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		access(m)
		current(t, m)
		m.documents.On("UpdatePage", mock.Anything, mock.Anything).
			Return(documents.Document{}, int32(0), documents.ErrLiveEditing).Once()

		res := call(t, h, "update_document", map[string]any{
			"document": page.ID.String(), "version": 3, "markdown": "## Plans",
		}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "try again in a few minutes")
	})

	for name, args := range map[string]map[string]any{
		"no version":        {"version": 0, "name": "Plan"},
		"nothing to change": {"version": 3},
		"markdown and edits": {
			"version": 3, "markdown": "# A", "edits": []map[string]any{{"action": "remove_section", "heading": "A"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			args["document"] = page.ID.String()

			res := call(t, h, "update_document", args, nil)
			assert.True(t, res.IsError)
		})
	}
}

func Test_MoveDocument(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	page, folder := testPage(), types.NewIDV7Random()
	nf := types.NewNullIDV7FromIDV7(&folder)
	m.documents.On("AccessDocument", mock.Anything, mock.Anything, mock.Anything, page.ID, documents.LevelManage).
		Return(page, documents.LevelManage, nil).Once()
	m.documents.On("AccessFolder", mock.Anything, mock.Anything, mock.Anything, nf, documents.LevelEdit).
		Return(documents.LevelEdit, nil).Once()
	moved := page
	moved.Folder = nf
	m.documents.On("Move", mock.Anything, mock.Anything, page.ID, nf, documents.Position{}, &userID).
		Return(moved, nil).Once()

	var out mcp.Document
	res := call(t, h, "move_document", map[string]any{"document": page.ID.String(), "folder": folder.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, folder.String(), out.Folder)
}

func Test_DeleteDocument(t *testing.T) {
	t.Run("a page the user manages goes to the trash", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		page := testPage()
		m.documents.On("AccessDocument", mock.Anything, mock.Anything, mock.Anything, page.ID, documents.LevelManage).
			Return(page, documents.LevelManage, nil).Once()
		m.documents.On("Trash", mock.Anything, mock.Anything, page.ID, &userID).Return(nil).Once()

		var out mcp.DeleteDocumentOutput
		res := call(t, h, "delete_document", map[string]any{"document": page.ID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, mcp.DeleteDocumentOutput{Trashed: true, Document: page.ID.String()}, out)
	})

	t.Run("a page the user edits only", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		page := testPage()
		m.documents.On("AccessDocument", mock.Anything, mock.Anything, mock.Anything, page.ID, documents.LevelManage).
			Return(documents.Document{}, documents.LevelEdit, documents.ErrForbidden).Once()

		res := call(t, h, "delete_document", map[string]any{"document": page.ID.String()}, nil)
		assert.True(t, res.IsError)
		assert.Contains(t, toolText(res), "may not change")
	})
}

// testPage is a page named Spec.
func testPage() documents.Document {
	return documents.Document{ID: types.NewIDV7Random(), Profile: documents.ProfilePage, Name: "Spec"}
}

// testPageBlocks are the blocks of a page version reading markdown.
func testPageBlocks(t *testing.T, markdown string) []documents.Block {
	t.Helper()
	blocks, err := documents.ConvertMarkdown(t.Context(), markdown, documents.LinkBase{}, nil)
	require.NoError(t, err)
	out := make([]documents.Block, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, documents.Block{ID: types.NewIDV7Random(), BlockType: b.BlockType, Content: b.Content})
	}
	return out
}
