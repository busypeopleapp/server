package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/documents"
)

func Test_BlockMarkdown(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "image with alt",
			in:   `{"type":"image","attrs":{"busypeople.file":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","alt":"a cat","width":640}}`,
			want: "![a cat](file:0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b)",
		},
		{
			name: "image with title",
			in:   `{"type":"image","attrs":{"busypeople.file":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","title":"Fig. 1"}}`,
			want: `![](file:0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b "Fig. 1")`,
		},
		{
			name: "attachment",
			in:   `{"type":"attachment","attrs":{"busypeople.file":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","name":"report.pdf"}}`,
			want: "[report.pdf](file:0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b)",
		},
		{
			name: "underline, highlight and a comment thread",
			in: `{"type":"paragraph","content":[{"type":"text","text":"key","marks":[{"type":"underline"},
				{"type":"highlight","attrs":{"color":"yellow"}},{"type":"comment","attrs":{"thread":"t"}}]}]}`,
			want: "<u>==key==</u>",
		},
		{
			name: "mentions, a date and inline math",
			in: `{"type":"paragraph","content":[{"type":"mention","attrs":{"kind":"member","id":"u1"}},
				{"type":"text","text":" on "},{"type":"mention","attrs":{"kind":"task","id":"t1"}},
				{"type":"text","text":" by "},{"type":"dateMention","attrs":{"date":"2026-12-01","time":"09:30","zone":null}},
				{"type":"text","text":" "},{"type":"mathInline","attrs":{"latex":"x^2"}}]}`,
			want: "[@member](member:u1) on [$task](task:t1) by 2026-12-01 09:30 $x^2$",
		},
		{
			name: "custom emoji",
			in: `{"type":"paragraph","content":[{"type":"text","text":"ship it "},
				{"type":"customEmoji","attrs":{"shortcode":"party_parrot"}}]}`,
			want: "ship it :party_parrot:",
		},
		{
			name: "to-do list",
			in: `{"type":"taskList","content":[
				{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]},
				{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"todo"}]}]}]}`,
			want: "- [x] done\n- [ ] todo",
		},
		{
			name: "table",
			in: `{"type":"table","content":[
				{"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"A"}]}]},
					{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"B|C"}]}]}]},
				{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]},
					{"type":"paragraph","content":[{"type":"text","text":"2"}]}]},{"type":"tableCell","content":[{"type":"paragraph"}]}]}]}`,
			want: "| A | B\\|C |\n| --- | --- |\n| 1<br>2 |  |",
		},
		{
			name: "callout",
			in: `{"type":"callout","attrs":{"variant":"tip","emoji":"💡"},"content":[
				{"type":"paragraph","content":[{"type":"text","text":"Use it"}]}]}`,
			want: "> [!TIP] 💡\n> Use it",
		},
		{
			name: "details",
			in: `{"type":"details","content":[{"type":"detailsSummary","content":[{"type":"text","text":"More"}]},
				{"type":"detailsContent","content":[{"type":"paragraph","content":[{"type":"text","text":"Hidden"}]}]}]}`,
			want: "<details>\n<summary>More</summary>\n\nHidden\n\n</details>",
		},
		{
			name: "math block",
			in:   `{"type":"mathBlock","attrs":{"latex":"e=mc^2"}}`,
			want: "$$\ne=mc^2\n$$",
		},
		{
			name: "table of contents",
			in:   `{"type":"tableOfContents","attrs":{"maxLevel":2}}`,
			want: "[TOC]",
		},
		{
			name: "diagram",
			in:   `{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD"}}`,
			want: "```mermaid\ngraph TD\n```",
		},
		{
			name: "diagram with a title and a description",
			in:   `{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD","title":"Flow","description":"How it goes"}}`,
			want: "**Flow**\n\n```mermaid\ngraph TD\n```\n\nHow it goes",
		},
		{
			name: "code with a title and a description",
			in:   `{"type":"codeBlock","attrs":{"language":"go","title":"main.go","description":"Entry"},"content":[{"type":"text","text":"x"}]}`,
			want: "**main.go**\n\n```go\nx\n```\n\nEntry",
		},
		{
			name: "embeds and widgets",
			in:   `{"type":"widget","attrs":{"kind":"project.taskList","target":"p1","config":{}}}`,
			want: "[project.taskList](project:p1)",
		},
		{
			name: "event card on an occurrence",
			in:   `{"type":"eventCard","attrs":{"event":"e1","occurrence":"2026-12-08T09:00:00Z"}}`,
			want: "[event](event:e1/2026-12-08T09:00:00Z)",
		},
		{
			name: "plain paragraph",
			in:   `{"type":"paragraph","content":[{"type":"text","text":"hello"}]}`,
			want: "hello",
		},
		{
			name: "paragraph with bold + italic marks",
			in: `{"type":"paragraph","content":[
				{"type":"text","text":"hi "},
				{"type":"text","marks":[{"type":"bold"}],"text":"world"},
				{"type":"text","text":" and "},
				{"type":"text","marks":[{"type":"italic"}],"text":"you"}
			]}`,
			want: "hi **world** and _you_",
		},
		{
			name: "nested bold+italic on the same text",
			in: `{"type":"paragraph","content":[
				{"type":"text","marks":[{"type":"bold"},{"type":"italic"}],"text":"both"}
			]}`,
			want: "**_both_**",
		},
		{
			name: "code mark",
			in: `{"type":"paragraph","content":[
				{"type":"text","marks":[{"type":"code"}],"text":"x"}
			]}`,
			want: "`x`",
		},
		{
			name: "strike mark",
			in: `{"type":"paragraph","content":[
				{"type":"text","marks":[{"type":"strike"}],"text":"out"}
			]}`,
			want: "~~out~~",
		},
		{
			name: "link mark with href",
			in: `{"type":"paragraph","content":[
				{"type":"text","marks":[{"type":"link","attrs":{"href":"https://x.test"}}],"text":"site"}
			]}`,
			want: "[site](https://x.test)",
		},
		{
			name: "heading level 3",
			in: `{"type":"heading","attrs":{"level":3},"content":[
				{"type":"text","text":"title"}
			]}`,
			want: "### title",
		},
		{
			name: "heading defaults to level 1 when missing",
			in: `{"type":"heading","content":[
				{"type":"text","text":"top"}
			]}`,
			want: "# top",
		},
		{
			name: "blockquote with paragraph",
			in: `{"type":"blockquote","content":[
				{"type":"paragraph","content":[{"type":"text","text":"quoted"}]}
			]}`,
			want: "> quoted",
		},
		{
			name: "bullet list with two items",
			in: `{"type":"bulletList","content":[
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]},
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"b"}]}]}
			]}`,
			want: "- a\n- b",
		},
		{
			name: "ordered list honors start attr",
			in: `{"type":"orderedList","attrs":{"start":3},"content":[
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]},
				{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"b"}]}]}
			]}`,
			want: "3. a\n4. b",
		},
		{
			name: "code block with language",
			in: `{"type":"codeBlock","attrs":{"language":"go"},"content":[
				{"type":"text","text":"fmt.Println(\"x\")"}
			]}`,
			want: "```go\nfmt.Println(\"x\")\n```",
		},
		{
			name: "horizontal rule",
			in:   `{"type":"horizontalRule"}`,
			want: "---",
		},
		{
			name: "empty paragraph renders to empty string",
			in:   `{"type":"paragraph"}`,
			want: "",
		},
		{
			name: "unknown node type degrades to inline text",
			in: `{"type":"thingamajig","content":[
				{"type":"text","text":"fallback"}
			]}`,
			want: "fallback",
		},
		{
			name: "malformed JSON yields empty string",
			in:   `not json`,
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := documents.BlockMarkdown([]byte(tc.in))
			assert.Equal(t, tc.want, got)
		})
	}
}
