package docfmt

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/imaging"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/scheme"
)

// Segment — кусок текста или картинка, как в .stdoc.
type Segment struct {
	Text  string
	Image string
	Width int
}

// Content — документ для выгрузки и после чтения файла.
type Content struct {
	Segments []Segment
	Images   map[string][]byte
	Schemes  map[string]*scheme.Scheme
}

const pageW, pageH = 620, 880 // место для картинки на листе A4, px при 96 dpi

const htmlCSS = "body{font-family:'Segoe UI',sans-serif;max-width:860px;margin:2em auto;padding:0 1em;line-height:1.5;color:#1d2330}" +
	"h1,h2{line-height:1.25}blockquote{border-left:3px solid #aab;margin:.4em 0;padding-left:1em;color:#555}" +
	"code{background:#eef;padding:0 .2em;border-radius:3px}p{margin:.25em 0}mark{background:#ffe58a}" +
	"table{border-collapse:collapse;margin:.6em 0}td,th{border:1px solid #bbc;padding:.25em .6em}" +
	"th{background:#eef}ul.tasks{list-style:none;padding-left:1em}" +
	"nav.toc{border:1px solid #dde;padding:.4em 1em;margin-bottom:1.5em}nav.toc ul{list-style:none;padding:0}" +
	"nav.toc .l2{padding-left:1.2em}img{display:block;margin:.5em 0}@media print{nav.toc{display:none}}"

func mime(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return "image/png"
}

// expand: макет из нескольких страниц — отдельной картинкой на каждую, иначе на листе ничего не прочитать.
func (c Content) expand() (Content, error) {
	out := Content{Images: map[string][]byte{}}
	for k, v := range c.Images {
		out.Images[k] = v
	}
	for _, s := range c.Segments {
		d := c.Schemes[s.Image]
		if s.Image == "" || d == nil || d.Kind != "site" || len(d.Pages) < 2 {
			out.Segments = append(out.Segments, s)
			continue
		}
		for i := range d.Pages {
			one := *d
			one.Pages = d.Pages[i : i+1]
			raw, _, _, err := one.PNG()
			if err != nil {
				return out, err
			}
			name := fmt.Sprintf("%s-p%d.png", strings.TrimSuffix(s.Image, path.Ext(s.Image)), i+1)
			out.Images[name] = raw
			out.Segments = append(out.Segments, Segment{Image: name, Width: pageW}, Segment{Text: "\n"})
		}
	}
	return out, nil
}

type file struct {
	name string
	data []byte
}

func pack(files []file) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := z.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return buf.Bytes(), err
}

// TXT — текст без разметки.
func TXT(title string, c Content) []byte {
	t := ""
	for _, s := range c.Segments {
		t += s.Text
	}
	if h := strings.TrimSpace(title); h != "" {
		return []byte(h + "\n\n" + Plain(t))
	}
	return []byte(Plain(t))
}

// MD — Markdown; с картинками архив: document.md и папка files рядом.
func MD(title string, c Content) (raw []byte, zipped bool, err error) {
	var b strings.Builder
	if h := strings.TrimSpace(title); h != "" {
		b.WriteString("# " + h + "\n\n")
	}
	var files []file
	for _, s := range c.Segments {
		if s.Image == "" {
			b.WriteString(strings.ReplaceAll(s.Text, "\r\n", "\n"))
			continue
		}
		src := "files/" + path.Base(s.Image)
		if s.Width > 0 {
			fmt.Fprintf(&b, `<img src="%s" width="%d">`, src, s.Width)
		} else {
			b.WriteString("![](" + src + ")")
		}
		files = append(files, file{src, c.Images[s.Image]})
	}
	t := b.String()
	if !strings.HasSuffix(t, "\n") {
		t += "\n"
	}
	if len(files) == 0 {
		return []byte(t), false, nil
	}
	raw, err = pack(append([]file{{"document.md", []byte(t)}}, files...))
	return raw, true, err
}

// HTML — одна страница с картинками внутри.
func HTML(title string, c Content) ([]byte, error) {
	c, err := c.expand()
	if err != nil {
		return nil, err
	}
	var parts []string
	name := strings.TrimSpace(title)
	if name != "" {
		parts = append(parts, "<h1>"+esc(title)+"</h1>")
	}
	toc := true
	for _, s := range c.Segments {
		if s.Image == "" {
			parts = append(parts, toHTML(s.Text, toc))
			toc = false
			for _, l := range strings.Split(s.Text, "\n") {
				if name == "" {
					if r := []rune(strings.TrimSpace(l)); len(r) > 0 {
						name = string(r[:min(60, len(r))])
					}
				}
			}
			continue
		}
		style := ` style="max-width:100%"`
		if s.Width > 0 {
			style = fmt.Sprintf(` style="width:%dpx;max-width:100%%"`, s.Width)
		}
		parts = append(parts, `<img src="data:`+mime(s.Image)+";base64,"+base64.StdEncoding.EncodeToString(c.Images[s.Image])+`"`+style+">")
	}
	return []byte(`<!doctype html><html><head><meta charset="utf-8"><title>` + esc(name) + "</title><style>" + htmlCSS +
		"</style></head><body>" + strings.Join(parts, "\n") + "</body></html>"), nil
}

func fit(w, h, want int) (int, int) {
	if want == 0 {
		want = w
	}
	k := math.Min(float64(want)/float64(w), math.Min(pageW/float64(w), pageH/float64(h)))
	return max(1, int(math.RoundToEven(float64(w)*k))), max(1, int(math.RoundToEven(float64(h)*k)))
}

// xmlText — допустимый в XML текст.
func xmlText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s)
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func wordStyles() string {
	st := func(id, name, rpr, ppr string) string {
		return `<w:style w:type="paragraph" w:styleId="` + id + `"><w:name w:val="` + name + `"/><w:basedOn w:val="Normal"/><w:pPr>` + ppr + `</w:pPr><w:rPr>` + rpr + `</w:rPr></w:style>`
	}
	return xmlHead + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/>` +
		`<w:sz w:val="23"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="80" w:line="288" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
		st("Title", "Title", `<w:b/><w:sz w:val="40"/>`, `<w:spacing w:after="240"/>`) +
		st("Heading1", "heading 1", `<w:b/><w:sz w:val="32"/>`, `<w:keepNext/><w:spacing w:before="240" w:after="120"/><w:outlineLvl w:val="0"/>`) +
		st("Heading2", "heading 2", `<w:b/><w:sz w:val="27"/>`, `<w:keepNext/><w:spacing w:before="200" w:after="100"/><w:outlineLvl w:val="1"/>`) +
		st("Quote", "Quote", `<w:i/><w:color w:val="555555"/>`, `<w:pBdr><w:left w:val="single" w:sz="12" w:space="8" w:color="AAAAAA"/></w:pBdr><w:ind w:left="567"/>`) +
		st("ListParagraph", "List Paragraph", "", `<w:ind w:left="567" w:hanging="283"/>`) + `</w:styles>`
}

// DOCX — Word: заголовки, начертания, ссылки, списки, цитаты, таблицы, картинки.
func DOCX(title string, c Content) ([]byte, error) {
	c, err := c.expand()
	if err != nil {
		return nil, err
	}
	var body, rels strings.Builder
	var media []file
	links := map[string]string{}
	runX := func(t string, st style) string {
		p := ""
		for _, x := range []struct {
			on  bool
			xml string
		}{{st&stCode != 0, `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas"/>`}, {st&stB != 0, "<w:b/>"}, {st&stI != 0, "<w:i/>"},
			{st&stLink != 0, `<w:color w:val="1F5FBF"/>`}, {st&stHL != 0, `<w:highlight w:val="yellow"/>`},
			{st&(stU|stLink) != 0, `<w:u w:val="single"/>`}, {st&stCode != 0, `<w:shd w:val="clear" w:color="auto" w:fill="EEEEEE"/>`}} {
			if x.on {
				p += x.xml
			}
		}
		if p != "" {
			p = "<w:rPr>" + p + "</w:rPr>"
		}
		return "<w:r>" + p + `<w:t xml:space="preserve">` + xmlText(t) + "</w:t></w:r>"
	}
	runsX := func(rs []run, bold bool) string {
		out := ""
		for _, r := range rs {
			if bold {
				r.st |= stB
			}
			x := runX(r.text, r.st)
			if r.url != "" && safeURL(r.url) && !strings.HasPrefix(r.url, "#") {
				if links[r.url] == "" {
					links[r.url] = fmt.Sprintf("rIdLink%d", len(links)+1)
					rels.WriteString(`<Relationship Id="` + links[r.url] + `" Type="` + relNS + `/hyperlink" Target="` + esc(xmlSafe(r.url)) + `" TargetMode="External"/>`)
				}
				x = `<w:hyperlink r:id="` + links[r.url] + `">` + x + "</w:hyperlink>"
			}
			out += x
		}
		return out
	}
	table := func(rows [][]string) {
		cols := 0
		for _, r := range rows {
			cols = max(cols, len(r))
		}
		w := 9600 / cols
		body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/><w:tblBorders>`)
		for _, s := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
			body.WriteString(`<w:` + s + ` w:val="single" w:sz="4" w:space="0" w:color="AAB3C0"/>`)
		}
		body.WriteString("</w:tblBorders></w:tblPr><w:tblGrid>" + strings.Repeat(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, w), cols) + "</w:tblGrid>")
		for i, r := range rows {
			body.WriteString("<w:tr>")
			for k := 0; k < cols; k++ {
				cell := ""
				if k < len(r) {
					cell = r[k]
				}
				fmt.Fprintf(&body, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p>%s</w:p></w:tc>`, w, runsX(runs(cell), i == 0 && len(rows) > 1))
			}
			body.WriteString("</w:tr>")
		}
		body.WriteString("</w:tbl><w:p/>")
	}
	if t := strings.TrimSpace(title); t != "" {
		body.WriteString(`<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr>` + runX(t, 0) + "</w:p>")
	}
	styles := map[string]string{"h1": "Heading1", "h2": "Heading2", "quote": "Quote", "li": "ListParagraph", "task": "ListParagraph"}
	for _, s := range c.Segments {
		if s.Image == "" {
			t := strings.TrimSuffix(s.Text, "\n")
			if t == "" {
				continue
			}
			for _, b := range blocks(t) {
				if b.kind == "table" {
					table(b.rows)
					continue
				}
				p := ""
				if st := styles[b.kind]; st != "" {
					p = `<w:pPr><w:pStyle w:val="` + st + `"/></w:pPr>`
				}
				body.WriteString("<w:p>" + p + runsX(b.runs, false) + "</w:p>")
			}
			continue
		}
		raw := c.Images[s.Image]
		w, h, format, err := imaging.Size(raw)
		if err != nil || w == 0 || h == 0 { // битая картинка не должна сорвать выгрузку
			continue
		}
		ext := map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif"}[format]
		if ext == "" { // WebP Word не понимает
			var m string
			if raw, m, _, _, err = imaging.Clean(raw, 2400); err != nil {
				continue
			}
			if ext = ".png"; m == "image/jpeg" {
				ext = ".jpg"
			}
		}
		w, h = fit(w, h, s.Width)
		n := len(media) + 1
		name := fmt.Sprintf("image%d%s", n, ext)
		media = append(media, file{"word/media/" + name, raw})
		fmt.Fprintf(&rels, `<Relationship Id="rIdImg%d" Type="%s/image" Target="media/%s"/>`, n, relNS, name)
		cx, cy := w*9525, h*9525
		fmt.Fprintf(&body, `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="img%d"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
			`<pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="img%d"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rIdImg%d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
			`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
			cx, cy, n, n, n, n, n, cx, cy)
	}
	document := xmlHead + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="` + relNS + `" ` +
		`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
		`xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:body>` + body.String() + `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/>` +
		`<w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="0" w:footer="0" w:gutter="0"/></w:sectPr></w:body></w:document>`
	const pkg = "http://schemas.openxmlformats.org/package/2006/"
	const word = "application/vnd.openxmlformats-officedocument.wordprocessingml."
	return pack(append([]file{
		{"[Content_Types].xml", []byte(xmlHead + `<Types xmlns="` + pkg + `content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/>` +
			`<Override PartName="/word/document.xml" ContentType="` + word + `document.main+xml"/><Override PartName="/word/styles.xml" ContentType="` + word + `styles+xml"/></Types>`)},
		{"_rels/.rels", []byte(xmlHead + `<Relationships xmlns="` + pkg + `relationships"><Relationship Id="rId1" Type="` + relNS + `/officeDocument" Target="word/document.xml"/></Relationships>`)},
		{"word/document.xml", []byte(document)},
		{"word/styles.xml", []byte(wordStyles())},
		{"word/_rels/document.xml.rels", []byte(xmlHead + `<Relationships xmlns="` + pkg + `relationships"><Relationship Id="rIdStyles" Type="` + relNS + `/styles" Target="styles.xml"/>` + rels.String() + `</Relationships>`)},
	}, media...))
}

func xmlSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' {
			return -1
		}
		return r
	}, s)
}

// STDOC — файл программы (формат 2): она открывает его вместе с картинками и схемами.
func STDOC(title string, c Content, created, modified time.Time, kind string) ([]byte, error) {
	segs := []map[string]any{}
	var files []file
	words := ""
	for _, s := range c.Segments {
		if s.Image == "" {
			segs = append(segs, map[string]any{"t": s.Text})
			continue
		}
		x := map[string]any{"img": s.Image, "w": s.Width}
		files = append(files, file{s.Image, c.Images[s.Image]})
		if d := c.Schemes[s.Image]; d != nil {
			src := "schemes/" + strings.TrimSuffix(path.Base(s.Image), path.Ext(s.Image)) + ".json"
			x["scheme"] = src
			files = append(files, file{src, []byte(d.JSON())})
			words = strings.TrimSpace(words + " " + d.Words())
		}
		segs = append(segs, x)
	}
	meta := map[string]any{"format": 2, "title": title, "segments": segs}
	for k, t := range map[string]time.Time{"created": created, "modified": modified} {
		if !t.IsZero() {
			meta[k] = float64(t.UnixMicro()) / 1e6
		}
	}
	if kind != "" && kind != "text" {
		meta["kind"] = kind
	}
	if words != "" {
		r := []rune(words)
		meta["scheme_text"] = string(r[:min(20_000, len(r))])
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	if err := e.Encode(meta); err != nil {
		return nil, err
	}
	return pack(append([]file{{"document.json", b.Bytes()}}, files...))
}
