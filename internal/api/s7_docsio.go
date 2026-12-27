package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"html"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const docsHTMLCSS = "body{font-family:'Segoe UI',sans-serif;max-width:860px;margin:2em auto;padding:0 1em;line-height:1.5;color:#1d2330}h1,h2{line-height:1.25}blockquote{border-left:3px solid #aab;margin:.4em 0;padding-left:1em;color:#555}code{background:#eef;padding:0 .2em;border-radius:3px}p{margin:.25em 0}table{border-collapse:collapse;margin:.6em 0}td,th{border:1px solid #bbc;padding:.25em .6em}th{background:#eef}ul{padding-left:1.4em}img{max-width:100%;display:block;margin:.5em 0}"

var (
	reMDImg     = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`)
	reMDLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reMDCode    = regexp.MustCompile("`([^`]+)`")
	reMDBold    = regexp.MustCompile(`(\*\*|__)(.*?)(\*\*|__)`)
	reMDItalic  = regexp.MustCompile(`(\*|_)(.*?)(\*|_)`)
	reMDHead    = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reMDQuote   = regexp.MustCompile(`(?m)^>\s?`)
	reMDList    = regexp.MustCompile(`(?m)^[-*+]\s+(\[[ xX]\]\s+)?`)
	reMDNum     = regexp.MustCompile(`(?m)^\d+\.\s+`)
	reMDMark    = regexp.MustCompile(`==([^=]+)==`)
	reMDU       = regexp.MustCompile(`(?i)</?u>`)
	reInlineMk  = regexp.MustCompile(`==(.+?)==`)
	reInlineCd  = regexp.MustCompile("`([^`]+)`")
	reInlineBd  = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reInlineIt  = regexp.MustCompile(`\*([^*]+)\*`)
	reInlineB2  = regexp.MustCompile(`__(.+?)__`)
	reInlineI2  = regexp.MustCompile(`_([^_]+)_`)
	reInlineU   = regexp.MustCompile(`(?i)&lt;u&gt;(.+?)&lt;/u&gt;`)
	reInlineImg = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+&quot;[^&]*&quot;)?\)`)
	reInlineA   = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	reTableRow  = regexp.MustCompile(`^\|.+\|$`)
	reTableSep  = regexp.MustCompile(`^\|[-:\s|]+\|$`)
	reHeading   = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reCheck     = regexp.MustCompile(`^[-*+]\s+\[([ xX])\]\s+(.*)$`)
	reBullet    = regexp.MustCompile(`^[-*+]\s+`)
	reNumbered  = regexp.MustCompile(`^\d+\.\s+`)
	reBlockStop = regexp.MustCompile(`^(#{1,6}\s|[>*+\-]|\d+\.)`)
	reDocxHead  = regexp.MustCompile(`(?:heading|заголовок)\s*(\d)`)
	reDocxBold  = regexp.MustCompile(`\*\*(.+?)\*\*|\*(.+?)\*`)
	reH1Title   = regexp.MustCompile(`(?s)\s*#\s+(.+?)\s*(?:\n+|$)`)
	reDocxH1    = regexp.MustCompile(`#\s+(.+?)\n+`)
)

func docsPlainFromMD(body string) string {
	t := strings.ReplaceAll(body, "\r\n", "\n")
	t = reMDImg.ReplaceAllString(t, "$1")
	t = reMDLink.ReplaceAllString(t, "$1")
	t = reMDCode.ReplaceAllString(t, "$1")
	t = reMDBold.ReplaceAllString(t, "$2")
	t = reMDItalic.ReplaceAllString(t, "$2")
	t = reMDHead.ReplaceAllString(t, "")
	t = reMDQuote.ReplaceAllString(t, "")
	t = reMDList.ReplaceAllString(t, "")
	t = reMDNum.ReplaceAllString(t, "")
	t = reMDMark.ReplaceAllString(t, "$1")
	t = reMDU.ReplaceAllString(t, "")
	return t
}

func docsExportTXT(title, body string) []byte {
	head := ""
	if strings.TrimSpace(title) != "" {
		head = strings.TrimSpace(title) + "\n\n"
	}
	return []byte(head + docsPlainFromMD(body))
}

func docsExportMD(title, body string) []byte {
	var b strings.Builder
	if strings.TrimSpace(title) != "" {
		b.WriteString("# " + strings.TrimSpace(title) + "\n\n")
	}
	b.WriteString(strings.ReplaceAll(body, "\r\n", "\n"))
	if !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func docsInlineHTML(s string) string {
	s = html.EscapeString(s)
	s = reInlineMk.ReplaceAllString(s, "<mark>$1</mark>")
	s = reInlineCd.ReplaceAllString(s, "<code>$1</code>")
	s = reInlineBd.ReplaceAllString(s, "<strong>$1</strong>")
	s = reInlineIt.ReplaceAllString(s, "<em>$1</em>")
	s = reInlineB2.ReplaceAllString(s, "<strong>$1</strong>")
	s = reInlineI2.ReplaceAllString(s, "<em>$1</em>")
	s = reInlineU.ReplaceAllString(s, "<u>$1</u>")
	s = reInlineImg.ReplaceAllString(s, `<img alt="$1" src="$2" style="max-width:100%">`)
	s = reInlineA.ReplaceAllString(s, `<a href="$2">$1</a>`)
	return s
}

func docsMDToHTML(title, body string) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out []string
	if strings.TrimSpace(title) != "" {
		out = append(out, "<h1>"+html.EscapeString(strings.TrimSpace(title))+"</h1>")
	}
	for i := 0; i < len(lines); {
		ln := lines[i]
		trim := strings.TrimSpace(ln)
		if reTableRow.MatchString(trim) && i+1 < len(lines) && reTableSep.MatchString(strings.TrimSpace(lines[i+1])) {
			var rows [][]string
			for i < len(lines) && reTableRow.MatchString(strings.TrimSpace(lines[i])) {
				cells := strings.Split(strings.Trim(strings.TrimSpace(lines[i]), "|"), "|")
				for j := range cells {
					cells[j] = strings.TrimSpace(cells[j])
				}
				rows = append(rows, cells)
				i++
				if i < len(lines) && reTableSep.MatchString(strings.TrimSpace(lines[i])) {
					i++
				}
			}
			if len(rows) > 0 {
				var b strings.Builder
				b.WriteString("<table><thead><tr>")
				for _, c := range rows[0] {
					b.WriteString("<th>" + docsInlineHTML(c) + "</th>")
				}
				b.WriteString("</tr></thead><tbody>")
				for _, r := range rows[1:] {
					b.WriteString("<tr>")
					for _, c := range r {
						b.WriteString("<td>" + docsInlineHTML(c) + "</td>")
					}
					b.WriteString("</tr>")
				}
				b.WriteString("</tbody></table>")
				out = append(out, b.String())
			}
			continue
		}
		if m := reHeading.FindStringSubmatch(ln); m != nil {
			lvl := len(m[1])
			out = append(out, "<h"+itoa(lvl)+">"+docsInlineHTML(m[2])+"</h"+itoa(lvl)+">")
			i++
			continue
		}
		if strings.HasPrefix(ln, "> ") {
			out = append(out, "<blockquote><p>"+docsInlineHTML(ln[2:])+"</p></blockquote>")
			i++
			continue
		}
		if m := reCheck.FindStringSubmatch(ln); m != nil {
			checked := ""
			if strings.EqualFold(m[1], "x") {
				checked = " checked"
			}
			out = append(out, `<p><input type="checkbox" disabled`+checked+`> `+docsInlineHTML(m[2])+`</p>`)
			i++
			continue
		}
		if reBullet.MatchString(ln) {
			var items []string
			for i < len(lines) && reBullet.MatchString(lines[i]) {
				items = append(items, "<li>"+docsInlineHTML(reBullet.ReplaceAllString(lines[i], ""))+"</li>")
				i++
			}
			out = append(out, "<ul>"+strings.Join(items, "")+"</ul>")
			continue
		}
		if reNumbered.MatchString(ln) {
			var items []string
			for i < len(lines) && reNumbered.MatchString(lines[i]) {
				items = append(items, "<li>"+docsInlineHTML(reNumbered.ReplaceAllString(lines[i], ""))+"</li>")
				i++
			}
			out = append(out, "<ol>"+strings.Join(items, "")+"</ol>")
			continue
		}
		if strings.TrimSpace(ln) == "" {
			i++
			continue
		}
		para := []string{ln}
		i++
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" && !reBlockStop.MatchString(lines[i]) {
			if reTableRow.MatchString(strings.TrimSpace(lines[i])) {
				break
			}
			para = append(para, lines[i])
			i++
		}
		var htmls []string
		for _, p := range para {
			htmls = append(htmls, docsInlineHTML(p))
		}
		out = append(out, "<p>"+strings.Join(htmls, "<br>")+"</p>")
	}
	return strings.Join(out, "\n")
}

func docsExportHTML(title, body string) []byte {
	page := `<!doctype html><html><head><meta charset="utf-8"><title>` + html.EscapeString(orEmpty(strings.TrimSpace(title), "doc")) + `</title><style>` + docsHTMLCSS + `</style></head><body>` + docsMDToHTML(title, body) + `</body></html>`
	return []byte(page)
}

func docsExportSTDOC(title, body, created, modified string) []byte {
	meta := M{"format": "web-1", "title": title, "body": body, "created": created, "modified": modified, "segments": []M{{"t": body}}}
	raw, _ := json.MarshalIndent(meta, "", " ")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("document.json")
	_, _ = w.Write(raw)
	_ = zw.Close()
	return buf.Bytes()
}

func docsDocxRun(text string, bold, italic bool) string {
	rpr := ""
	if bold {
		rpr += "<w:b/>"
	}
	if italic {
		rpr += "<w:i/>"
	}
	if rpr != "" {
		rpr = "<w:rPr>" + rpr + "</w:rPr>"
	}
	return `<w:r>` + rpr + `<w:t xml:space="preserve">` + xmlEscape(text) + `</w:t></w:r>`
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func docsDocxInline(s string) string {
	var parts []string
	pos := 0
	for _, m := range reDocxBold.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > pos {
			parts = append(parts, docsDocxRun(s[pos:m[0]], false, false))
		}
		if m[2] >= 0 {
			parts = append(parts, docsDocxRun(s[m[2]:m[3]], true, false))
		} else if m[4] >= 0 {
			parts = append(parts, docsDocxRun(s[m[4]:m[5]], false, true))
		}
		pos = m[1]
	}
	if pos < len(s) {
		parts = append(parts, docsDocxRun(s[pos:], false, false))
	}
	if len(parts) == 0 {
		return docsDocxRun("", false, false)
	}
	return strings.Join(parts, "")
}

func docsDocxPara(text, style string) string {
	ppr := ""
	if style != "" {
		ppr = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
	}
	return "<w:p>" + ppr + docsDocxInline(text) + "</w:p>"
}

func docsExportDOCX(title, body string) []byte {
	var bodyXML []string
	if strings.TrimSpace(title) != "" {
		bodyXML = append(bodyXML, docsDocxPara(strings.TrimSpace(title), "Title"))
	}
	for _, ln := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(ln, "# "):
			bodyXML = append(bodyXML, docsDocxPara(strings.TrimPrefix(ln, "# "), "Heading1"))
		case strings.HasPrefix(ln, "## "):
			bodyXML = append(bodyXML, docsDocxPara(strings.TrimPrefix(ln, "## "), "Heading2"))
		case strings.HasPrefix(ln, "> "):
			bodyXML = append(bodyXML, docsDocxPara(ln[2:], "Quote"))
		case reBullet.MatchString(ln):
			bodyXML = append(bodyXML, docsDocxPara(reMDList.ReplaceAllString(ln, ""), "ListParagraph"))
		case reNumbered.MatchString(ln):
			bodyXML = append(bodyXML, docsDocxPara(reNumbered.ReplaceAllString(ln, ""), "ListParagraph"))
		default:
			bodyXML = append(bodyXML, docsDocxPara(ln, ""))
		}
	}
	ns := `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	document := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document ` + ns + `><w:body>` + strings.Join(bodyXML, "") + `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134"/></w:sectPr></w:body></w:document>`
	st := func(sid, name, rpr, ppr string) string {
		return `<w:style w:type="paragraph" w:styleId="` + sid + `"><w:name w:val="` + name + `"/><w:basedOn w:val="Normal"/><w:pPr>` + ppr + `</w:pPr><w:rPr>` + rpr + `</w:rPr></w:style>`
	}
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles ` + ns + `><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
		st("Title", "Title", `<w:b/><w:sz w:val="40"/>`, "") +
		st("Heading1", "heading 1", `<w:b/><w:sz w:val="32"/>`, "") +
		st("Heading2", "heading 2", `<w:b/><w:sz w:val="27"/>`, "") +
		st("Quote", "Quote", `<w:i/>`, `<w:ind w:left="567"/>`) +
		st("ListParagraph", "List Paragraph", "", `<w:ind w:left="567"/>`) + `</w:styles>`
	ct := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`
	rootRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`
	docRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range [][2]string{{"[Content_Types].xml", ct}, {"_rels/.rels", rootRels}, {"word/document.xml", document}, {"word/styles.xml", styles}, {"word/_rels/document.xml.rels", docRels}} {
		w, _ := zw.Create(f[0])
		_, _ = w.Write([]byte(f[1]))
	}
	_ = zw.Close()
	return buf.Bytes()
}

func docsDecodeText(raw []byte) string {
	if utf8.Valid(raw) {
		return strings.TrimPrefix(string(raw), "\ufeff")
	}
	if s, err := charmap.Windows1251.NewDecoder().Bytes(raw); err == nil {
		return string(s)
	}
	return string(raw)
}

func docsImportTXT(raw []byte, stem string) (string, string) {
	return stem, strings.ReplaceAll(docsDecodeText(raw), "\r\n", "\n")
}

func docsImportMD(raw []byte, stem string) (string, string) {
	text := strings.ReplaceAll(docsDecodeText(raw), "\r\n", "\n")
	title := stem
	if m := reH1Title.FindStringSubmatch(text); m != nil {
		title, text = strings.TrimSpace(m[1]), text[len(m[0]):]
	}
	return title, text
}

func docsImportSTDOC(raw []byte, stem string) (string, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", "", err
	}
	var meta M
	for _, f := range zr.File {
		if f.Name != "document.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", "", err
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return "", "", err
		}
		if json.Unmarshal(data, &meta) != nil {
			return "", "", errString("bad stdoc")
		}
	}
	if meta == nil {
		return "", "", errString("bad stdoc")
	}
	title := orEmpty(meta["title"], stem)
	if body, ok := meta["body"].(string); ok {
		return title, strings.ReplaceAll(body, "\r\n", "\n"), nil
	}
	var parts []string
	if segs, ok := meta["segments"].([]any); ok {
		for _, s := range segs {
			m, _ := s.(map[string]any)
			if m == nil {
				continue
			}
			if t, ok := m["t"]; ok {
				parts = append(parts, str(t))
			} else if img := str(m["img"]); img != "" {
				parts = append(parts, "\n![]("+img+")\n")
			}
		}
	}
	return title, strings.Join(parts, ""), nil
}

type errString string

func (e errString) Error() string { return string(e) }

const wNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

func docsImportDOCX(raw []byte, stem string) (string, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", "", err
	}
	read := func(name string) []byte {
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil
				}
				data, _ := io.ReadAll(rc)
				_ = rc.Close()
				return data
			}
		}
		return nil
	}
	docXML := read("word/document.xml")
	if len(docXML) == 0 {
		return "", "", errString("bad docx")
	}
	styles := map[string]string{}
	if st := read("word/styles.xml"); len(st) > 0 {
		dec := xml.NewDecoder(bytes.NewReader(st))
		var sid string
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "style" {
					sid = ""
					for _, a := range t.Attr {
						if a.Name.Local == "styleId" {
							sid = a.Value
						}
					}
				}
				if t.Name.Local == "name" && sid != "" {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							styles[sid] = a.Value
						}
					}
				}
			}
		}
	}
	type run struct {
		text         string
		bold, italic bool
	}
	type para struct {
		style string
		list  bool
		runs  []run
	}
	var paras []para
	dec := xml.NewDecoder(bytes.NewReader(docXML))
	var cur *para
	var curRun *run
	var inP, inR, inT bool
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				paras = append(paras, para{})
				cur = &paras[len(paras)-1]
				inP = true
			case "pStyle":
				if cur != nil {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							cur.style = a.Value
						}
					}
				}
			case "numPr":
				if cur != nil {
					cur.list = true
				}
			case "r":
				if cur != nil {
					cur.runs = append(cur.runs, run{})
					curRun = &cur.runs[len(cur.runs)-1]
					inR = true
				}
			case "b":
				if curRun != nil {
					curRun.bold = true
					for _, a := range t.Attr {
						if a.Name.Local == "val" && (a.Value == "0" || a.Value == "false" || a.Value == "none") {
							curRun.bold = false
						}
					}
				}
			case "i":
				if curRun != nil {
					curRun.italic = true
					for _, a := range t.Attr {
						if a.Name.Local == "val" && (a.Value == "0" || a.Value == "false" || a.Value == "none") {
							curRun.italic = false
						}
					}
				}
			case "t":
				inT = true
			case "tab":
				if curRun != nil {
					curRun.text += "\t"
				}
			case "br", "cr":
				if curRun != nil {
					curRun.text += "\n"
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				inP, cur = false, nil
			case "r":
				inR, curRun = false, nil
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT && curRun != nil && inP && inR {
				curRun.text += string(t)
			}
		}
	}
	var buf strings.Builder
	for _, p := range paras {
		name := strings.ToLower(orEmpty(styles[p.style], p.style))
		prefix := ""
		heading := false
		if m := reDocxHead.FindStringSubmatch(name); m != nil {
			n := integer(m[1])
			if n < 1 {
				n = 1
			}
			if n > 6 {
				n = 6
			}
			prefix = strings.Repeat("#", n) + " "
			heading = true
		} else if name == "title" || name == "название" {
			prefix, heading = "# ", true
		} else if p.list || strings.Contains(name, "list") {
			prefix = "- "
		} else if strings.Contains(name, "quote") || strings.Contains(name, "цитата") {
			prefix = "> "
		}
		var line strings.Builder
		for _, r := range p.runs {
			t := r.text
			if t == "" {
				continue
			}
			if (r.bold || r.italic) && strings.TrimSpace(t) != "" && !heading {
				mark := "*"
				if r.bold && r.italic {
					mark = "***"
				} else if r.bold {
					mark = "**"
				}
				lead := t[:len(t)-len(strings.TrimLeft(t, " \t"))]
				core := strings.TrimSpace(t)
				tail := t[len(strings.TrimRight(t, " \t")):]
				t = lead + mark + core + mark + tail
			}
			line.WriteString(t)
		}
		buf.WriteString(prefix + line.String() + "\n")
	}
	text := buf.String()
	title := stem
	if m := reDocxH1.FindStringSubmatch(text); m != nil {
		title, text = strings.TrimSpace(m[1]), text[len(m[0]):]
	}
	text = strings.TrimRight(text, "\n")
	if text != "" {
		text += "\n"
	}
	return title, text, nil
}

func docsImportBytes(filename string, raw []byte) (string, string, error) {
	stem := strings.TrimSuffix(path.Base(filename), path.Ext(filename))
	if stem == "" || stem == "." {
		stem = "doc"
	}
	ext := strings.ToLower(path.Ext(filename))
	switch ext {
	case ".stdoc":
		return docsImportSTDOC(raw, stem)
	case ".md", ".markdown":
		t, b := docsImportMD(raw, stem)
		return t, b, nil
	case ".docx":
		return docsImportDOCX(raw, stem)
	case ".txt", "":
		t, b := docsImportTXT(raw, stem)
		return t, b, nil
	}
	return "", "", errString("unsupported: " + ext)
}
