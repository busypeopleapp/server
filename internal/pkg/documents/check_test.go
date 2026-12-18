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

// blocksOf parses a ProseMirror doc into blocks.
func blocksOf(t *testing.T, doc string) []documents.NewBlock {
	t.Helper()
	blocks, err := documents.ParseProseMirror(json.RawMessage(doc))
	require.NoError(t, err)
	return blocks
}

func Test_CheckBlocks(t *testing.T) {
	id := types.NewIDV7Random().String()
	file := types.NewIDV7Random().String()

	valid := map[string]struct {
		profile documents.Profile
		doc     string
	}{
		"a paragraph with marks": {documents.ProfileComment, `{"type":"doc","content":[{"type":"paragraph",
			"content":[{"type":"text","text":"hi","marks":[{"type":"bold"},
			{"type":"link","attrs":{"href":"https://example.com","target":"_blank","rel":"noopener","class":null,"title":"Example"}}]}]}]}`},
		"nested lists": {documents.ProfileComment, `{"type":"doc","content":[{"type":"bulletList","content":[
			{"type":"listItem","content":[{"type":"paragraph"},{"type":"orderedList","attrs":{"start":3,"type":null},
			"content":[{"type":"listItem","content":[{"type":"paragraph"}]}]}]}]}]}`},
		"a callout with an image inside columns": {documents.ProfileTaskDescription, `{"type":"doc","content":[
			{"type":"columns","content":[{"type":"column","attrs":{"width":0.5},"content":[{"type":"callout",
			"attrs":{"variant":"tip","emoji":"💡"},"content":[{"type":"image","attrs":{"busypeople.file":"` + file + `",
			"alt":null,"title":null,"displayWidth":null}}]}]},{"type":"column","content":[{"type":"paragraph"}]}]}]}`},
		"a table with a widget and mentions": {documents.ProfilePage, `{"type":"doc","content":[
			{"type":"table","attrs":{"borders":"outer"},"content":[{"type":"tableRow","content":[{"type":"tableHeader",
			"attrs":{"colspan":1,"rowspan":1,"colwidth":[120],"align":"center","background":"blue"},"content":[{"type":"paragraph","content":[{"type":"mention",
			"attrs":{"kind":"task","id":"` + id + `"}},{"type":"dateMention","attrs":{"date":"2026-12-01",
			"time":"09:30","zone":"Europe/Paris"}}]}]}]}]},
			{"type":"widget","attrs":{"kind":"project.card","target":"` + id + `","config":{}}},
			{"type":"details","attrs":{"open":true},"content":[{"type":"detailsSummary","content":[
			{"type":"text","text":"More"}]},{"type":"detailsContent","content":[{"type":"paragraph"}]}]}]}`},
		"a to-do linked to a task and a code block": {documents.ProfileMilestoneDescription, `{"type":"doc",
			"content":[{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false,"task":"` + id + `"},
			"content":[{"type":"paragraph","content":[{"type":"text","text":"ship"}]}]}]},
			{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1"}]}]}`},
		"a table and a page link in a task description": {documents.ProfileTaskDescription, `{"type":"doc","content":[
			{"type":"table","attrs":{"borders":"all"},"content":[{"type":"tableRow","content":[{"type":"tableHeader",
			"attrs":{"align":"left","background":"gray"},"content":[{"type":"paragraph"}]},{"type":"tableCell",
			"content":[{"type":"paragraph"}]}]}]},
			{"type":"pageLink","attrs":{"document":"` + id + `"}}]}`},
		"a table and a page link in a milestone description": {documents.ProfileMilestoneDescription, `{"type":"doc",
			"content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell",
			"content":[{"type":"paragraph"}]}]}]},{"type":"pageLink","attrs":{"document":"` + id + `"}}]}`},
		"a custom emoji in a comment": {documents.ProfileComment, `{"type":"doc","content":[{"type":"paragraph",
			"content":[{"type":"text","text":"well done "},{"type":"customEmoji","attrs":{"shortcode":"party_parrot"}}]}]}`},
		"a code block in a comment": {documents.ProfileComment, `{"type":"doc","content":[
			{"type":"codeBlock","attrs":{"language":"text"},"content":[{"type":"text","text":"panic: boom"}]},
			{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph"},
			{"type":"codeBlock","content":[{"type":"text","text":"nested"}]}]}]}]}`},
		"a code block and a diagram in a task description": {
			documents.ProfileTaskDescription,
			`{"type":"doc","content":[
			{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1"}]},
			{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD"}}]}`,
		},
	}
	widget := func(kind, config string) string {
		return `{"type":"doc","content":[{"type":"widget","attrs":{"kind":"` + kind + `","target":"` + id +
			`","config":` + config + `}}]}`
	}
	valid["a task list widget with a filter"] = struct {
		profile documents.Profile
		doc     string
	}{documents.ProfilePage, widget("project.taskList", `{"filter":{"status":["`+id+`"],"sprint":[3,"current"],
		"assigned":true,"due":{"after":"2026-12-01","before":null},"completed":"show"},"order":"due_date",
		"orderDesc":false,"limit":20,"columns":["status","due"]}`)}
	valid["a task counts widget"] = struct {
		profile documents.Profile
		doc     string
	}{documents.ProfilePage, widget("project.taskCounts", `{"groupBy":"assignee","filter":{"due":"none"}}`)}
	valid["a diagram with a title and a description"] = struct {
		profile documents.Profile
		doc     string
	}{documents.ProfilePage, `{"type":"doc","content":[{"type":"diagram","attrs":{"kind":"mermaid",
		"source":"graph TD","title":"Flow","description":"How it goes"}}]}`}
	valid["titled code, math and table"] = struct {
		profile documents.Profile
		doc     string
	}{documents.ProfilePage, `{"type":"doc","content":[
		{"type":"codeBlock","attrs":{"title":"main.go","description":"Entry"}},
		{"type":"mathBlock","attrs":{"latex":"x","title":"T"}},
		{"type":"table","attrs":{"title":"T","description":"D"},"content":[{"type":"tableRow","content":[
			{"type":"tableCell","content":[{"type":"paragraph"}]}]}]}]}`}
	for name, tc := range valid {
		t.Run("accepts "+name, func(t *testing.T) {
			_, err := documents.CheckBlocks(tc.profile, blocksOf(t, tc.doc))
			require.NoError(t, err)
		})
	}

	invalid := map[string]struct {
		profile documents.Profile
		doc     string
		problem documents.ContentProblem
		path    string
	}{
		"a widget in a description": {documents.ProfileTaskDescription,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"task.card","target":"` + id +
				`","config":{}}}]}`,
			documents.ContentNotAllowed, "doc.content[0]"},
		"a table in a comment": {documents.ProfileComment,
			`{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell",
			"content":[{"type":"paragraph"}]}]}]}]}`,
			documents.ContentNotAllowed, "doc.content[0]"},
		"a page link in a comment": {documents.ProfileComment,
			`{"type":"doc","content":[{"type":"pageLink","attrs":{"document":"` + id + `"}}]}`,
			documents.ContentNotAllowed, "doc.content[0]"},
		"a custom emoji with colons": {documents.ProfileComment,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"customEmoji",
			"attrs":{"shortcode":":party:"}}]}]}`,
			documents.ContentInvalidAttr, "doc.content[0].content[0]"},
		"a heading in a comment": {documents.ProfileComment,
			`{"type":"doc","content":[{"type":"heading","attrs":{"level":1}}]}`,
			documents.ContentNotAllowed, "doc.content[0]"},
		"an attachment in a comment, nested": {documents.ProfileComment,
			`{"type":"doc","content":[{"type":"blockquote","content":[{"type":"attachment",
			"attrs":{"busypeople.file":"` + file + `"}}]}]}`,
			documents.ContentNotAllowed, "doc.content[0].content[0]"},
		"a comment mark in a description": {documents.ProfileTaskDescription,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x",
			"marks":[{"type":"comment","attrs":{"thread":"` + id + `"}}]}]}]}`,
			documents.ContentNotAllowed, "doc.content[0].content[0]"},
		"a list item not starting with a paragraph": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"bulletList","content":[{"type":"listItem",
			"content":[{"type":"horizontalRule"}]}]}]}`,
			documents.ContentInvalidChildren, "doc.content[0].content[0].content[0]"},
		"one column": {
			documents.ProfilePage,
			`{"type":"doc","content":[{"type":"columns","content":[{"type":"column","content":[{"type":"paragraph"}]}]}]}`,
			documents.ContentInvalidChildren,
			"doc.content[0]",
		},
		"a heading of level 4": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"heading","attrs":{"level":4}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a free cell colour": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell",
			"attrs":{"background":"#ff0000"},"content":[{"type":"paragraph"}]}]}]}]}`,
			documents.ContentInvalidAttr, "doc.content[0].content[0].content[0]"},
		"a card widget with settings": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"task.card","target":"` + id +
				`","config":{"limit":5}}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a task list widget above 50": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"task.taskList","target":"` + id +
				`","config":{"limit":51}}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"task counts without a grouping": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"project.taskCounts","target":"` + id +
				`","config":{}}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a repeated column": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"project.taskList","target":"` + id +
				`","config":{"columns":["due","due"]}}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"an unknown filter field": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"widget","attrs":{"kind":"project.taskList","target":"` + id +
				`","config":{"filter":{"priority":1}}}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"an unknown attribute": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","attrs":{"textAlign":"left"}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a javascript link": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x",
			"marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}]}`,
			documents.ContentInvalidAttr, "doc.content[0].content[0]"},
		"code with another mark": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"x",
			"marks":[{"type":"code"},{"type":"bold"}]}]}]}`,
			documents.ContentNotAllowed, "doc.content[0].content[0]"},
		"a mark in a code block": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"codeBlock","content":[{"type":"text","text":"x",
			"marks":[{"type":"bold"}]}]}]}`,
			documents.ContentNotAllowed, "doc.content[0].content[0]"},
		"an unknown node": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"emoji"}]}]}`,
			documents.ContentUnknownNode, "doc.content[0].content[0]"},
		"a merge request mention": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention",
			"attrs":{"kind":"mergeRequest","id":"` + id + `"}}]}]}`,
			documents.ContentInvalidAttr, "doc.content[0].content[0]"},
		"an empty text": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":""}]}]}`,
			documents.ContentInvalidText, "doc.content[0].content[0]"},
		"a diagram description too long": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD",
			"description":"` + strings.Repeat("x", 2001) + `"}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a paragraph with a title": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","attrs":{"title":"x"}}]}`,
			documents.ContentInvalidAttr, "doc.content[0]"},
		"a date in the wrong format": {documents.ProfilePage,
			`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"dateMention",
			"attrs":{"date":"01/12/2026"}}]}]}`,
			documents.ContentInvalidAttr, "doc.content[0].content[0]"},
	}
	for name, tc := range invalid {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := documents.CheckBlocks(tc.profile, blocksOf(t, tc.doc))
			var contentErr *documents.ContentError
			require.ErrorAs(t, err, &contentErr)
			assert.Equal(t, tc.problem, contentErr.Problem)
			assert.Equal(t, tc.path, contentErr.Path)
		})
	}

	t.Run("gives block nodes ids, and fresh ones to duplicates", func(t *testing.T) {
		blocks := blocksOf(t, `{"type":"doc","content":[
			{"type":"paragraph","attrs":{"busypeople.id":"`+id+`"}},
			{"type":"bulletList","attrs":{"busypeople.id":"`+id+`"},"content":[{"type":"listItem",
			"content":[{"type":"paragraph","attrs":{"busypeople.id":"`+id+`"}}]}]}]}`)
		out, err := documents.CheckBlocks(documents.ProfilePage, blocks)
		require.NoError(t, err)
		require.Len(t, out, 2)
		assert.Equal(t, id, out[0].ID.IDV7.String())
		assert.NotEqual(t, id, out[1].ID.IDV7.String())

		var list struct {
			Attrs   map[string]string `json:"attrs"`
			Content []struct {
				Attrs   map[string]string `json:"attrs"`
				Content []struct {
					Attrs map[string]string `json:"attrs"`
				} `json:"content"`
			} `json:"content"`
		}
		require.NoError(t, json.Unmarshal(out[1].Content, &list))
		ids := map[string]bool{
			id:                                true,
			list.Attrs[documents.BlockIDAttr]: true,
		}
		item := list.Content[0].Attrs[documents.BlockIDAttr]
		paragraph := list.Content[0].Content[0].Attrs[documents.BlockIDAttr]
		assert.NotEmpty(t, item)
		assert.NotEmpty(t, paragraph)
		assert.False(t, ids[item])
		assert.False(t, ids[paragraph])
		assert.Equal(t, out[1].ID.IDV7.String(), list.Attrs[documents.BlockIDAttr])
	})
}
