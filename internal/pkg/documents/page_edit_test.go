package documents_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

const editedPage = "# Title\n\nIntro\n\n## Plans\n\nOld plan\n\n### Detail\n\nDeep\n\n## Notes\n\nKeep me"

func Test_EditPage_Sections(t *testing.T) {
	tests := []struct {
		name  string
		edits []documents.PageEdit
		want  string
		// kept are the blocks of the page kept as they were, by Markdown.
		kept []string
	}{
		{
			name: "replace_section stops at the next heading of its level",
			edits: []documents.PageEdit{{
				Action: documents.EditReplaceSection, Heading: "Plans", Markdown: "## Plans\n\nNew plan",
			}},
			want: "# Title\n\nIntro\n\n## Plans\n\nNew plan\n\n## Notes\n\nKeep me",
			kept: []string{"# Title", "Intro", "## Plans", "## Notes", "Keep me"},
		},
		{
			name:  "replace_section with no Markdown removes it",
			edits: []documents.PageEdit{{Action: documents.EditReplaceSection, Heading: "### Detail"}},
			want:  "# Title\n\nIntro\n\n## Plans\n\nOld plan\n\n## Notes\n\nKeep me",
			kept:  []string{"# Title", "Intro", "## Plans", "Old plan", "## Notes", "Keep me"},
		},
		{
			name:  "remove_section",
			edits: []documents.PageEdit{{Action: documents.EditRemoveSection, Heading: "Notes"}},
			want:  "# Title\n\nIntro\n\n## Plans\n\nOld plan\n\n### Detail\n\nDeep",
			kept:  []string{"# Title", "Intro", "## Plans", "Old plan", "### Detail", "Deep"},
		},
		{
			name: "insert_section goes after the section",
			edits: []documents.PageEdit{{
				Action: documents.EditInsertSection, Heading: "Plans", Markdown: "## Risks\n\nNone",
			}},
			want: "# Title\n\nIntro\n\n## Plans\n\nOld plan\n\n### Detail\n\nDeep\n\n## Risks\n\nNone\n\n## Notes\n\nKeep me",
			kept: []string{"# Title", "Intro", "## Plans", "Old plan", "### Detail", "Deep", "## Notes", "Keep me"},
		},
		{
			name:  "insert_section without a heading appends",
			edits: []documents.PageEdit{{Action: documents.EditInsertSection, Markdown: "## End"}},
			want:  editedPage + "\n\n## End",
			kept:  []string{"# Title", "Intro", "## Plans", "Old plan", "### Detail", "Deep", "## Notes", "Keep me"},
		},
		{
			name: "replace_text converts again the blocks it spans only",
			edits: []documents.PageEdit{{
				Action: documents.EditReplaceText, Find: "plan\n\n### Detail\n\nDeep", Markdown: "plan, deeper",
			}},
			want: "# Title\n\nIntro\n\n## Plans\n\nOld plan, deeper\n\n## Notes\n\nKeep me",
			kept: []string{"# Title", "Intro", "## Plans", "## Notes", "Keep me"},
		},
		{
			name: "edits apply in order, each to what the ones before left",
			edits: []documents.PageEdit{
				{Action: documents.EditReplaceText, Find: "Old plan", Markdown: "Plan B"},
				{Action: documents.EditRemoveSection, Heading: "## Plans"},
			},
			want: "# Title\n\nIntro\n\n## Notes\n\nKeep me",
			kept: []string{"# Title", "Intro", "## Notes", "Keep me"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current := pageBlocks(t, editedPage)
			got, err := documents.EditPage(current, tt.edits, renderBlock, convertMarkdown(t))
			require.NoError(t, err)
			assert.Equal(t, tt.want, renderNew(got))
			assert.ElementsMatch(t, tt.kept, keptBlocks(current, got))
		})
	}
}

func Test_EditPage_Refused(t *testing.T) {
	tests := []struct {
		name  string
		page  string
		edits []documents.PageEdit
		want  string
	}{
		{
			name:  "a missing heading",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: documents.EditRemoveSection, Heading: "Plan"}},
			want:  `edit 1: no heading reads "Plan"`,
		},
		{
			name:  "a heading at another level",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: documents.EditRemoveSection, Heading: "### Plans"}},
			want:  `edit 1: no heading reads "### Plans"`,
		},
		{
			name:  "headings of the same text",
			page:  "## Plans\n\nA\n\n### Plans\n\nB",
			edits: []documents.PageEdit{{Action: documents.EditRemoveSection, Heading: "Plans"}},
			want:  `edit 1: 2 headings read "Plans": give their level too (## Plans), or use replace_text`,
		},
		{
			name:  "headings of the same text and level",
			page:  "## Plans\n\nA\n\n## Plans\n\nB",
			edits: []documents.PageEdit{{Action: documents.EditRemoveSection, Heading: "## Plans"}},
			want:  `edit 1: 2 headings read "## Plans": use replace_text`,
		},
		{
			name: "the second edit, the first applied",
			page: editedPage,
			edits: []documents.PageEdit{
				{Action: documents.EditRemoveSection, Heading: "Notes"},
				{Action: documents.EditReplaceSection, Heading: "Notes", Markdown: "## Notes"},
			},
			want: `edit 2: no heading reads "Notes"`,
		},
		{
			name:  "text not in the page",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: documents.EditReplaceText, Find: "Plan B"}},
			want:  "edit 1: the text to find is not in the page, as get_document reads it in Markdown",
		},
		{
			name:  "text in the page twice",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: documents.EditReplaceText, Find: "De"}},
			want:  "edit 1: the text to find occurs 2 times: give more of the text around it",
		},
		{
			name:  "an empty section to insert",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: documents.EditInsertSection, Heading: "Plans"}},
			want:  "edit 1: give the Markdown of the section to insert",
		},
		{
			name:  "an unknown action",
			page:  editedPage,
			edits: []documents.PageEdit{{Action: "rewrite"}},
			want:  `edit 1: unknown action "rewrite"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := documents.EditPage(pageBlocks(t, tt.page), tt.edits, renderBlock, convertMarkdown(t))
			require.ErrorIs(t, err, documents.ErrInvalidEdit)
			assert.EqualError(t, err, tt.want)
		})
	}
}

func Test_ReplacePage(t *testing.T) {
	current := pageBlocks(t, "# Title\n\nIntro\n\nOld")
	// A comment mark Markdown does not carry: the block written as it was
	// keeps it.
	marked := `{"type":"paragraph","content":[{"type":"text","text":"Intro","marks":[{"type":"comment",` +
		`"attrs":{"thread":"` + types.NewIDV7Random().String() + `"}}]}]}`
	current[1].Content = []byte(marked)

	got, err := documents.ReplacePage(current, "# Title\n\nIntro\n\nNew", renderBlock, convertMarkdown(t))
	require.NoError(t, err)
	assert.Equal(t, "# Title\n\nIntro\n\nNew", renderNew(got))
	assert.ElementsMatch(t, []string{"# Title", "Intro"}, keptBlocks(current, got))
	assert.JSONEq(t, marked, string(got[1].Content))
}

// pageBlocks are the blocks of a version reading markdown.
func pageBlocks(t *testing.T, markdown string) []documents.Block {
	t.Helper()
	blocks, err := documents.ConvertMarkdown(t.Context(), markdown, documents.LinkBase{}, nil)
	require.NoError(t, err)
	out := make([]documents.Block, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, documents.Block{ID: types.NewIDV7Random(), BlockType: b.BlockType, Content: b.Content})
	}
	return out
}

func convertMarkdown(t *testing.T) documents.MarkdownConverter {
	return func(markdown string) ([]documents.NewBlock, error) {
		return documents.ConvertMarkdown(t.Context(), markdown, documents.LinkBase{}, nil)
	}
}

func renderBlock(content json.RawMessage) string {
	return documents.BlockMarkdownLinks(content, documents.LinkBase{})
}

func renderNew(blocks []documents.NewBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		parts = append(parts, renderBlock(b.Content))
	}
	return strings.Join(parts, "\n\n")
}

// keptBlocks are the Markdown of the blocks of current that blocks keep,
// with their id and content.
func keptBlocks(current []documents.Block, blocks []documents.NewBlock) []string {
	var out []string
	for _, b := range blocks {
		for _, c := range current {
			if b.ID.Valid && b.ID.IDV7 == c.ID && string(b.Content) == string(c.Content) {
				out = append(out, renderBlock(c.Content))
			}
		}
	}
	return out
}
