package docfmt

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/scheme"
)

const maxUnpacked = 64_000_000

type archive map[string]*zip.File

// open читает чужой архив: маленький файл не должен развернуться в гигабайты.
func open(raw []byte) (archive, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	total := uint64(0)
	out := archive{}
	for _, f := range z.File {
		total += f.UncompressedSize64
		out[f.Name] = f
	}
	if len(z.File) > 20_000 || total > maxUnpacked && total > 12*uint64(len(raw)) {
		return nil, errors.New("file is too big when unpacked")
	}
	return out, nil
}

func (a archive) read(name string) ([]byte, error) {
	f := a[name]
	if f == nil {
		return nil, fmt.Errorf("no %s", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
}

var rxTitle = regexp.MustCompile(`^\s*#\s+([^\n]+?)\s*(?:\n+|$)`)

func decode(raw []byte) string {
	if !utf8.Valid(raw) {
		if s, err := charmap.Windows1251.NewDecoder().Bytes(raw); err == nil {
			raw = s
		}
	}
	return strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
}

// Read разбирает файл документа: заголовок, содержимое и вид (text, flow, site).
func Read(filename string, raw []byte) (title string, c Content, kind string, err error) {
	filename = path.Base(strings.ReplaceAll(filename, `\`, "/"))
	ext := strings.ToLower(path.Ext(filename))
	stem := strings.TrimSuffix(filename, path.Ext(filename))
	if stem == "" || stem == "." {
		stem = "doc"
	}
	kind = "text"
	switch ext {
	case ".stdoc":
		title, c, kind, err = readSTDOC(raw)
	case ".md", ".markdown":
		t := decode(raw)
		if m := rxTitle.FindStringSubmatch(t); m != nil {
			title, t = strings.TrimSpace(m[1]), t[len(m[0]):]
		}
		c.Segments = []Segment{{Text: t}}
	case ".docx":
		title, c, err = readDOCX(raw)
	case ".txt", "":
		c.Segments = []Segment{{Text: decode(raw)}}
	default:
		err = errors.New("unsupported: " + ext)
	}
	if title == "" {
		title = stem
	}
	return title, c, kind, err
}

func readSTDOC(raw []byte) (string, Content, string, error) {
	c := Content{Images: map[string][]byte{}, Schemes: map[string]*scheme.Scheme{}}
	z, err := open(raw)
	if err != nil {
		return "", c, "", err
	}
	data, err := z.read("document.json")
	if err != nil {
		return "", c, "", err
	}
	var meta struct {
		Title    any     `json:"title"`
		Body     *string `json:"body"`
		Kind     any     `json:"kind"`
		Segments []any   `json:"segments"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return "", c, "", err
	}
	title, _ := meta.Title.(string)
	if meta.Body != nil { // прежняя выгрузка сайта
		c.Segments = []Segment{{Text: strings.ReplaceAll(*meta.Body, "\r\n", "\n")}}
		return title, c, "text", nil
	}
	for _, x := range meta.Segments {
		s, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if t, ok := s["t"].(string); ok {
			c.Segments = append(c.Segments, Segment{Text: strings.ReplaceAll(t, "\r\n", "\n")})
			continue
		}
		name, _ := s["img"].(string)
		if name == "" {
			continue
		}
		w, _ := s["w"].(float64)
		if w < 0 || w >= 10_000 {
			w = 0
		}
		if src, _ := s["scheme"].(string); strings.HasPrefix(src, "schemes/") {
			if b, err := z.read(src); err == nil {
				if d, err := scheme.Clean(b); err == nil {
					c.Schemes[name] = d
				}
			}
		}
		if c.Schemes[name] == nil && strings.HasPrefix(name, "images/") {
			if b, err := z.read(name); err == nil {
				c.Images[name] = b
			}
		}
		c.Segments = append(c.Segments, Segment{Image: name, Width: int(w)})
	}
	kind, _ := meta.Kind.(string)
	if kind != "flow" && kind != "site" || len(c.Schemes) == 0 {
		kind = "text"
	}
	return title, c, kind, nil
}

// node — узел XML; у чужого файла DTD не разбираем.
type node struct {
	name  string
	attrs map[string]string
	text  string
	kids  []*node
}

func parseXML(raw []byte) (*node, error) {
	if bytes.Contains(raw, []byte("<!DOCTYPE")) || bytes.Contains(raw, []byte("<!ENTITY")) {
		return nil, errors.New("unexpected XML")
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	root := &node{}
	stack := []*node{root}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch x := t.(type) {
		case xml.StartElement:
			if len(stack) > 200 {
				return nil, errors.New("XML is too deep")
			}
			n := &node{name: x.Name.Local, attrs: map[string]string{}}
			for _, a := range x.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			top.kids = append(top.kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			top.text += string(x)
		}
	}
	return root, nil
}

func (n *node) find(name string) *node {
	if n == nil {
		return nil
	}
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (n *node) each(name string, f func(*node)) {
	for _, k := range n.kids {
		if k.name == name {
			f(k)
		}
		k.each(name, f)
	}
}

func (n *node) runText() string {
	s := ""
	for _, k := range n.kids {
		switch k.name {
		case "t":
			s += k.text
		case "tab":
			s += "\t"
		case "br", "cr":
			s += "\n"
		}
	}
	return s
}

func (n *node) flag(name string) bool {
	k := n.find(name)
	if k == nil {
		return false
	}
	v, ok := k.attrs["val"]
	return !ok || v != "0" && v != "false" && v != "none"
}

var (
	rxHead    = regexp.MustCompile(`(?:heading|заголовок)\s*(\d)`)
	rxPadded  = regexp.MustCompile(`(?s)^(\s*)(.*?)(\s*)$`)
	rxBadURL  = regexp.MustCompile(`[\s()]`)
	rxBulletT = regexp.MustCompile(`^\s*[•·▪◦]\s+`)
	rxBox     = regexp.MustCompile(`^\s*([☐☑])\s+`)
	rxDocH1   = regexp.MustCompile(`^#\s+([^\n]+?)\n+`)
)

func readDOCX(raw []byte) (string, Content, error) {
	c := Content{Images: map[string][]byte{}}
	z, err := open(raw)
	if err != nil {
		return "", c, err
	}
	doc, err := z.read("word/document.xml")
	if err != nil {
		return "", c, err
	}
	root, err := parseXML(doc)
	if err != nil {
		return "", c, err
	}
	rels, styles := map[string]string{}, map[string]string{}
	if b, err := z.read("word/_rels/document.xml.rels"); err == nil {
		if x, err := parseXML(b); err == nil {
			x.each("Relationship", func(n *node) { rels[n.attrs["Id"]] = n.attrs["Target"] })
		}
	}
	if b, err := z.read("word/styles.xml"); err == nil {
		if x, err := parseXML(b); err == nil {
			x.each("style", func(n *node) {
				if k := n.find("name"); k != nil {
					styles[n.attrs["styleId"]] = k.attrs["val"]
				}
			})
		}
	}
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			c.Segments = append(c.Segments, Segment{Text: buf.String()})
			buf.Reset()
		}
	}
	para := func(p *node) {
		ppr := p.find("pPr")
		id := ""
		if s := ppr.find("pStyle"); s != nil {
			id = s.attrs["val"]
		}
		name := styles[id]
		if name == "" {
			name = id
		}
		name = strings.ToLower(name)
		prefix, head := "", false
		if m := rxHead.FindStringSubmatch(name); m != nil {
			head = true
			prefix = strings.Repeat("#", max(1, min(6, int(m[1][0]-'0')))) + " "
		} else if name == "title" || name == "название" {
			prefix = "# "
		} else if ppr.find("numPr") != nil || strings.Contains(name, "list") {
			prefix = "- "
		} else if strings.Contains(name, "quote") || strings.Contains(name, "цитата") {
			prefix = "> "
		}
		href := map[*node]string{}
		p.each("hyperlink", func(h *node) { h.each("r", func(r *node) { href[r] = rels[h.attrs["id"]] }) })
		line := ""
		p.each("r", func(r *node) {
			r.each("blip", func(b *node) {
				target := rels[b.attrs["embed"]]
				member := "word/" + strings.TrimPrefix(strings.TrimLeft(target, "/"), "word/")
				ext := strings.ToLower(path.Ext(member))
				if target == "" || z[member] == nil || !strings.Contains(" .png .jpg .jpeg .gif .bmp .webp ", " "+ext+" ") {
					return
				}
				data, err := z.read(member)
				if err != nil {
					return
				}
				buf.WriteString(prefix + line)
				line, prefix = "", ""
				flush()
				if ext == ".jpeg" {
					ext = ".jpg"
				}
				nm := fmt.Sprintf("images/%d%s", len(c.Images)+1, ext)
				c.Images[nm] = data
				c.Segments = append(c.Segments, Segment{Image: nm})
			})
			t := r.runText()
			if t == "" {
				return
			}
			rpr := r.find("rPr")
			b, i := rpr.flag("b"), rpr.flag("i")
			if (b || i) && strings.TrimSpace(t) != "" && !head {
				mark := "*"
				if b && i {
					mark = "***"
				} else if b {
					mark = "**"
				}
				m := rxPadded.FindStringSubmatch(t)
				t = m[1] + mark + m[2] + mark + m[3]
			}
			if u := href[r]; (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "mailto:")) && !rxBadURL.MatchString(u) {
				t = "[" + t + "](" + u + ")"
			}
			line += t
		})
		if m := rxBulletT.FindString(line); m != "" { // маркер списка набран текстом
			if line = line[len(m):]; !strings.HasPrefix(prefix, "-") {
				prefix = "- "
			}
		}
		if m := rxBox.FindStringSubmatch(line); m != nil {
			if line, prefix = line[len(m[0]):], "- [ ] "; m[1] == "☑" {
				prefix = "- [x] "
			}
		}
		buf.WriteString(prefix + line + "\n")
	}
	table := func(t *node) {
		var rows [][]string
		cols := 0
		t.each("tr", func(tr *node) {
			var row []string
			tr.each("tc", func(tc *node) {
				var ps []string
				tc.each("p", func(p *node) {
					s := ""
					p.each("r", func(r *node) { s += r.runText() })
					ps = append(ps, s)
				})
				row = append(row, strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(ps, " "), "|", "/")), " "))
			})
			if len(row) > 0 {
				rows = append(rows, row)
				cols = max(cols, len(row))
			}
		})
		for i, r := range rows {
			buf.WriteString("| " + strings.Join(append(r, make([]string, cols-len(r))...), " | ") + " |\n")
			if i == 0 {
				buf.WriteString("|" + strings.Repeat("---|", cols) + "\n")
			}
		}
	}
	var walk func(n *node)
	walk = func(n *node) {
		for _, k := range n.kids {
			switch k.name {
			case "p":
				para(k)
			case "tbl":
				pics := false
				k.each("blip", func(*node) { pics = true })
				if pics { // снимок в таблицу Markdown не поместить: читаем подряд
					k.each("p", para)
				} else {
					table(k)
				}
			case "sdt", "sdtContent", "smartTag", "ins":
				walk(k)
			}
		}
	}
	if b := root.find("document").find("body"); b != nil {
		walk(b)
	}
	flush()
	if n := len(c.Segments); n > 0 && c.Segments[n-1].Image == "" {
		c.Segments[n-1].Text = strings.TrimRight(c.Segments[n-1].Text, "\n") + "\n"
	}
	title := ""
	for i, s := range c.Segments {
		if s.Image == "" {
			if m := rxDocH1.FindStringSubmatch(s.Text); m != nil {
				title, c.Segments[i].Text = strings.TrimSpace(m[1]), s.Text[len(m[0]):]
			}
			break
		}
	}
	return title, c, nil
}
