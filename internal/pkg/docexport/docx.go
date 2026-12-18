package docexport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// DOCX renders a document as a Word file: headings, paragraphs, lists (as
// indented paragraphs), to-dos, quotes, code, tables, links and emphasis;
// comment threads come as endnotes. Diagrams with an image come as
// pictures. What Word cannot show (embeds, widgets, images) becomes a label.
func DOCX(d Document) ([]byte, error) {
	doc, err := parse(d.Content)
	if err != nil {
		return nil, err
	}
	w := docxWriter{
		view: newView(d), headings: headings(doc), diagrams: d.Diagrams, images: d.Images, mediaIDs: map[string]int{},
	}
	w.paragraph("Title", []run{{text: d.Title}})
	if d.TableOfContents {
		w.toc()
	}
	for _, n := range doc.Content {
		w.block(n, 0)
	}
	if len(d.Comments) > 0 {
		w.comments(doc, d.texts(), d.Comments)
	}
	return w.pack()
}

// run is a run of text under marks.
type run struct {
	text   string
	bold   bool
	italic bool
	under  bool
	strike bool
	code   bool
	mark   bool
	link   string
	brk    bool
}

// docxWriter builds a document.xml body.
type docxWriter struct {
	view     view
	headings []heading
	body     strings.Builder
	links    []string
	diagrams map[string][]byte
	images   map[string]Image
	// media are the images of the document, word/media/imageN.<ext>; and
	// mediaIDs their N by diagram source or image file, each stored once.
	media    []media
	mediaIDs map[string]int
	// drawings counts the pictures placed, for their unique ids.
	drawings int
}

// block writes a block node, indented by its list depth; its title, if
// any, in bold before and its description in italics after.
func (w *docxWriter) block(n node, depth int) {
	if !captioned[n.Type] {
		w.blockBody(n, depth)
		return
	}
	if title := stringAttr(n, keyTitle); title != "" {
		w.paragraphIndented("", depth, []run{{text: title, bold: true}})
	}
	w.blockBody(n, depth)
	if description := stringAttr(n, keyDescription); description != "" {
		var runs []run
		for idx, line := range strings.Split(description, "\n") {
			if idx > 0 {
				runs = append(runs, run{brk: true})
			}
			runs = append(runs, run{text: line, italic: true})
		}
		w.paragraphIndented("", depth, runs)
	}
}

// blockBody writes a block node without its title and description.
func (w *docxWriter) blockBody(n node, depth int) {
	switch n.Type {
	case typeParagraph:
		w.paragraphIndented("", depth, w.runs(n.Content, run{}))
	case typeHeading:
		w.paragraph(fmt.Sprintf("Heading%d", min(intAttr(n, "level"), 3)), w.runs(n.Content, run{}))
	case typeCodeBlock:
		for line := range strings.SplitSeq(plain(n), "\n") {
			w.paragraphIndented("Code", depth, []run{{text: line, code: true}})
		}
	case typeMathBlock:
		w.paragraphIndented("Code", depth, []run{{text: stringAttr(n, "latex"), code: true}})
	case typeDiagram:
		w.diagram(n, depth)
	case typeImage:
		if !w.image(n) {
			kind, detail, _ := w.view.embed(n)
			w.paragraphIndented("", depth, []run{{text: embedText(kind, detail), italic: true}})
		}
	case typeHorizontalRule:
		w.body.WriteString(
			`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="auto"/></w:pBdr></w:pPr></w:p>`,
		)
	case typeTableOfContents:
		w.toc()
	case typeBlockquote:
		for _, c := range n.Content {
			w.quote(c, depth)
		}
	case typeBulletList, typeOrderedList, typeTaskList:
		w.list(n, depth)
	case typeTable:
		w.table(n)
	case typeCallout, typeDetails, "detailsSummary", "detailsContent", typeColumns, "column":
		for _, c := range n.Content {
			w.block(c, depth)
		}
	default:
		if kind, detail, ok := w.view.embed(n); ok {
			w.paragraphIndented("", depth, []run{{text: embedText(kind, detail), italic: true}})
		}
	}
}

// diagram writes a Mermaid diagram's picture, or its source without one.
func (w *docxWriter) diagram(n node, depth int) {
	if w.picture(n) {
		return
	}
	for line := range strings.SplitSeq(stringAttr(n, "source"), "\n") {
		w.paragraphIndented("Code", depth, []run{{text: line, code: true}})
	}
}

// Picture sizes, in EMU (English Metric Units).
const (
	// emuPerPixel is a CSS pixel (1/96 inch).
	emuPerPixel = 9525
	// maxPictureWidth is the width between the page margins: 11906 - 2 ×
	// 1440 twips, 635 EMU each.
	maxPictureWidth = (11906 - 2*1440) * 635
)

// picture writes a diagram's image in its own paragraph, scaled down to the
// page width; false when the diagram has no image.
func (w *docxWriter) picture(n node) bool {
	data, width, height, ok := diagramImage(w.diagrams, n)
	if !ok {
		return false
	}
	w.drawing("diagram:"+stringAttr(n, "source"), media{data: data, ext: "png"}, width, height)
	return true
}

// image writes an image block's picture, its title below; false without
// its file's content in a type Word shows.
func (w *docxWriter) image(n node) bool {
	file := stringAttr(n, fileAttr)
	img, ok := w.images[file]
	ext := docxImageTypes[img.MimeType]
	if !ok || ext == "" {
		return false
	}
	width, height := imageSize(n, img)
	w.drawing("image:"+file, media{data: img.Data, ext: ext}, width, height)
	if title := stringAttr(n, keyTitle); title != "" {
		w.paragraph("", []run{{text: title, italic: true}})
	}
	return true
}

// media is an image stored in the document.
type media struct {
	data []byte
	ext  string
}

// drawing writes a picture of width × height CSS pixels (scaled down to
// the page width), storing its image once by key.
func (w *docxWriter) drawing(key string, m media, width, height int) {
	id, stored := w.mediaIDs[key]
	if !stored {
		w.media = append(w.media, m)
		id = len(w.media)
		w.mediaIDs[key] = id
	}
	w.drawings++
	cx, cy := int64(width)*emuPerPixel, int64(height)*emuPerPixel
	if cx > maxPictureWidth {
		cy = cy * maxPictureWidth / cx
		cx = maxPictureWidth
	}
	fmt.Fprintf(&w.body, `<w:p><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">`+
		`<wp:extent cx="%[1]d" cy="%[2]d"/><wp:docPr id="%[3]d" name="Diagram %[3]d"/>`+
		`<a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">`+
		`<a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
		`<pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
		`<pic:nvPicPr><pic:cNvPr id="%[3]d" name="image%[4]d.%[5]s"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="rIdImage%[4]d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%[1]d" cy="%[2]d"/></a:xfrm>`+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic>`+
		`</wp:inline></w:drawing></w:r></w:p>`, cx, cy, w.drawings, id, w.media[id-1].ext)
}

// quote writes a quoted block.
func (w *docxWriter) quote(n node, depth int) {
	if n.Type == typeParagraph {
		w.paragraphIndented("Quote", depth, w.runs(n.Content, run{italic: true}))
		return
	}
	w.block(n, depth)
}

// list writes a list's items as indented paragraphs with their bullet,
// number or checkbox.
func (w *docxWriter) list(n node, depth int) {
	number := intAttr(n, "start")
	for _, item := range n.Content {
		var prefix string
		switch n.Type {
		case typeOrderedList:
			prefix = fmt.Sprintf("%d. ", number)
			number++
		case typeTaskList:
			prefix = checkbox(item)
		default:
			prefix = "• "
		}
		for idx, c := range item.Content {
			if idx == 0 && c.Type == typeParagraph {
				w.paragraphIndented("", depth+1, append([]run{{text: prefix}}, w.runs(c.Content, run{})...))
				continue
			}
			w.block(c, depth+1)
		}
	}
}

// table writes a table.
func (w *docxWriter) table(n node) {
	w.body.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="0" w:type="auto"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4"/><w:left w:val="single" w:sz="4"/><w:bottom w:val="single" w:sz="4"/>` +
		`<w:right w:val="single" w:sz="4"/><w:insideH w:val="single" w:sz="4"/><w:insideV w:val="single" w:sz="4"/>` +
		`</w:tblBorders></w:tblPr>`)
	for _, row := range n.Content {
		w.body.WriteString("<w:tr>")
		for _, cell := range row.Content {
			w.body.WriteString("<w:tc><w:tcPr><w:tcW w:w=\"0\" w:type=\"auto\"/>")
			if span := intAttr(cell, "colspan"); span > 1 {
				fmt.Fprintf(&w.body, "<w:gridSpan w:val=\"%d\"/>", span)
			}
			w.body.WriteString("</w:tcPr>")
			before := w.body.Len()
			for _, c := range cell.Content {
				if cell.Type == "tableHeader" && c.Type == typeParagraph {
					w.paragraphIndented("", 0, w.runs(c.Content, run{bold: true}))
					continue
				}
				w.block(c, 0)
			}
			if w.body.Len() == before {
				w.body.WriteString("<w:p/>")
			}
			w.body.WriteString("</w:tc>")
		}
		w.body.WriteString("</w:tr>")
	}
	w.body.WriteString("</w:tbl><w:p/>")
}

// toc writes a table of contents of the headings.
func (w *docxWriter) toc() {
	for _, h := range w.headings {
		w.paragraphIndented("", h.level-1, []run{{text: h.text}})
	}
	w.body.WriteString("<w:p/>")
}

// comments writes comment threads as endnotes.
func (w *docxWriter) comments(doc node, t texts, threads []Thread) {
	w.paragraph("Heading1", []run{{text: t.Comments}})
	for idx, th := range threads {
		runs := []run{{text: fmt.Sprintf("%d. ", idx+1), bold: true}}
		if th.Quote != "" {
			runs = append(runs, run{text: "“" + th.Quote + "”", italic: true})
		} else if context := w.view.threadContext(doc, th); context != "" {
			runs = append(runs, run{text: context, italic: true})
		}
		if th.Resolved {
			runs = append(runs, run{text: " (" + t.Resolved + ")"})
		}
		w.paragraph("", runs)
		for _, c := range th.Comments {
			w.paragraphIndented(
				"",
				1,
				[]run{{text: c.Author + ", " + w.view.moment(c.At), italic: true}},
			)
			for line := range strings.SplitSeq(c.Text, "\n") {
				w.paragraphIndented("", 1, []run{{text: line}})
			}
		}
	}
}

// runs converts inline nodes to runs, under a base run's marks.
func (w *docxWriter) runs(nodes []node, base run) []run {
	var out []run
	for _, n := range nodes {
		switch n.Type {
		case typeText:
			r := base
			r.text = n.Text
			for _, m := range n.Marks {
				applyMark(&r, m)
			}
			out = append(out, r)
		case "hardBreak":
			out = append(out, run{brk: true})
		case typeCustomEmoji:
			r := base
			r.text = emojiText(n)
			out = append(out, r)
		default:
			if label := w.view.atom(n); label != "" {
				r := base
				r.text, r.bold = label, true
				out = append(out, r)
			} else {
				out = append(out, w.runs(n.Content, base)...)
			}
		}
	}
	return out
}

// applyMark sets a mark on a run.
func applyMark(r *run, m mark) {
	switch m.Type {
	case "bold":
		r.bold = true
	case "italic":
		r.italic = true
	case "underline":
		r.under = true
	case "strike":
		r.strike = true
	case "code":
		r.code = true
	case "highlight":
		r.mark = true
	case "link":
		r.link, _ = m.Attrs["href"].(string)
	}
}

// paragraph writes a paragraph of a style.
func (w *docxWriter) paragraph(style string, runs []run) {
	w.paragraphIndented(style, 0, runs)
}

// paragraphIndented writes a paragraph of a style, indented.
func (w *docxWriter) paragraphIndented(style string, depth int, runs []run) {
	w.body.WriteString("<w:p>")
	if style != "" || depth > 0 {
		w.body.WriteString("<w:pPr>")
		if style != "" {
			writeAll(&w.body, `<w:pStyle w:val="`, style, `"/>`)
		}
		if depth > 0 {
			fmt.Fprintf(&w.body, `<w:ind w:left="%d"/>`, depth*360)
		}
		w.body.WriteString("</w:pPr>")
	}
	for _, r := range runs {
		w.run(r)
	}
	w.body.WriteString("</w:p>")
}

// run writes a run, inside a hyperlink when linked.
func (w *docxWriter) run(r run) {
	if r.brk {
		w.body.WriteString("<w:r><w:br/></w:r>")
		return
	}
	if r.link != "" {
		w.links = append(w.links, r.link)
		fmt.Fprintf(&w.body, `<w:hyperlink r:id="rIdLink%d">`, len(w.links))
		r.under = true
	}
	w.body.WriteString("<w:r><w:rPr>")
	if r.code {
		w.body.WriteString(`<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/>`)
	}
	if r.bold {
		w.body.WriteString("<w:b/>")
	}
	if r.italic {
		w.body.WriteString("<w:i/>")
	}
	if r.strike {
		w.body.WriteString("<w:strike/>")
	}
	if r.link != "" {
		w.body.WriteString(`<w:color w:val="0563C1"/>`)
	}
	if r.under {
		w.body.WriteString(`<w:u w:val="single"/>`)
	}
	if r.mark {
		w.body.WriteString(`<w:highlight w:val="yellow"/>`)
	}
	w.body.WriteString(`</w:rPr><w:t xml:space="preserve">`)
	_ = xml.EscapeText(&w.body, []byte(r.text))
	w.body.WriteString("</w:t></w:r>")
	if r.link != "" {
		w.body.WriteString("</w:hyperlink>")
	}
}

// pack zips the document's parts.
func (w *docxWriter) pack() ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var rels strings.Builder
	rels.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`)
	for idx, target := range w.links {
		var escaped strings.Builder
		_ = xml.EscapeText(&escaped, []byte(target))
		fmt.Fprintf(
			&rels,
			`<Relationship Id="rIdLink%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="%s" TargetMode="External"/>`,
			idx+1,
			escaped.String(),
		)
	}
	for idx, m := range w.media {
		fmt.Fprintf(
			&rels,
			`<Relationship Id="rIdImage%[1]d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image%[1]d.%[2]s"/>`,
			idx+1,
			m.ext,
		)
	}
	rels.WriteString(`</Relationships>`)
	parts := []struct{ name, content string }{
		{"[Content_Types].xml", contentTypesXML},
		{"_rels/.rels", rootRelsXML},
		{"word/_rels/document.xml.rels", rels.String()},
		{"word/styles.xml", stylesXML},
		{"word/document.xml", documentXMLStart + w.body.String() + documentXMLEnd},
	}
	for idx, m := range w.media {
		parts = append(
			parts,
			struct{ name, content string }{fmt.Sprintf("word/media/image%d.%s", idx+1, m.ext), string(m.data)},
		)
	}
	for _, p := range parts {
		f, err := z.Create(p.name)
		if err != nil {
			return nil, fmt.Errorf("failed to write %s: %w", p.name, err)
		}
		if _, err = f.Write([]byte(p.content)); err != nil {
			return nil, fmt.Errorf("failed to write %s: %w", p.name, err)
		}
	}
	if err := z.Close(); err != nil {
		return nil, fmt.Errorf("failed to close the docx: %w", err)
	}
	return buf.Bytes(), nil
}

const (
	contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/>` +
		`<Default Extension="jpeg" ContentType="image/jpeg"/>` +
		`<Default Extension="gif" ContentType="image/gif"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`</Types>`
	rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
		`</Relationships>`
	documentXMLStart = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
		`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"><w:body>`
	documentXMLEnd = `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/>` +
		`<w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr></w:body></w:document>`
	stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
		`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/>` +
		`<w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120"/></w:pPr></w:pPrDefault></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/>` +
		`<w:rPr><w:b/><w:sz w:val="48"/></w:rPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/>` +
		`<w:pPr><w:keepNext/><w:spacing w:before="240"/><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/>` +
		`<w:pPr><w:keepNext/><w:spacing w:before="200"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:sz w:val="30"/></w:rPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/>` +
		`<w:pPr><w:keepNext/><w:spacing w:before="160"/><w:outlineLvl w:val="2"/></w:pPr><w:rPr><w:b/><w:sz w:val="26"/></w:rPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/>` +
		`<w:pPr><w:ind w:left="720"/></w:pPr><w:rPr><w:i/><w:color w:val="57606A"/></w:rPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/>` +
		`<w:pPr><w:spacing w:after="0"/><w:shd w:val="clear" w:color="auto" w:fill="F3F4F6"/></w:pPr>` +
		`<w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:sz w:val="20"/></w:rPr></w:style>` +
		`</w:styles>`
)
