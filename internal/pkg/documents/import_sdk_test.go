package documents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/integration"
	"busypeople.tech/server/pkg/types"
)

// The Markdown and the comments the integration SDK writes are read as files,
// whatever their names hold.
func Test_ConvertMarkdown_SDKFiles(t *testing.T) {
	id := types.NewIDV7Random().String()
	resolver := fakeResolver{files: map[string]bool{id: true}, emoji: map[string]bool{"cat": true}}
	type node struct {
		Type  string `json:"type"`
		Attrs struct {
			File string `json:"busypeople.file"`
			Alt  string `json:"alt"`
			Name string `json:"name"`
		} `json:"attrs"`
	}
	for _, name := range []string{
		"A cat", "", "report_v2 [final] (1).pdf", `a\b`, "![x](file:y)", "**a** _b_ ~~c~~ ==d== `e`",
		"$x^2$ and $$y$$", ":cat: <@" + id + ">", "<u>a</u> &amp; &lt; <!-- x -->",
		"https://example.com www.example.com me@example.com", "{task=#1} {width=3}", "# été 日本 🎉", "[TOC]",
	} {
		t.Run(name, func(t *testing.T) {
			blocks, err := documents.ConvertMarkdown(t.Context(),
				"Before"+integration.ImageMarkdown(id, name)+integration.AttachmentMarkdown(id, name)+"After",
				documents.LinkBase{}, resolver)
			require.NoError(t, err)
			require.Len(t, blocks, 4)
			var image, attachment node
			require.NoError(t, json.Unmarshal(blocks[1].Content, &image))
			require.NoError(t, json.Unmarshal(blocks[2].Content, &attachment))
			assert.Equal(t, "image", image.Type)
			assert.Equal(t, id, image.Attrs.File)
			assert.Equal(t, name, image.Attrs.Alt)
			assert.Equal(t, "attachment", attachment.Type)
			assert.Equal(t, id, attachment.Attrs.File)
			assert.Equal(t, name, attachment.Attrs.Name)

			// Still files, read back from what the server writes.
			again, err := documents.ConvertMarkdown(t.Context(),
				documents.BlockMarkdownLinks(blocks[1].Content, documents.LinkBase{})+"\n\n"+
					documents.BlockMarkdownLinks(blocks[2].Content, documents.LinkBase{}),
				documents.LinkBase{}, resolver)
			require.NoError(t, err)
			require.Len(t, again, 2)
			for n, block := range again {
				var got node
				require.NoError(t, json.Unmarshal(block.Content, &got))
				assert.Equal(t, []string{"image", "attachment"}[n], got.Type)
				assert.Equal(t, id, got.Attrs.File)
			}
		})
	}
}
