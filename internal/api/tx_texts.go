package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/textproc"
)

const (
	txMaxBook  = 20 << 20
	txMaxField = 64 << 10
	txMaxParts = 32
)

// txHeavy ограничивает число одновременных разборов книг.
var txHeavy = make(chan struct{}, 4)

func init() {
	on("POST", "/api/texts/upload", txUpload)
	on("POST", "/api/texts/extract", txExtract)
	on("POST", "/api/texts/bilingual", txBilingual)
	on("POST", "/api/texts/glue-fix", txGlueFix)
}

func txOut(d *store.TextDoc) M {
	return M{"id": d.ID, "title": d.Title, "lang": d.Lang, "source": d.Source}
}

func txAssertLen(c *ctx, text string) error {
	if utf8.RuneCountInString(text) > c.a.MaxChars {
		return herr(413, fmt.Sprintf("text too long (max %d characters)", c.a.MaxChars))
	}
	return nil
}

func txSlot(c *ctx) (func(), error) {
	select {
	case txHeavy <- struct{}{}:
		return func() { <-txHeavy }, nil
	case <-c.Done():
		return nil, c.Err()
	}
}

type txForm struct {
	name   string
	data   []byte
	fields map[string]string
}

func (f *txForm) get(k, def string) string {
	if v := f.fields[k]; v != "" {
		return v
	}
	return def
}

func txTooLarge(label string) error {
	return herr(413, fmt.Sprintf("%s too large (max %d bytes)", label, txMaxBook))
}

// txReadForm читает multipart-форму, обрывая слишком большой файл.
func txReadForm(c *ctx, label string) (*txForm, error) {
	defer c.r.Body.Close()
	limit := int64(txMaxBook + 1<<20)
	if c.r.ContentLength > limit {
		return nil, txTooLarge(label)
	}
	c.r.Body = http.MaxBytesReader(c.w, c.r.Body, limit)
	mr, err := c.r.MultipartReader()
	if err != nil {
		return nil, herr(422, "file required")
	}
	f := &txForm{fields: map[string]string{}}
	got := false
	bad := func(err error) error {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return txTooLarge(label)
		}
		return herr(400, "invalid multipart form")
	}
	for parts := 0; ; parts++ {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, bad(err)
		}
		if parts >= txMaxParts {
			return nil, herr(400, "too many form fields")
		}
		_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		key := params["name"]
		fname, isFile := params["filename"]
		if key == "file" && isFile {
			data, err := io.ReadAll(io.LimitReader(p, txMaxBook+1))
			if err != nil {
				return nil, bad(err)
			}
			if len(data) > txMaxBook {
				return nil, txTooLarge(label)
			}
			f.name, f.data, got = strings.ToValidUTF8(fname, "\uFFFD"), data, true
			continue
		}
		if isFile {
			continue
		}
		v, err := io.ReadAll(io.LimitReader(p, txMaxField+1))
		if err != nil {
			return nil, bad(err)
		}
		if len(v) > txMaxField {
			return nil, herr(413, "form field too large")
		}
		f.fields[key] = strings.ToValidUTF8(string(v), "\uFFFD")
	}
	if !got {
		return nil, herr(422, "file required")
	}
	return f, nil
}

func txBookText(f *txForm, extract bool) (string, bool, error) {
	name := strings.ToLower(f.name)
	if strings.HasSuffix(name, ".pdf") {
		text, err := txPDFBook(f, extract)
		return text, true, err
	}
	text, err := textproc.ExtractText(name, f.data)
	if err != nil {
		return "", false, herr(400, err.Error())
	}
	return text, false, nil
}

func txBook(c *ctx, extract bool) (*txForm, string, bool, error) {
	f, err := txReadForm(c, "book")
	if err != nil {
		return nil, "", false, err
	}
	done, err := txSlot(c)
	if err != nil {
		return nil, "", false, err
	}
	defer done()
	text, pdf, err := txBookText(f, extract)
	if err != nil {
		return nil, "", false, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, "", false, herr(400, "empty file")
	}
	if err := txAssertLen(c, text); err != nil {
		return nil, "", false, err
	}
	return f, text, pdf, nil
}

func txExtract(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	_, text, _, err := txBook(c, true)
	if err != nil {
		return nil, err
	}
	return M{"text": text, "chars": utf8.RuneCountInString(text)}, nil
}

func txUpload(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	f, text, pdf, err := txBook(c, false)
	if err != nil {
		return nil, err
	}
	source := "upload"
	if pdf {
		source = "pdf"
	}
	title := f.get("title", f.name)
	if title == "" {
		title = "upload"
	}
	doc, err := c.a.DB.ImportMono(c, title, f.get("lang", "und"), source, text, p.ID)
	if err != nil {
		return nil, err
	}
	return txOut(doc), nil
}

// txJSON читает JSON-тело с ограничением размера.
func txJSON(c *ctx, fields int) (M, error) {
	defer c.r.Body.Close()
	limit := int64(c.a.MaxChars)*int64(fields)*6 + 1<<20
	var m M
	err := json.NewDecoder(http.MaxBytesReader(c.w, c.r.Body, limit)).Decode(&m)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, herr(413, fmt.Sprintf("text too long (max %d characters)", c.a.MaxChars))
		}
		return nil, herr(422, "invalid json")
	}
	if m == nil {
		return nil, herr(422, "invalid json")
	}
	return m, nil
}

func txStr(m M, k, def string) (string, error) {
	v, ok := m[k]
	if !ok {
		return def, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", herr(422, "invalid "+k)
	}
	return s, nil
}

func txRequired(c *ctx, m M, k string) (string, error) {
	if _, ok := m[k]; !ok {
		return "", herr(422, k+" required")
	}
	s, err := txStr(m, k, "")
	if err != nil {
		return "", err
	}
	if n := utf8.RuneCountInString(s); n < 1 || n > c.a.MaxChars {
		return "", herr(422, "invalid "+k)
	}
	return s, nil
}

func txLangCode(s, def string) string {
	if s == "" {
		s = def
	}
	s = cut(strings.ToLower(strings.TrimSpace(s)), 8)
	if s == "" {
		return def
	}
	return s
}

func txBilingual(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	m, err := txJSON(c, 2)
	if err != nil {
		return nil, err
	}
	original, err := txRequired(c, m, "original")
	if err != nil {
		return nil, err
	}
	translation, err := txRequired(c, m, "translation")
	if err != nil {
		return nil, err
	}
	opts := map[string]string{"title": "", "author": "", "lang_src": "en", "lang_tgt": "ru", "source_kind": "mt"}
	for k, def := range opts {
		if opts[k], err = txStr(m, k, def); err != nil {
			return nil, err
		}
	}
	kind := strings.ToLower(strings.TrimSpace(opts["source_kind"]))
	if kind != "pd" && kind != "mt" && kind != "mixed" {
		kind = "mt"
	}
	title := strings.TrimSpace(opts["title"])
	if author := strings.TrimSpace(opts["author"]); author != "" {
		if title != "" {
			title += " — " + author
		} else {
			title = author
		}
	}
	if utf8.RuneCountInString(strings.TrimSpace(original)) < 20 || utf8.RuneCountInString(strings.TrimSpace(translation)) < 20 {
		return nil, herr(400, "both original and translation required")
	}
	if title == "" {
		title = "Bilingual"
	}
	done, err := txSlot(c)
	if err != nil {
		return nil, err
	}
	defer done()
	doc, err := c.a.DB.ImportBilingual(c, title, txLangCode(opts["lang_src"], "en"), txLangCode(opts["lang_tgt"], "ru"),
		"bilingual_"+kind, original, translation, p.ID)
	if err != nil {
		return nil, err
	}
	return txOut(doc), nil
}

func txTextID(v any) (int64, error) {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x), nil
		}
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n, nil
		}
	case bool:
		return int64(b2i(x)), nil
	}
	return 0, herr(422, "invalid text_id")
}

func txGlueFix(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	m, err := txJSON(c, 1)
	if err != nil {
		return nil, err
	}
	base, err := txStr(m, "text", "")
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(base) > c.a.MaxChars {
		return nil, herr(422, "invalid text")
	}
	lang := ""
	if v := m["lang"]; v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, herr(422, "invalid lang")
		}
		if s == "en" || s == "ru" {
			lang = s
		}
	}
	var doc *store.TextDoc
	if v := m["text_id"]; v != nil {
		id, err := txTextID(v)
		if err != nil {
			return nil, err
		}
		ok, err := c.a.DB.CanWrite(c, p.ID, id)
		if errors.Is(err, store.ErrNotFound) || err == nil && !ok {
			return nil, herr(404, "text not found")
		}
		if err != nil {
			return nil, err
		}
		if doc, err = c.a.DB.TextByID(c, id); err != nil {
			return nil, err
		}
		if strings.TrimSpace(base) == "" {
			if base, err = c.a.DB.EnsurePrepared(c, doc, nil); err != nil {
				return nil, err
			}
		}
	}
	if err := txAssertLen(c, base); err != nil {
		return nil, err
	}
	next, fixes := textproc.RepairGlue(base, lang)
	saved := false
	if doc != nil && len(fixes) > 0 && doc.Prepared == base {
		if saved, err = c.a.DB.ReplacePrepared(c, p.ID, doc.ID, base, next); err != nil {
			return nil, err
		}
	}
	list := make([][3]int, 0, len(fixes))
	for _, f := range fixes {
		list = append(list, [3]int{f.Start, f.End, utf8.RuneCountInString(f.Split)})
	}
	return M{"text": next, "count": len(fixes), "examples": textproc.GlueExamples(fixes, 8), "fixes": list, "saved": saved}, nil
}
