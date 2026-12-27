package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/api"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func txForm(c *client, want int, url, name string, data []byte, fields ...string) map[string]any {
	c.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	if name != "" {
		f, _ := w.CreateFormFile("file", name)
		f.Write(data)
	}
	for i := 0; i+1 < len(fields); i += 2 {
		w.WriteField(fields[i], fields[i+1])
	}
	w.Close()
	hdr := []string{"Content-Type", w.FormDataContentType()}
	if c.tok != "" {
		hdr = append(hdr, "Authorization", "Bearer "+c.tok)
	}
	r := call(c.h, "POST", url, b.String(), hdr...)
	if r.Code != want {
		c.t.Fatalf("%s: %d, want %d: %.300s", url, r.Code, want, r.Body.String())
	}
	var out map[string]any
	json.Unmarshal(r.Body.Bytes(), &out)
	return out
}

func txID(m map[string]any) string { return fmt.Sprint(int(m["id"].(float64))) }

func txDirect(t *testing.T) (*api.API, *store.DB) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return api.New(db, []byte("01234567890123456789012345678901xx"), false), db
}

func TestTxUploadExtract(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	txForm(anon(t, h), 401, "/api/texts/upload", "a.txt", []byte("Hello."))
	txForm(anon(t, h), 401, "/api/texts/extract", "a.txt", []byte("Hello."))

	doc := txForm(a, 200, "/api/texts/upload", "a.txt", []byte("Once upon a time. The end."), "title", "Tale", "lang", "en")
	if doc["title"] != "Tale" || doc["lang"] != "en" || doc["source"] != "upload" {
		t.Fatal(doc)
	}
	id := txID(doc)
	if c := a.obj("GET", "/api/texts/"+id+"/content", nil); c["body"] != "Once upon a time. The end." {
		t.Fatal(c)
	}
	b.do(404, "GET", "/api/texts/"+id, nil)
	b.do(404, "GET", "/api/texts/"+id+"/content", nil)

	doc = txForm(a, 200, "/api/texts/upload", "книга.txt", []byte("Привет мир."), "title", "", "lang", "")
	if doc["title"] != "книга.txt" || doc["lang"] != "und" {
		t.Fatal(doc)
	}
	ex := txForm(a, 200, "/api/texts/extract", "x.html", []byte("<p>Привет</p>"))
	if ex["text"] != "Привет\n" || ex["chars"] != 7.0 {
		t.Fatal(ex)
	}
	txForm(a, 422, "/api/texts/upload", "", nil, "title", "x")
	txForm(a, 400, "/api/texts/upload", "e.txt", []byte("  \n"))
	txForm(a, 400, "/api/texts/extract", "e.epub", []byte("nope"))
	r := txForm(a, 413, "/api/texts/extract", "long.txt", bytes.Repeat([]byte("a"), 500_001))
	if r["detail"] != "text too long (max 500000 characters)" {
		t.Fatal(r)
	}
}

func TestTxUploadTooLarge(t *testing.T) {
	h, _ := txDirect(t)
	a := pilot(t, h, "Alpha")
	r := txForm(a, 413, "/api/texts/upload", "big.txt", make([]byte, 20<<20+1))
	if r["detail"] != "book too large (max 20971520 bytes)" {
		t.Fatal(r)
	}
}

func TestTxBilingual(t *testing.T) {
	h := setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	body := J{"title": "Alice", "author": "Carroll", "source_kind": "PD",
		"original":    "Alice was beginning to get very tired. She sat by her sister.",
		"translation": "Алиса начала очень сильно уставать. Она сидела рядом с сестрой."}
	anon(t, h).do(401, "POST", "/api/texts/bilingual", body)
	doc := a.obj("POST", "/api/texts/bilingual", body)
	if doc["title"] != "Alice — Carroll" || doc["lang"] != "en-ru" || doc["source"] != "bilingual_pd" {
		t.Fatal(doc)
	}
	id := txID(doc)
	segs := a.list("GET", "/api/texts/"+id+"/segments", nil)
	if len(segs) != 2 || segs[0].(map[string]any)["translation"] != "Алиса начала очень сильно уставать." {
		t.Fatal(segs)
	}
	a.do(400, "GET", "/api/texts/"+id+"/prepared", nil)
	b.do(404, "GET", "/api/texts/"+id+"/segments", nil)
	a.do(400, "POST", "/api/texts/bilingual", J{"original": "short", "translation": "short"})
	a.do(422, "POST", "/api/texts/bilingual", J{"original": "short"})
	a.do(422, "POST", "/api/texts/bilingual", J{"original": strings.Repeat("a", 500_001), "translation": "x"})
}

func TestTxGlueFix(t *testing.T) {
	h, db := txDirect(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	anon(t, h).do(401, "POST", "/api/texts/glue-fix", J{"text": "x"})
	r := a.obj("POST", "/api/texts/glue-fix", J{"text": "Distastethis and 1984was"})
	if r["text"] != "Distaste this and 1984 was" || r["count"] != 2.0 || r["saved"] != false {
		t.Fatal(r)
	}
	if f := fmt.Sprint(r["fixes"]); f != "[[0 12 13] [17 24 8]]" {
		t.Fatal(f)
	}
	r = a.obj("POST", "/api/texts/glue-fix", J{})
	if fmt.Sprint(r["examples"], r["fixes"]) != "[] []" {
		t.Fatal(r)
	}
	doc := a.obj("POST", "/api/texts", J{"title": "G", "lang": "en", "content": "Some text here."})
	id := int(doc["id"].(float64))
	old := "one nineteenthcentury house and distastethis end"
	if _, err := db.SQL.Exec(`UPDATE texts SET prepared=? WHERE id=?`, old, id); err != nil {
		t.Fatal(err)
	}
	b.do(404, "POST", "/api/texts/glue-fix", J{"text_id": id})
	b.do(404, "POST", "/api/texts/glue-fix", J{"text_id": id, "text": old})
	a.do(404, "POST", "/api/texts/glue-fix", J{"text_id": 9999})
	a.do(422, "POST", "/api/texts/glue-fix", J{"text_id": "abc"})
	r = a.obj("POST", "/api/texts/glue-fix", J{"text_id": id})
	if r["count"] != 2.0 || r["saved"] != true {
		t.Fatal(r)
	}
	if p := a.obj("GET", fmt.Sprintf("/api/texts/%d/prepared", id), nil); p["body"] != "one nineteenth century house and distaste this end" {
		t.Fatal(p)
	}
	if r = a.obj("POST", "/api/texts/glue-fix", J{"text_id": id}); r["count"] != 0.0 {
		t.Fatal(r)
	}
	// Публичный текст без полки менять нельзя.
	db.SQL.Exec(`UPDATE texts SET is_public=1 WHERE id=?`, id)
	b.do(404, "POST", "/api/texts/glue-fix", J{"text_id": id})
}

func txTestPDF(content string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

func TestTxPDF(t *testing.T) {
	var h http.Handler = setup(t)
	a, b := pilot(t, h, "Alpha"), pilot(t, h, "Beta")
	line := "The quick brown fox jumps over the lazy dog near the river bank."
	pdf := txTestPDF("BT /F1 12 Tf 40 700 Td (" + line + ") Tj ET")
	txForm(anon(t, h), 401, "/api/texts/pdf/preview", "s.pdf", pdf)
	r := txForm(a, 200, "/api/texts/pdf/preview", "s.pdf", pdf, "first", "1", "last", "")
	if r["preview"] != line || r["ok"] != true || r["total_pages"] != 1.0 || r["filename"] != "s.pdf" || r["preview_truncated"] != false {
		t.Fatal(r)
	}
	doc := txForm(a, 200, "/api/texts/pdf/import", "story.pdf", pdf)
	if doc["title"] != "story" || doc["source"] != "pdf" || doc["lang"] != "und" {
		t.Fatal(doc)
	}
	b.do(404, "GET", "/api/texts/"+txID(doc), nil)
	if doc = txForm(a, 200, "/api/texts/upload", "story.pdf", pdf); doc["source"] != "pdf" {
		t.Fatal(doc)
	}
	if r = txForm(a, 200, "/api/texts/extract", "story.pdf", pdf); r["text"] != line {
		t.Fatal(r)
	}
	blank := txTestPDF("")
	r = txForm(a, 200, "/api/texts/pdf/preview", "b.pdf", blank)
	if r["scanned"] != true || r["ok"] != false || len(r["removed"].(map[string]any)) != 0 {
		t.Fatal(r)
	}
	txForm(a, 400, "/api/texts/pdf/import", "b.pdf", blank)
	txForm(a, 400, "/api/texts/pdf/preview", "b.pdf", nil)
	txForm(a, 400, "/api/texts/pdf/preview", "b.pdf", []byte("nope"))
}
