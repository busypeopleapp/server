package documents_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
)

// fakeResolver accepts the files, messages, tasks and custom emoji it
// knows.
type fakeResolver struct {
	files map[string]bool
	chats map[string]string
	tasks map[string]string
	emoji map[string]bool
}

func (r fakeResolver) ImportFile(_ context.Context, _ documents.BlockType, file string) (bool, error) {
	return r.files[file], nil
}

func (r fakeResolver) ImportMessages(_ context.Context, messages []string) (map[string]string, error) {
	out := map[string]string{}
	for _, m := range messages {
		if chat, ok := r.chats[m]; ok {
			out[m] = chat
		}
	}
	return out, nil
}

func (r fakeResolver) ImportTasks(_ context.Context, refs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, ref := range refs {
		if id, ok := r.tasks[ref]; ok {
			out[ref] = id
		}
	}
	return out, nil
}

func (r fakeResolver) ImportEmoji(_ context.Context, shortcodes []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, sc := range shortcodes {
		if r.emoji[sc] {
			out[sc] = true
		}
	}
	return out, nil
}

func Test_ConvertImport_CustomEmoji(t *testing.T) {
	resolver := fakeResolver{emoji: map[string]bool{"party_parrot": true, "ok": true}}
	convert := func(t *testing.T, markdown string, r documents.ImportResolver) string {
		t.Helper()
		raw, _, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, documents.LinkBase{}, r)
		require.NoError(t, err)
		return string(raw)
	}
	para := func(content string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[` + content + `]}]}`
	}
	emoji := func(shortcode string) string {
		return `{"type":"customEmoji","attrs":{"shortcode":"` + shortcode + `"}}`
	}

	t.Run("a live emoji's shortcode becomes the emoji, others stay text", func(t *testing.T) {
		got := convert(t, "Shipped :party_parrot: at 10:30:00 :gone: (:ok:)", resolver)
		assert.JSONEq(t, para(
			`{"type":"text","text":"Shipped "},`+emoji("party_parrot")+
				`,{"type":"text","text":" at 10:30:00 :gone: ("},`+emoji("ok")+`,{"type":"text","text":")"}`,
		), got)
	})

	t.Run("after a letter or digit, a shortcode is text", func(t *testing.T) {
		got := convert(t, "Shipped:ok: at 10:ok: :ok::ok:", resolver)
		assert.JSONEq(t, para(
			`{"type":"text","text":"Shipped:ok: at 10:ok: "},`+emoji("ok")+`,`+emoji("ok"),
		), got)
	})

	t.Run("a link's colons ask for no emoji", func(t *testing.T) {
		assert.Empty(t, documents.EmojiCandidates("[x](x-busypeople:page:example:id) 10:30:00 a:ok:"))
		assert.Equal(t, []string{"ok", "go"}, documents.EmojiCandidates(":ok: (:ok::go:)"))
	})

	t.Run("code stays text", func(t *testing.T) {
		got := convert(t, "`:ok:`", resolver)
		assert.JSONEq(t, para(`{"type":"text","text":":ok:","marks":[{"type":"code"}]}`), got)
	})

	t.Run("without a resolver, shortcodes stay text", func(t *testing.T) {
		got := convert(t, "Done :ok:", nil)
		assert.JSONEq(t, para(`{"type":"text","text":"Done :ok:"}`), got)
	})

	t.Run("written back as the shortcode", func(t *testing.T) {
		raw := convert(t, "Done :ok:", resolver)
		blocks, err := documents.ParseProseMirror(json.RawMessage(raw))
		require.NoError(t, err)
		require.Len(t, blocks, 1)
		assert.Equal(t, "Done :ok:", documents.BlockMarkdown(blocks[0].Content))
	})
}

func Test_ConvertImport_TodoTaskLinks(t *testing.T) {
	task, numbered, unknown := types.NewIDV7Random().
		String(),
		types.NewIDV7Random().
			String(),
		types.NewIDV7Random().
			String()
	resolver := fakeResolver{tasks: map[string]string{task: task, "#124": numbered}}
	convert := func(t *testing.T, markdown string, r documents.ImportResolver) string {
		t.Helper()
		raw, _, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, documents.LinkBase{}, r)
		require.NoError(t, err)
		return string(raw)
	}
	todo := func(checked bool, task, text string) string {
		attrs := `"checked":false`
		if checked {
			attrs = `"checked":true`
		}
		if task != "" {
			attrs += `,"task":"` + task + `"`
		}
		return `{"type":"taskItem","attrs":{` + attrs + `},"content":[{"type":"paragraph","content":[{"type":"text","text":"` +
			text + `"}]}]}`
	}
	list := func(items ...string) string {
		return `{"type":"doc","content":[{"type":"taskList","content":[` + strings.Join(items, ",") + `]}]}`
	}

	t.Run("the link ending a to-do's first line links it, by id or number", func(t *testing.T) {
		got := convert(
			t,
			"- [ ] Write {task="+task+"}\n- [x] Tag {task=#124}\n- [ ] Gone {task="+unknown+"}\n",
			resolver,
		)
		assert.JSONEq(t, list(
			todo(false, task, "Write"), todo(true, numbered, "Tag"), todo(false, "", "Gone"),
		), got)
	})

	t.Run("on the first line only, the rest of the to-do following", func(t *testing.T) {
		got := convert(t, "- [ ] Write {task="+task+"}\n  the notes\n- [ ] Tag\n  then {task=#124}\n", resolver)
		assert.JSONEq(t, list(
			todo(false, task, "Write the notes"), todo(false, "", "Tag then {task=#124}"),
		), got)
	})

	t.Run("an escaped link is text", func(t *testing.T) {
		got := convert(t, "- [ ] Write \\{task="+task+"}\n", resolver)
		assert.JSONEq(t, list(todo(false, "", "Write {task="+task+"}")), got)
	})

	t.Run("without a resolver, the link is dropped and the to-do stays", func(t *testing.T) {
		got := convert(t, "- [ ] Write {task="+task+"}\n", nil)
		assert.JSONEq(t, list(todo(false, "", "Write")), got)
	})

	t.Run("a link stuck to the text or in a bullet list is text", func(t *testing.T) {
		got := convert(t, "- [ ] Write{task="+task+"}\n", resolver)
		assert.JSONEq(t, list(todo(false, "", "Write{task="+task+"}")), got)
		got = convert(t, "- Write {task="+task+"}\n", resolver)
		assert.Contains(t, got, `"text":"Write {task=`+task+`}"`)
	})

	t.Run("export and import keep the links", func(t *testing.T) {
		block := `{"type":"taskList","content":[` +
			`{"type":"taskItem","attrs":{"checked":true,"task":"` + task + `"},"content":[` +
			`{"type":"paragraph","content":[{"type":"text","text":"Write"},{"type":"hardBreak"},{"type":"text","text":"the notes"}]}]},` +
			`{"type":"taskItem","attrs":{"checked":false},"content":[` +
			`{"type":"paragraph","content":[{"type":"text","text":"Literally {task=#124}"}]}]}]}`
		markdown := documents.BlockMarkdown([]byte(block))
		assert.Equal(t, "- [x] Write {task="+task+"}  \n      the notes\n"+
			"- [ ] Literally \\{task=#124}", markdown)
		got := convert(t, markdown, resolver)
		assert.JSONEq(t, `{"type":"doc","content":[`+block+`]}`, got, markdown)
	})
}

func Test_ConvertImport_BusyPeopleMarkdown(t *testing.T) {
	id := func() string { return types.NewIDV7Random().String() }
	image, attachment, chat, message := id(), id(), id(), id()
	links := documents.LinkBase{Domain: "busypeople.example:8443", Workspace: types.NewIDV7Random()}
	link := func(kind, target string) string {
		return "x-busypeople:" + kind + ":busypeople.example:8443:" + links.Workspace.String() + ":" + target
	}
	resolver := fakeResolver{
		files: map[string]bool{image: true, attachment: true},
		chats: map[string]string{message: chat},
	}

	t.Run("an exported page imports back as it was, its name heading aside", func(t *testing.T) {
		member, group, page, project, task, event := id(), id(), id(), id(), id(), id()
		doc := `{"type":"doc","content":[
{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Plan"}]},
{"type":"heading","attrs":{"level":3},"content":[{"type":"text","text":"Details"}]},
{"type":"paragraph","content":[
  {"type":"text","text":"Plain "},
  {"type":"text","text":"bold","marks":[{"type":"bold"}]},
  {"type":"text","text":" "},
  {"type":"text","text":"both","marks":[{"type":"bold"},{"type":"italic"}]},
  {"type":"text","text":" "},
  {"type":"text","text":"code","marks":[{"type":"code"}]},
  {"type":"text","text":" "},
  {"type":"text","text":"gone","marks":[{"type":"strike"}]},
  {"type":"text","text":" "},
  {"type":"text","text":"site","marks":[{"type":"link","attrs":{"href":"https://example.com"}}]},
  {"type":"text","text":" "},
  {"type":"text","text":"under","marks":[{"type":"underline"}]},
  {"type":"text","text":" "},
  {"type":"text","text":"marked","marks":[{"type":"highlight","attrs":{"color":"yellow"}}]},
  {"type":"text","text":" "},
  {"type":"mathInline","attrs":{"latex":"x^2"}},
  {"type":"text","text":" "},
  {"type":"mention","attrs":{"kind":"member","id":"` + member + `"}},
  {"type":"mention","attrs":{"kind":"group","id":"` + group + `"}},
  {"type":"mention","attrs":{"kind":"page","id":"` + page + `"}},
  {"type":"mention","attrs":{"kind":"project","id":"` + project + `"}},
  {"type":"mention","attrs":{"kind":"task","id":"` + task + `"}},
  {"type":"hardBreak"},
  {"type":"text","text":"next line"}
]},
{"type":"blockquote","content":[
  {"type":"paragraph","content":[{"type":"text","text":"first"}]},
  {"type":"paragraph","content":[{"type":"text","text":"second"}]}
]},
{"type":"bulletList","content":[
  {"type":"listItem","content":[
    {"type":"paragraph","content":[{"type":"text","text":"a"}]},
    {"type":"bulletList","content":[
      {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested"}]}]}
    ]}
  ]}
]},
{"type":"orderedList","attrs":{"start":3},"content":[
  {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"three"}]}]},
  {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"four"}]}]}
]},
{"type":"taskList","content":[
  {"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]},
  {"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"todo"}]}]}
]},
{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"fmt.Println(1)\nx := 2"}]},
{"type":"horizontalRule"},
{"type":"image","attrs":{"busypeople.file":"` + image + `","alt":"Logo","title":"Our logo"}},
{"type":"attachment","attrs":{"busypeople.file":"` + attachment + `","name":"report.pdf"}},
{"type":"table","attrs":{"title":"Scores"},"content":[
  {"type":"tableRow","content":[
    {"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"name"}]}]},
    {"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"score"}]}]}
  ]},
  {"type":"tableRow","content":[
    {"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"Ann"}]}]},
    {"type":"tableCell","content":[{"type":"paragraph","content":[
      {"type":"text","text":"12"},{"type":"hardBreak"},{"type":"text","text":"high"}
    ]}]}
  ]}
]},
{"type":"callout","attrs":{"variant":"tip","emoji":"💡"},"content":[
  {"type":"paragraph","content":[{"type":"text","text":"one"}]},
  {"type":"paragraph","content":[{"type":"text","text":"two"}]}
]},
{"type":"details","content":[
  {"type":"detailsSummary","content":[{"type":"text","text":"More "},{"type":"text","text":"info","marks":[{"type":"bold"}]}]},
  {"type":"detailsContent","content":[
    {"type":"paragraph","content":[{"type":"text","text":"hidden"}]},
    {"type":"codeBlock","content":[{"type":"text","text":"raw"}]}
  ]}
]},
{"type":"tableOfContents"},
{"type":"mathBlock","attrs":{"latex":"\\frac{a}{b} +\n\\sqrt{c}"}},
{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD\n  A-->B","title":"Flow"}},
{"type":"messageQuote","attrs":{"chat":"` + chat + `","message":"` + message + `"}},
{"type":"eventCard","attrs":{"event":"` + event + `","occurrence":"2026-12-09T09:00:00Z"}},
{"type":"eventCard","attrs":{"event":"` + event + `"}},
{"type":"pageLink","attrs":{"document":"` + page + `"}},
{"type":"widget","attrs":{"kind":"project.taskList","target":"` + project + `","config":{},"title":"Tasks"}},
{"type":"widget","attrs":{"kind":"task.card","target":"` + task + `","config":{}}}
]}`
		var parsed struct {
			Content []json.RawMessage `json:"content"`
		}
		require.NoError(t, json.Unmarshal([]byte(doc), &parsed))
		parts := make([]string, 0, len(parsed.Content))
		for _, block := range parsed.Content {
			parts = append(parts, documents.BlockMarkdownLinks(block, links))
		}
		markdown := "# Plan\n\n" + strings.Join(parts[1:], "\n\n")

		assert.Contains(t, markdown, "[message]("+link("message", message)+")")
		raw, title, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, links, resolver)
		require.NoError(t, err)
		assert.Equal(t, "Plan", title)
		want := strings.Replace(
			doc,
			`{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Plan"}]},`,
			"",
			1,
		)
		assert.JSONEq(t, want, string(raw), markdown)
		blocks, err := documents.ParseProseMirror(raw)
		require.NoError(t, err)
		_, err = documents.CheckBlocks(documents.ProfilePage, blocks)
		require.NoError(t, err)
	})

	t.Run("what cannot be embedded stays text", func(t *testing.T) {
		other := id()
		markdown := strings.Join([]string{
			"[#page](" + link("page", "not-an-id") + ")",
			"[Report](" + link("file", other) + ")",
			"![Logo](" + link("file", other) + ")",
			"[message](" + link("message", other) + ")",
			"[event](" + link("event", other+"/tomorrow") + ")",
			"[project.card](" + link("project", "nope") + ")",
			"[#page](page:" + other + ")",
			"[#page](x-busypeople:page:busypeople.example:8443:" + other + ":" + other + ")",
			"[#page](x-busypeople:page:elsewhere.example:" + links.Workspace.String() + ":" + other + ")",
			"Hi [@member](" + link("member", "42") + ") and $5 or $10",
		}, "\n\n")
		raw, _, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, links, resolver)
		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"doc","content":[
{"type":"paragraph","content":[{"type":"text","text":"#page"}]},
{"type":"paragraph","content":[{"type":"text","text":"Report"}]},
{"type":"paragraph","content":[{"type":"text","text":"Logo"}]},
{"type":"paragraph","content":[{"type":"text","text":"message"}]},
{"type":"paragraph","content":[{"type":"text","text":"event"}]},
{"type":"paragraph","content":[{"type":"text","text":"project.card"}]},
{"type":"paragraph","content":[{"type":"text","text":"#page"}]},
{"type":"paragraph","content":[{"type":"text","text":"#page"}]},
{"type":"paragraph","content":[{"type":"text","text":"#page"}]},
{"type":"paragraph","content":[{"type":"text","text":"Hi @member and $5 or $10"}]}
]}`, string(raw))
	})

	t.Run("without a resolver, files and messages stay text", func(t *testing.T) {
		markdown := "[Report](" + link("file", attachment) + ")\n\n[message](" + link("message", message) + ")"
		raw, _, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, links, nil)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "attachment")
		assert.NotContains(t, string(raw), "messageQuote")
	})

	t.Run("GitHub alerts become callouts", func(t *testing.T) {
		for alert, want := range map[string]string{
			"NOTE": "info", "IMPORTANT": "info", "CAUTION": "danger", "WARNING": "warning", "WHATEVER": "info",
		} {
			raw, _, err := documents.ConvertImport(
				t.Context(), documents.ImportMarkdown, "> [!"+alert+"]\n> Careful", links, nil,
			)
			require.NoError(t, err)
			assert.JSONEq(t, `{"type":"doc","content":[{"type":"callout","attrs":{"variant":"`+want+`"},
"content":[{"type":"paragraph","content":[{"type":"text","text":"Careful"}]}]}]}`, string(raw), alert)
		}
	})

	t.Run("other raw HTML is still dropped", func(t *testing.T) {
		raw, _, err := documents.ConvertImport(
			t.Context(), documents.ImportMarkdown, "a <span>b</span> <br> c\n\n<div>block</div>", links, nil,
		)
		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"doc","content":[
{"type":"paragraph","content":[{"type":"text","text":"a b  c"}]}]}`, string(raw))
	})

	t.Run("a lone first-level heading is kept", func(t *testing.T) {
		raw, title, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, "# Only", links, nil)
		require.NoError(t, err)
		assert.Equal(t, "Only", title)
		assert.Contains(t, string(raw), `"heading"`)
	})
}

func Test_ConvertImport_FileLinks(t *testing.T) {
	image, attachment := types.NewIDV7Random().String(), types.NewIDV7Random().String()
	resolver := fakeResolver{files: map[string]bool{image: true, attachment: true}}
	links := documents.LinkBase{Domain: "busypeople.example", Workspace: types.NewIDV7Random()}
	convert := func(t *testing.T, markdown string, links documents.LinkBase) string {
		t.Helper()
		raw, _, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, markdown, links, resolver)
		require.NoError(t, err)
		return string(raw)
	}
	doc := func(blocks ...string) string {
		return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`
	}

	t.Run("short file links become images and attachments", func(t *testing.T) {
		markdown := "![Logo](file:" + image + ` "Our logo")` + "\n\n[report.pdf](file:" + strings.ToUpper(
			attachment,
		) + ")"
		assert.JSONEq(t, doc(
			`{"type":"image","attrs":{"busypeople.file":"`+image+`","alt":"Logo","title":"Our logo"}}`,
			`{"type":"attachment","attrs":{"busypeople.file":"`+attachment+`","name":"report.pdf"}}`,
		), convert(t, markdown, links))
	})

	t.Run("a short link that is not a file id stays text", func(t *testing.T) {
		assert.JSONEq(t, doc(
			`{"type":"paragraph","content":[{"type":"text","text":"x"}]}`,
		), convert(t, "[x](file:x)", links))
	})

	t.Run("a width after an image is its display width, when the links read widths", func(t *testing.T) {
		withWidths := links
		withWidths.ImageWidths = true
		assert.JSONEq(t, doc(
			`{"type":"image","attrs":{"busypeople.file":"`+image+`","alt":"Logo","displayWidth":320}}`,
		), convert(t, "![Logo](file:"+image+"){width=320}", withWidths))
	})

	t.Run("without widths, a width after an image leaves a paragraph", func(t *testing.T) {
		raw := convert(t, "![Logo](file:"+image+"){width=320}", links)
		assert.NotContains(t, raw, `"type":"image"`)
		assert.Contains(t, raw, "{width=320}")
	})

	t.Run("an invalid width leaves a paragraph", func(t *testing.T) {
		withWidths := links
		withWidths.ImageWidths = true
		for _, width := range []string{"{width=0}", "{width=-3}", "{width=wide}", "{width=320} more"} {
			raw := convert(t, "![Logo](file:"+image+")"+width, withWidths)
			assert.NotContains(t, raw, `"type":"image"`, width)
		}
	})

	t.Run("a width is written back when the links ask for it", func(t *testing.T) {
		block := json.RawMessage(
			`{"type":"image","attrs":{"busypeople.file":"` + image + `","alt":"Logo","displayWidth":320}}`,
		)
		withWidths := links
		withWidths.ImageWidths = true
		md := documents.BlockMarkdownLinks(block, withWidths)
		assert.Equal(
			t,
			"![Logo](x-busypeople:file:busypeople.example:"+links.Workspace.String()+":"+image+"){width=320}",
			md,
		)
		assert.JSONEq(t, doc(string(block)), convert(t, md, withWidths))
		assert.Equal(t, "![Logo](file:"+image+")", documents.BlockMarkdown(block))
	})
}
