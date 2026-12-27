package api

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/textproc"
)

const txPreviewChars = 6000

func init() {
	on("POST", "/api/texts/pdf/preview", txPDFPreview)
	on("POST", "/api/texts/pdf/import", txPDFImport)
}

func txPageNo(s string) int {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		if strings.ContainsFunc(s, func(r rune) bool { return r > '9' }) {
			return 0
		}
		return 1 << 30
	}
	return min(n, 1<<30)
}

func txLoadPDF(f *txForm) (textproc.PDFResult, error) {
	first := max(1, txPageNo(f.get("first", "1")))
	last := txPageNo(f.get("last", ""))
	res, err := textproc.LoadPDF(f.data, first, last)
	if err != nil {
		return res, herr(400, err.Error())
	}
	return res, nil
}

// txPDFBook вызывается внутри уже занятого слота txHeavy.
func txPDFBook(f *txForm, extract bool) (string, error) {
	first := max(1, txPageNo(f.get("first", "1")))
	res, err := textproc.LoadPDF(f.data, first, txPageNo(f.get("last", "")))
	if err != nil {
		if extract {
			return "", herr(400, "PDF import failed: 400: "+err.Error())
		}
		return "", herr(400, err.Error())
	}
	if res.Scanned && strings.TrimSpace(res.Text) == "" {
		return "", herr(400, "PDF looks scanned (no text layer)")
	}
	return res.Text, nil
}

func txPDFForm(c *ctx) (*txForm, textproc.PDFResult, error) {
	f, err := txReadForm(c, "PDF")
	if err != nil {
		return nil, textproc.PDFResult{}, err
	}
	if len(f.data) == 0 {
		return nil, textproc.PDFResult{}, herr(400, "empty file")
	}
	done, err := txSlot(c)
	if err != nil {
		return nil, textproc.PDFResult{}, err
	}
	defer done()
	res, err := txLoadPDF(f)
	return f, res, err
}

func txPDFPreview(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	f, res, err := txPDFForm(c)
	if err != nil {
		return nil, err
	}
	name := f.name
	if name == "" {
		name = "book.pdf"
	}
	n := utf8.RuneCountInString(res.Text)
	return M{
		"filename": name, "total_pages": res.TotalPages, "first": res.First, "last": res.Last,
		"scanned": res.Scanned, "chars": n, "removed": res.Removed,
		"preview": cut(res.Text, txPreviewChars), "preview_truncated": n > txPreviewChars,
		"ok": strings.TrimSpace(res.Text) != "" && !res.Scanned,
	}, nil
}

func txPDFImport(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	f, res, err := txPDFForm(c)
	if err != nil {
		return nil, err
	}
	if res.Scanned || strings.TrimSpace(res.Text) == "" {
		return nil, herr(400, "PDF looks scanned (no text layer)")
	}
	if err := txAssertLen(c, res.Text); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(f.get("title", ""))
	if title == "" {
		title = f.name
		if title == "" {
			title = "book.pdf"
		}
		if i := strings.LastIndexByte(title, '.'); i >= 0 {
			title = title[:i]
		}
	}
	doc, err := c.a.DB.ImportMono(c, title, f.get("lang", "und"), "pdf", res.Text, p.ID)
	if err != nil {
		return nil, err
	}
	return txOut(doc), nil
}
