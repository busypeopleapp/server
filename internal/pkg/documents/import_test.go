package documents_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
)

func Test_ConvertImport(t *testing.T) {
	t.Run("Markdown keeps what the schema holds", func(t *testing.T) {
		raw, title, err := documents.ConvertImport(t.Context(), documents.ImportMarkdown, strings.Join([]string{
			"# Release *plan*",
			"",
			"Some **bold**, _italic_, ~~gone~~, `code` and a [link](https://example.com) or <https://busypeople.tech>.",
			"",
			"#### Deep heading",
			"",
			"> quoted",
			"",
			"- [x] done",
			"- [ ] todo",
			"",
			"3. three",
			"4. four",
			"",
			"```go",
			"fmt.Println(1)",
			"```",
			"",
			"| a | b |",
			"|---|---|",
			"| 1 | 2 |",
			"",
			"![logo](https://example.com/logo.png) <span>raw</span>",
			"",
			"---",
		}, "\n"), documents.LinkBase{}, nil)
		require.NoError(t, err)
		assert.Equal(t, "Release plan", title)
		blocks, err := documents.ParseProseMirror(raw)
		require.NoError(t, err)
		_, err = documents.CheckBlocks(documents.ProfilePage, blocks)
		require.NoError(t, err, string(raw))
		s := string(raw)
		for _, want := range []string{`"level":3`, `"taskList"`, `"checked":true`, `"start":3`, `"language":"go"`,
			`"tableHeader"`, `"strike"`, `"href":"https://busypeople.tech"`, `"text":"logo"`, `"horizontalRule"`} {
			assert.Contains(t, s, want)
		}
	})

	t.Run("HTML keeps what the schema holds", func(t *testing.T) {
		raw, title, err := documents.ConvertImport(t.Context(), documents.ImportHTML, `<html><head><title>Notes</title>
<script>alert(1)</script></head><body>
<h2>Intro</h2><p>Hello <b>world</b> <a href="javascript:alert(1)">bad</a> <a href="https://example.com">good</a><br>next</p>
loose text
<ul><li><input type="checkbox" checked> done</li><li><input type="checkbox"> todo</li></ul>
<ol start="2"><li><p>two</p><ul><li>nested</li></ul></li></ol>
<table><thead><tr><th>a</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table>
<pre><code>x := 1</code></pre><blockquote>q</blockquote><hr><img src="https://example.com/i.png" alt="pic">
</body></html>`, documents.LinkBase{}, nil)
		require.NoError(t, err)
		assert.Equal(t, "Notes", title)
		blocks, err := documents.ParseProseMirror(raw)
		require.NoError(t, err)
		_, err = documents.CheckBlocks(documents.ProfilePage, blocks)
		require.NoError(t, err, string(raw))
		s := string(raw)
		assert.NotContains(t, s, "javascript")
		assert.NotContains(t, s, "alert")
		for _, want := range []string{`"taskList"`, `"start":2`, `"tableHeader"`, `"codeBlock"`, `"text":"pic"`,
			`"hardBreak"`, `"text":"loose text"`} {
			assert.Contains(t, s, want)
		}
	})

	t.Run("Mermaid code becomes a diagram", func(t *testing.T) {
		for format, content := range map[documents.ImportFormat]string{
			documents.ImportMarkdown: "# D\n\n```mermaid\ngraph TD\n  A-->B\n```\n\n```Mermaid\n```\n",
			documents.ImportHTML: `<pre class="mermaid">graph TD
  A--&gt;B</pre><pre><code class="language-mermaid">  </code></pre>`,
		} {
			raw, _, err := documents.ConvertImport(t.Context(), format, content, documents.LinkBase{}, nil)
			require.NoError(t, err)
			blocks, err := documents.ParseProseMirror(raw)
			require.NoError(t, err)
			_, err = documents.CheckBlocks(documents.ProfilePage, blocks)
			require.NoError(t, err, string(raw))
			s := string(raw)
			assert.Contains(
				t,
				s,
				`{"attrs":{"kind":"mermaid","source":"graph TD\n  A--\u003eB"},"type":"diagram"}`,
				format,
			)
			assert.Equal(t, 1, strings.Count(s, `"diagram"`), format)
			assert.Contains(t, s, `"codeBlock"`, "%s: an empty Mermaid block stays code", format)
		}
	})

	t.Run("code goes with no other mark", func(t *testing.T) {
		for format, content := range map[documents.ImportFormat]string{
			documents.ImportMarkdown: "**bold `b`** *italic `i`* ~~strike `s`~~ ==high `h`== <u>under `u`</u> " +
				"[link `l`](https://example.com)",
			documents.ImportHTML: `<p><b>bold <code>b</code></b> <i>italic <code>i</code></i> <s>strike <code>s</code></s> ` +
				`<code><b>inside</b></code> <u>under <code>u</code></u> ` +
				`<a href="https://example.com">link <code>l</code></a></p>`,
		} {
			raw, _, err := documents.ConvertImport(t.Context(), format, content, documents.LinkBase{}, nil)
			require.NoError(t, err)
			blocks, err := documents.ParseProseMirror(raw)
			require.NoError(t, err)
			for _, profile := range []documents.Profile{
				documents.ProfileComment, documents.ProfileTaskDescription, documents.ProfilePage,
			} {
				_, err = documents.CheckBlocks(profile, blocks)
				require.NoError(t, err, "%s in %s: %s", format, profile, raw)
			}
			s := string(raw)
			for _, code := range []string{"b", "i", "s", "u"} {
				assert.Contains(t, s, `{"marks":[{"type":"code"}],"text":"`+code+`","type":"text"}`, format)
			}
			assert.Contains(
				t,
				s,
				`{"marks":[{"attrs":{"href":"https://example.com"},"type":"link"}],"text":"link l","type":"text"}`,
				"%s: code in a link stays a link", format,
			)
			assert.Contains(t, s, `"text":"bold ","type":"text"`, format)
		}
	})

	t.Run("nothing to import, or an unknown format, is refused", func(t *testing.T) {
		_, _, err := documents.ConvertImport(
			t.Context(),
			documents.ImportHTML,
			"<html><body> </body></html>",
			documents.LinkBase{},
			nil,
		)
		require.ErrorIs(t, err, documents.ErrEmptyImport)
		_, _, err = documents.ConvertImport(t.Context(), "docx", "x", documents.LinkBase{}, nil)
		require.ErrorIs(t, err, documents.ErrInvalidImport)
	})
}
