package textproc

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/ianaindex"
	xunicode "golang.org/x/text/encoding/unicode"
)

// MaxEpubBytes — предел распакованного содержимого EPUB.
const MaxEpubBytes = 80 << 20

const txMaxZipEntries = 50_000

var (
	txGStart = regexp.MustCompile(`(?im)^.*\*\*\*[` + txWS + `]*START OF (?:THE|THIS) PROJECT GUTENBERG E-?BOOK[^\n]*$`)
	txGEnd   = regexp.MustCompile(`(?i)\*\*\*[` + txWS + `]*END OF (?:THE|THIS) PROJECT GUTENBERG E-?BOOK|End of (?:the )?Project Gutenberg`)

	txBlock = txSet("p div br h1 h2 h3 h4 h5 h6 li tr section blockquote title v stanza subtitle empty-line pre")
	txSkip  = txSet("script style head binary noscript")
	txRaw   = txSet("script style xmp iframe noembed noframes")
	txRC    = txSet("textarea title")

	txRootfile = regexp.MustCompile(`full-path="([^"]+)"`)
	txItem     = regexp.MustCompile(`<(?:[\p{L}\p{N}_]+:)?item\b[^>]*>`)
	txItemID   = regexp.MustCompile(`\bid="([^"]+)"`)
	txHref     = regexp.MustCompile(`\bhref="([^"]+)"`)
	txItemref  = regexp.MustCompile(`<(?:[\p{L}\p{N}_]+:)?itemref\b[^>]*\bidref="([^"]+)"`)
	txFB2Enc   = regexp.MustCompile(`encoding="([^"]+)"`)

	errTxEpubLimit = errors.New("epub: uncompressed size limit exceeded")
)

const txWS = `\t\n\v\f\r \x{1c}-\x{1f}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func txNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func txReplaceUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	out.Grow(len(b))
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		out.WriteRune(r)
		b = b[n:]
	}
	return out.String()
}

func txUTF16(b []byte, order binary.ByteOrder, name string) (string, error) {
	if len(b)%2 != 0 {
		return "", fmt.Errorf("'%s' codec can't decode byte 0x%02x in position %d: truncated data", name, b[len(b)-1], len(b)-1)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u)), nil
}

func txCP1251(b []byte) (string, bool) {
	if bytes.IndexByte(b, 0x98) >= 0 {
		return "", false
	}
	out, err := charmap.Windows1251.NewDecoder().Bytes(b)
	return string(out), err == nil
}

// DecodeText определяет кодировку: utf-16 с BOM, utf-8 или cp1251.
func DecodeText(raw []byte) (string, error) {
	var text string
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}):
		s, err := txUTF16(raw[2:], binary.LittleEndian, "utf-16-le")
		if err != nil {
			return "", err
		}
		text = s
	case bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		s, err := txUTF16(raw[2:], binary.BigEndian, "utf-16-be")
		if err != nil {
			return "", err
		}
		text = s
	case utf8.Valid(raw):
		text = string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	default:
		s, ok := txCP1251(raw)
		if !ok {
			s = txReplaceUTF8(raw)
		}
		text = s
	}
	return txNewlines(text), nil
}

// StripGutenberg убирает шапку и лицензию Project Gutenberg.
func StripGutenberg(text string) string {
	s := txGStart.FindStringIndex(text)
	if s == nil {
		return text
	}
	body := text[s[1]:]
	for off := 0; off < len(body); {
		e := txGEnd.FindStringIndex(body[off:])
		if e == nil {
			break
		}
		st, en := off+e[0], off+e[1]
		if body[st] == '*' || txGutenbergBoundary(body[en:]) {
			body = body[:strings.LastIndexByte(body[:st], '\n')+1]
			break
		}
		off = en
	}
	return strings.Trim(body, "\n") + "\n"
}

// txGutenbergBoundary — '?s?\b после «Project Gutenberg».
func txGutenbergBoundary(rest string) bool {
	edge := func(s string) bool { return s == "" || !txPyWord(txFirst(s)) }
	if edge(rest) {
		return true
	}
	if rest[0] == '\'' {
		rest = rest[1:]
	}
	return rest != "" && rest[0]|0x20 == 's' && edge(rest[1:])
}

func txPyWord(r rune) bool { return r == '_' || txWord(r) }

type txHTML struct {
	out  strings.Builder
	skip int
}

func txTagName(t string) string {
	t = strings.ToLower(t)
	if i := strings.LastIndexByte(t, ':'); i >= 0 {
		return t[i+1:]
	}
	return t
}

func (h *txHTML) start(tag string) {
	t := txTagName(tag)
	if txSkip[t] {
		h.skip++
	} else if txBlock[t] {
		h.out.WriteString("\n\n")
	}
}

func (h *txHTML) end(tag string) {
	t := txTagName(tag)
	if txSkip[t] {
		h.skip = max(0, h.skip-1)
	} else if txBlock[t] {
		h.out.WriteString("\n\n")
	}
}

func (h *txHTML) data(s string, unescape bool) {
	if h.skip > 0 || s == "" {
		return
	}
	if unescape {
		s = html.UnescapeString(s)
	}
	h.out.WriteString(s)
}

func txAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// txTagEnd находит '>' с учётом кавычек атрибутов.
func txTagEnd(s string, i int) int {
	var q byte
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '>':
			return i
		}
	}
	return -1
}

func txNameEnd(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\n', '\r', '\f', '/', '>':
			return i
		}
		i++
	}
	return i
}

func txCloseOf(s, tag string, from int) int {
	for from < len(s) {
		k := strings.Index(s[from:], "</")
		if k < 0 {
			return -1
		}
		at := from + k
		st := at + 2
		if st+len(tag) <= len(s) && strings.EqualFold(s[st:st+len(tag)], tag) {
			e := st + len(tag)
			if e == len(s) || strings.IndexByte(" \t\n\r\f/>", s[e]) >= 0 {
				return at
			}
		}
		from = st
	}
	return -1
}

func txParseHTML(src string) string {
	h := &txHTML{}
	h.out.Grow(len(src))
	i := 0
	for i < len(src) {
		k := strings.IndexByte(src[i:], '<')
		if k < 0 {
			h.data(src[i:], true)
			break
		}
		h.data(src[i:i+k], true)
		i += k
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			e := strings.Index(rest[4:], "-->")
			if e < 0 {
				return h.out.String()
			}
			i += 4 + e + 3
		case strings.HasPrefix(rest, "<![CDATA["):
			e := strings.Index(rest, "]]>")
			if e < 0 {
				return h.out.String()
			}
			i += e + 3
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			e := strings.IndexByte(rest, '>')
			if e < 0 {
				return h.out.String()
			}
			i += e + 1
		case strings.HasPrefix(rest, "</"):
			if len(rest) > 2 && txAlpha(rest[2]) {
				e := txTagEnd(src, i+2)
				if e < 0 {
					return h.out.String()
				}
				h.end(src[i+2 : txNameEnd(src, i+2)])
				i = e + 1
				continue
			}
			e := strings.IndexByte(rest, '>')
			if e < 0 {
				return h.out.String()
			}
			i += e + 1
		case len(rest) > 1 && txAlpha(rest[1]):
			ne := txNameEnd(src, i+1)
			e := txTagEnd(src, ne)
			if e < 0 {
				return h.out.String()
			}
			tag := strings.ToLower(src[i+1 : ne])
			selfClose := e > ne && src[e-1] == '/'
			h.start(tag)
			i = e + 1
			if selfClose {
				h.end(tag)
				continue
			}
			if txRaw[tag] || txRC[tag] {
				c := txCloseOf(src, tag, i)
				if c < 0 {
					h.data(src[i:], txRC[tag])
					return h.out.String()
				}
				h.data(src[i:c], txRC[tag])
				i = c
			}
		default:
			h.data("<", false)
			i++
		}
	}
	return h.out.String()
}

// HTMLToText превращает разметку в простой текст с абзацами.
func HTMLToText(src string) string {
	text := html.UnescapeString(txParseHTML(src))
	var paras []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		p := txStrip(txCollapse(strings.Join(cur, " ")))
		if p != "" {
			paras = append(paras, p)
		}
		cur = cur[:0]
	}
	// Абзацы разделяет пустая строка (\n\s*\n).
	for _, line := range strings.Split(text, "\n") {
		if txStrip(line) == "" {
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return strings.Join(paras, "\n\n") + "\n"
}

func txCollapse(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prev := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\u00a0' {
			if !prev {
				b.WriteByte(' ')
			}
			prev = true
			continue
		}
		prev = false
		b.WriteRune(r)
	}
	return b.String()
}

func txEpub(raw []byte, budget int64) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return "", errors.New("epub: File is not a zip file")
	}
	if len(z.File) > txMaxZipEntries {
		return "", errTxEpubLimit
	}
	var declared uint64
	files := make(map[string]*zip.File, len(z.File))
	for _, f := range z.File {
		if f.UncompressedSize64 > uint64(budget) {
			return "", errTxEpubLimit
		}
		declared += f.UncompressedSize64
		if declared > uint64(budget) {
			return "", errTxEpubLimit
		}
		files[f.Name] = f
	}
	var used int64
	read := func(name string) (string, error) {
		f := files[name]
		if f == nil {
			return "", fmt.Errorf("epub: \"There is no item named '%s' in the archive\"", name)
		}
		rc, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("epub: %v", err)
		}
		defer rc.Close()
		left := budget - used
		data, err := io.ReadAll(io.LimitReader(rc, left+1))
		used += int64(len(data))
		if used > budget {
			return "", errTxEpubLimit
		}
		if err != nil {
			return "", fmt.Errorf("epub: %v", err)
		}
		return txReplaceUTF8(data), nil
	}
	cont, err := read("META-INF/container.xml")
	if err != nil {
		return "", err
	}
	m := txRootfile.FindStringSubmatch(cont)
	if m == nil {
		return "", errors.New("epub: no rootfile")
	}
	opf, err := read(m[1])
	if err != nil {
		return "", err
	}
	base := ""
	if i := strings.LastIndexByte(m[1], '/'); i >= 0 {
		base = m[1][:i]
	}
	items := map[string]string{}
	for _, tag := range txItem.FindAllString(opf, -1) {
		id, href := txItemID.FindStringSubmatch(tag), txHref.FindStringSubmatch(tag)
		if id != nil && href != nil {
			items[id[1]] = href[1]
		}
	}
	var parts []string
	total := 0
	for _, ref := range txItemref.FindAllStringSubmatch(opf, -1) {
		href := items[ref[1]]
		if href == "" {
			continue
		}
		href, _, _ = strings.Cut(html.UnescapeString(href), "#")
		p := href
		if base != "" && !strings.HasPrefix(href, "/") {
			p = base + "/" + href
		}
		p = path.Clean(p)
		if files[p] == nil {
			continue
		}
		src, err := read(p)
		if err != nil {
			return "", err
		}
		part := HTMLToText(src)
		total += len(part)
		if int64(total) > budget {
			return "", errTxEpubLimit
		}
		if txStrip(part) != "" {
			parts = append(parts, part)
		}
	}
	return StripGutenberg(strings.Join(parts, "\n")), nil
}

func txDecodeAs(raw []byte, enc string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(enc))
	switch strings.ReplaceAll(name, "_", "-") {
	case "utf-8", "utf8", "u8":
		return string(raw), utf8.Valid(raw)
	case "utf-8-sig":
		return string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))), utf8.Valid(raw)
	case "cp1251", "windows-1251", "1251":
		return txCP1251(raw)
	case "ascii", "us-ascii":
		for _, c := range raw {
			if c >= 0x80 {
				return "", false
			}
		}
		return string(raw), true
	case "latin-1", "latin1", "iso-8859-1", "iso8859-1", "l1":
		out, err := charmap.ISO8859_1.NewDecoder().Bytes(raw)
		return string(out), err == nil
	case "utf-16", "utf16":
		out, err := xunicode.UTF16(xunicode.LittleEndian, xunicode.UseBOM).NewDecoder().Bytes(raw)
		return string(out), err == nil && len(raw)%2 == 0
	}
	var e encoding.Encoding
	e, err := ianaindex.IANA.Encoding(name)
	if err != nil || e == nil {
		e, err = htmlindex.Get(name)
		if err != nil || e == nil {
			return "", false
		}
	}
	out, err := e.NewDecoder().Bytes(raw)
	if err != nil || bytes.Contains(out, []byte("\uFFFD")) {
		return "", false
	}
	return string(out), true
}

// ExtractText достаёт текст книги (txt, html, epub, fb2). PDF сюда не передаётся.
func ExtractText(filename string, raw []byte) (string, error) {
	name := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(name, ".epub"):
		return txEpub(raw, MaxEpubBytes)
	case strings.HasSuffix(name, ".fb2"):
		enc := "utf-8"
		if m := txFB2Enc.FindSubmatch(raw[:min(200, len(raw))]); m != nil {
			enc = string(m[1])
		}
		src, ok := txDecodeAs(raw, enc)
		if !ok {
			var err error
			if src, err = DecodeText(raw); err != nil {
				return "", err
			}
		}
		return HTMLToText(src), nil
	}
	text, err := DecodeText(raw)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".htm") || strings.HasSuffix(name, ".xhtml") {
		text = HTMLToText(text)
	}
	return StripGutenberg(text), nil
}
