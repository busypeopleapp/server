package docexport_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/docexport"
)

const content = `{"type":"doc","content":[
 {"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Intro <script>"}]},
 {"type":"paragraph","content":[{"type":"text","text":"Hi "},{"type":"text","text":"bold","marks":[{"type":"bold"}]},
  {"type":"text","text":" link","marks":[{"type":"link","attrs":{"href":"https://example.com/?a=1&b=2"}}]},
  {"type":"hardBreak"},{"type":"mention","attrs":{"kind":"member","id":"m1"}},
  {"type":"dateMention","attrs":{"date":"2026-12-24","time":"09:30"}}]},
 {"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]}]},
 {"type":"orderedList","attrs":{"start":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"three"}]}]}]},
 {"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"h"}]}]}]},
  {"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph"}]}]}]},
 {"type":"codeBlock","content":[{"type":"text","text":"a < b\nc"}]},
 {"type":"widget","attrs":{"kind":"task.card","target":"t1"}}
]}`

func document() docexport.Document {
	return docexport.Document{
		Title: "Spec & plan", Content: json.RawMessage(content), Labels: map[string]string{"m1": "Ada", "t1": "Ship"},
		TableOfContents: true, ExportedAt: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
		Comments: []docexport.Thread{{Quote: "bold", Resolved: true, Comments: []docexport.Comment{
			{Author: "Ada", At: time.Now(), Text: "Why <b>?"},
		}}},
		CommentsTitle: "Commentaires", ResolvedLabel: "résolu",
		Names: map[string]string{"task.card": "Task"},
	}
}

func Test_HTML(t *testing.T) {
	out, err := docexport.HTML(document())
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, "<title>Spec &amp; plan</title>")
	assert.Contains(t, s, "Intro &lt;script&gt;")
	assert.NotContains(t, s, "<script>")
	assert.Contains(t, s, `<a href="https://example.com/?a=1&amp;b=2"> link</a>`)
	assert.Contains(t, s, "@Ada")
	assert.Contains(t, s, "2026-12-24 09:30")
	assert.Contains(t, s, "<li><p>☑ done</p>")
	assert.Contains(t, s, `<ol start="3">`)
	assert.Contains(t, s, "<th>")
	assert.Contains(t, s, "a &lt; b\nc")
	assert.Contains(t, s, `<div class="embed"><strong>Task</strong>Ship</div>`)
	assert.Contains(t, s, `class="toc"`)
	assert.Contains(t, s, "<h2>Commentaires</h2>")
	assert.Contains(t, s, "(résolu)")
	assert.Contains(t, s, "Why &lt;b&gt;?")
}

func Test_DOCX(t *testing.T) {
	out, err := docexport.DOCX(document())
	require.NoError(t, err)
	parts := unzip(t, out)
	doc := parts["word/document.xml"]
	for _, want := range []string{"Spec &amp; plan", "Intro &lt;script&gt;", "@Ada", "☑ ", "3. ", "<w:tbl>", "Commentaires",
		"[Task: Ship]",
		`w:pStyle w:val="Heading1"`} {
		assert.Contains(t, doc, want)
	}
	assert.Contains(t, parts["word/_rels/document.xml.rels"], `Target="https://example.com/?a=1&amp;b=2"`)
}

func Test_Diagrams(t *testing.T) {
	const diagrams = `{"type":"doc","content":[
 {"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD\n  A-->B"}},
 {"type":"callout","content":[{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD\n  A-->B"}}]},
 {"type":"diagram","attrs":{"kind":"mermaid","source":"pie <x>"}}
]}`
	assert.Equal(t, []string{"graph TD\n  A-->B", "pie <x>"}, docexport.DiagramSources(json.RawMessage(diagrams)))
	assert.Empty(t, docexport.DiagramSources(json.RawMessage(`[]`)))

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4000, 200))))
	d := docexport.Document{
		Title: "D", Content: json.RawMessage(diagrams),
		Diagrams: map[string][]byte{"graph TD\n  A-->B": buf.Bytes(), "pie <x>": []byte("not a png")},
	}

	t.Run("HTML shows the image, at half its pixels, or the source", func(t *testing.T) {
		out, err := docexport.HTML(d)
		require.NoError(t, err)
		s := string(out)
		assert.Equal(t, 2, strings.Count(s, `<img alt="" width="2000" src="data:image/png;base64,`))
		assert.Contains(t, s, "<pre><code>pie &lt;x&gt;</code></pre>")
	})

	t.Run("a title and a description frame the diagram", func(t *testing.T) {
		titled := docexport.Document{
			Title:    "D",
			Diagrams: d.Diagrams,
			Content: json.RawMessage(`{"type":"doc","content":[
			{"type":"diagram","attrs":{"kind":"mermaid","source":"pie <x>","title":"Share <y>","description":"line 1\nline 2"}},
			{"type":"diagram","attrs":{"kind":"mermaid","source":"graph TD\n  A-->B","description":"Flow & more"}}]}`),
		}
		out, err := docexport.HTML(titled)
		require.NoError(t, err)
		s := string(out)
		assert.Contains(
			t,
			s,
			`<figure class="captioned"><p class="caption-title"><strong>Share &lt;y&gt;</strong></p>`+
				"\n<pre><code>pie &lt;x&gt;</code></pre>\n<figcaption>line 1<br>line 2</figcaption></figure>",
		)
		assert.Contains(t, s, `<img alt="Flow &amp; more" width="2000"`)
		out, err = docexport.DOCX(titled)
		require.NoError(t, err)
		doc := unzip(t, out)["word/document.xml"]
		assert.Contains(t, doc, "Share &lt;y&gt;")
		assert.Contains(t, doc, "line 1</w:t></w:r><w:r><w:br/>")
		assert.Contains(t, doc, "Flow &amp; more")
	})

	t.Run("DOCX stores the image once, fitted to the page width", func(t *testing.T) {
		out, err := docexport.DOCX(d)
		require.NoError(t, err)
		parts := unzip(t, out)
		assert.Equal(t, buf.String(), parts["word/media/image1.png"])
		assert.NotContains(t, parts, "word/media/image2.png")
		doc := parts["word/document.xml"]
		assert.Equal(t, 2, strings.Count(doc, `<a:blip r:embed="rIdImage1"/>`))
		assert.Contains(t, doc, `<wp:extent cx="5731510" cy="286575"/>`)
		assert.Contains(t, doc, "pie &lt;x&gt;")
		assert.Contains(t, parts["word/_rels/document.xml.rels"], `Target="media/image1.png"`)
		assert.Contains(t, parts["[Content_Types].xml"], `Extension="png"`)
	})
}

// unzip returns the parts of a DOCX file, checking its XML parts are
// well-formed.
func unzip(t *testing.T, out []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	require.NoError(t, err)
	parts := map[string]string{}
	for _, f := range z.File {
		r, errOpen := f.Open()
		require.NoError(t, errOpen)
		data, errRead := io.ReadAll(r)
		require.NoError(t, errRead)
		parts[f.Name] = string(data)
		if strings.HasPrefix(f.Name, "word/media/") {
			continue
		}
		dec := xml.NewDecoder(bytes.NewReader(data))
		for {
			_, errTok := dec.Token()
			if errors.Is(errTok, io.EOF) {
				break
			}
			require.NoError(t, errTok, f.Name)
		}
	}
	return parts
}

func Test_InvalidContent(t *testing.T) {
	_, err := docexport.HTML(docexport.Document{Content: json.RawMessage(`{"type":"paragraph"}`)})
	require.ErrorIs(t, err, docexport.ErrInvalidContent)
}

func Test_Captions(t *testing.T) {
	d := docexport.Document{Title: "C", Content: json.RawMessage(`{"type":"doc","content":[
		{"type":"codeBlock","attrs":{"title":"main.go"},"content":[{"type":"text","text":"x := 1"}]},
		{"type":"mathBlock","attrs":{"latex":"e=mc^2","description":"Energy"}},
		{"type":"table","attrs":{"title":"Plan","description":"Q1"},"content":[{"type":"tableRow","content":[
			{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}]}]},
		{"type":"widget","attrs":{"kind":"task.card","target":"t1","config":{},"title":"Next"}},
		{"type":"paragraph","attrs":{"title":"ignored"},"content":[{"type":"text","text":"p"}]}]}`)}

	out, err := docexport.HTML(d)
	require.NoError(t, err)
	s := string(out)
	for _, want := range []string{
		`<p class="caption-title"><strong>main.go</strong></p>` + "\n<pre><code>x := 1</code></pre>\n</figure>",
		"<mi>c</mi><mn>2</mn></msup></mrow><annotation encoding=\"application/x-tex\">e=mc^2</annotation></semantics></math>\n<figcaption>Energy</figcaption></figure>",
		`<strong>Plan</strong></p>` + "\n<table>",
		"</table>\n<figcaption>Q1</figcaption>",
		`<strong>Next</strong>`,
	} {
		assert.Contains(t, s, want)
	}
	assert.Equal(t, 4, strings.Count(s, `<figure class="captioned">`))
	assert.NotContains(t, s, "ignored")

	out, err = docexport.DOCX(d)
	require.NoError(t, err)
	doc := unzip(t, out)["word/document.xml"]
	for _, want := range []string{"main.go", "Energy", "Plan", "Q1", "Next"} {
		assert.Contains(t, doc, want)
	}
	assert.NotContains(t, doc, "ignored")
}

func Test_Math(t *testing.T) {
	doc := func(latex string) docexport.Document {
		raw, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{
			map[string]any{"type": "mathBlock", "attrs": map[string]any{"latex": latex}},
			map[string]any{"type": "paragraph", "content": []any{
				map[string]any{"type": "mathInline", "attrs": map[string]any{"latex": "x^2"}},
			}},
		}})
		return docexport.Document{Title: "M", Content: raw}
	}

	t.Run("formulas come as MathML", func(t *testing.T) {
		out, err := docexport.HTML(doc(`e^{i\pi} + 1 = 0`))
		require.NoError(t, err)
		s := string(out)
		assert.Contains(t, s, `<math display="block">`)
		assert.Contains(t, s, "<msup><mi>e</mi>")
		assert.Contains(t, s, `<math display="inline">`)
	})

	t.Run("what the LaTeX holds never becomes HTML", func(t *testing.T) {
		for _, latex := range []string{
			`\text{<img src=x onerror=alert(1)>}`, `\color{red" onload="alert(1)}{a}`, `\href{javascript:alert(1)}{x}`,
		} {
			out, err := docexport.HTML(doc(latex))
			require.NoError(t, err)
			s := strings.ToLower(string(out))
			assert.Contains(t, s, "<math", latex)
			for _, bad := range []string{"<img", `onload="`, "href="} {
				assert.NotContains(t, s, bad, latex)
			}
		}
	})

	t.Run("invalid LaTeX stays code", func(t *testing.T) {
		out, err := docexport.HTML(doc(`\frac{`))
		require.NoError(t, err)
		assert.Contains(t, string(out), `<pre><code>\frac{</code></pre>`)
	})
}

func Test_ReaderDates(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	d := docexport.Document{
		Title: "D",
		Content: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[
{"type":"dateMention","attrs":{"date":"2026-12-09"}},{"type":"text","text":" / "},
{"type":"dateMention","attrs":{"date":"2026-12-09","time":"09:00","zone":"UTC"}},{"type":"text","text":" / "},
{"type":"dateMention","attrs":{"date":"2026-12-09","time":"09:00"}}]}]}`),
		ExportedAt: time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC),
		Dates: docexport.Dates{
			Day:      func(t time.Time) string { return t.Format("2 Jan 2006") },
			Moment:   func(t time.Time) string { return t.Format("2 Jan 2006 15:04") },
			Location: paris,
		},
	}
	out, err := docexport.HTML(d)
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, "9 Dec 2026</span> / ")
	assert.Contains(t, s, "9 Dec 2026 10:00</span>", "a zoned time moves to the reader's zone")
	assert.Contains(t, s, "9 Dec 2026 09:00</span>", "a floating time stays as written")
	assert.Contains(t, s, "<footer>30 Nov 2026 12:00</footer>")
}

func Test_ThreadContext(t *testing.T) {
	d := docexport.Document{
		Title: "C",
		Content: json.RawMessage(`{"type":"doc","content":[
{"type":"diagram","attrs":{"busypeople.id":"b1","kind":"mermaid","source":"graph TD","title":"Flow"}},
{"type":"widget","attrs":{"busypeople.id":"b2","kind":"project.taskList","target":"p1"}},
{"type":"mathBlock","attrs":{"busypeople.id":"b3","latex":"e = mc^2"}}]}`),
		Labels: map[string]string{"p1": "Launch"},
		Names: map[string]string{
			"diagram": "Diagramme", "project.taskList": "Tâches du projet", docexport.NameThreadOnPage: "Sur la page",
		},
		Comments: []docexport.Thread{
			{Block: "b1", Comments: []docexport.Comment{{Author: "Ada", Text: "a"}}},
			{Block: "b2", Comments: []docexport.Comment{{Author: "Ada", Text: "b"}}},
			{Comments: []docexport.Comment{{Author: "Ada", Text: "c"}}},
			{Block: "b3", Comments: []docexport.Comment{{Author: "Ada", Text: "d"}}},
		},
	}
	out, err := docexport.HTML(d)
	require.NoError(t, err)
	s := string(out)
	assert.Contains(t, s, "<em>Diagramme “Flow”</em>")
	assert.Contains(t, s, "<em>Tâches du projet “Launch”</em>")
	assert.Contains(t, s, "<em>Sur la page</em>")
	assert.Contains(t, s, "<em>mathBlock “e = mc^2”</em>", "a missing name shows its key")
	assert.Contains(t, s, `<div class="embed"><strong>Tâches du projet</strong>Launch</div>`)

	out, err = docexport.DOCX(d)
	require.NoError(t, err)
	assert.Contains(t, unzip(t, out)["word/document.xml"], "Diagramme “Flow”")
}

func Test_Images(t *testing.T) {
	var pic bytes.Buffer
	require.NoError(t, png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 40, 20))))
	d := docexport.Document{
		Title: "I",
		Content: json.RawMessage(`{"type":"doc","content":[
{"type":"image","attrs":{"busypeople.file":"f1","alt":"Logo","title":"Our logo","width":1200,"height":600,"displayWidth":300}},
{"type":"image","attrs":{"busypeople.file":"f2","alt":"Photo"}},
{"type":"image","attrs":{"busypeople.file":"f3","alt":"Missing"}},
{"type":"image","attrs":{"busypeople.file":"f4","alt":"Modern"}}]}`),
		Images: map[string]docexport.Image{
			"f1": {Data: []byte("JPEG"), MimeType: "image/jpeg"},
			"f2": {Data: pic.Bytes(), MimeType: "image/png"},
			"f4": {Data: []byte("WEBP"), MimeType: "image/webp"},
		},
	}
	assert.Equal(t, []string{"f1", "f2", "f3", "f4"}, docexport.ImageFiles(d.Content))

	t.Run("HTML shows each image at its display width, its title below", func(t *testing.T) {
		out, err := docexport.HTML(d)
		require.NoError(t, err)
		s := string(out)
		assert.Contains(t, s, `<img alt="Logo" width="300" src="data:image/jpeg;base64,SlBFRw==">`+
			`<figcaption>Our logo</figcaption></figure>`)
		assert.Contains(t, s, `<img alt="Photo" width="40" src="data:image/png;base64,`, "sizes come from the image")
		assert.Contains(t, s, `<div class="embed"><strong>image</strong>Missing</div>`)
		assert.Contains(t, s, `src="data:image/webp;base64,`)
	})

	t.Run("DOCX stores the images Word shows, with their type", func(t *testing.T) {
		out, err := docexport.DOCX(d)
		require.NoError(t, err)
		parts := unzip(t, out)
		assert.Equal(t, "JPEG", parts["word/media/image1.jpeg"])
		assert.Contains(t, parts, "word/media/image2.png")
		assert.Contains(t, parts["word/_rels/document.xml.rels"], `Target="media/image1.jpeg"`)
		assert.Contains(t, parts["[Content_Types].xml"], `<Default Extension="jpeg" ContentType="image/jpeg"/>`)
		doc := parts["word/document.xml"]
		assert.Contains(t, doc, "Our logo")
		assert.Contains(t, doc, "[image: Missing]")
		assert.Contains(t, doc, "[image: Modern]", "WebP is not a type Word shows")
	})
}

func Test_CustomEmoji(t *testing.T) {
	d := docexport.Document{
		Title: "E",
		Content: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[
{"type":"text","text":"Shipped "},{"type":"customEmoji","attrs":{"shortcode":"party"}},
{"type":"text","text":" "},{"type":"customEmoji","attrs":{"shortcode":"gone"}},
{"type":"customEmoji","attrs":{"shortcode":"party"}}]}]}`),
		Emoji: map[string]docexport.Image{"party": {Data: []byte("PNG"), MimeType: "image/png"}},
	}
	assert.Equal(t, []string{"party", "gone"}, docexport.EmojiShortcodes(d.Content))

	t.Run("HTML draws a live emoji, the others as their shortcode", func(t *testing.T) {
		out, err := docexport.HTML(d)
		require.NoError(t, err)
		s := string(out)
		assert.Contains(
			t,
			s,
			`Shipped <img class="emoji" alt=":party:" title=":party:" src="data:image/png;base64,UE5H">`,
		)
		assert.Contains(t, s, ` :gone:<img class="emoji"`)
	})

	t.Run("DOCX writes every emoji as its shortcode", func(t *testing.T) {
		out, err := docexport.DOCX(d)
		require.NoError(t, err)
		doc := unzip(t, out)["word/document.xml"]
		assert.Contains(t, doc, ":party:")
		assert.Contains(t, doc, ":gone:")
	})
}
