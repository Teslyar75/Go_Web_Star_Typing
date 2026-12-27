package textproc

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func txZip(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(s))
	}
	z.Close()
	return b.Bytes()
}

func TestTxBookFormats(t *testing.T) {
	gut := "The Project Gutenberg eBook of Alice\nLicense blah\n*** START OF THE PROJECT GUTENBERG EBOOK ALICE ***\n\n" +
		"Down the rabbit hole.\n\n*** END OF THE PROJECT GUTENBERG EBOOK ALICE ***\nFull license text\n"
	if got, _ := ExtractText("pg11.txt", []byte(gut)); got != "Down the rabbit hole.\n" {
		t.Fatalf("%q", got)
	}
	cp, _ := charmap.Windows1251.NewEncoder().String("Привет")
	if got, _ := DecodeText([]byte(cp)); got != "Привет" {
		t.Fatalf("%q", got)
	}
	if got, _ := DecodeText([]byte("\xef\xbb\xbfHi\r\nthere")); got != "Hi\nthere" {
		t.Fatalf("%q", got)
	}
	if got, _ := DecodeText([]byte{0xff, 0xfe, 0x1e, 0x04, 0x39, 0x04}); got != "Ой" {
		t.Fatalf("%q", got)
	}
	h, _ := ExtractText("a.html", []byte("<html><head><style>x{}</style><title>T</title></head><body><p>One &amp; two</p><p>Three\nfour</p></body></html>"))
	if h != "One & two\n\nThree four\n" {
		t.Fatalf("%q", h)
	}
	fb, _ := charmap.Windows1251.NewEncoder().String(`<?xml version="1.0" encoding="windows-1251"?><FictionBook><body><p>Слово</p></body><binary>AAAA</binary></FictionBook>`)
	if got, _ := ExtractText("b.fb2", []byte(fb)); got != "Слово\n" {
		t.Fatalf("%q", got)
	}
	epub := txZip(t, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/c.opf"/></rootfiles></container>`,
		"OEBPS/c.opf": `<package><manifest><item id="b" href="b.xhtml"/><item id="a" href="a.xhtml"/></manifest>` +
			`<spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"OEBPS/a.xhtml": "<html><body><p>First chapter.</p></body></html>",
		"OEBPS/b.xhtml": "<html><body><p>Second chapter.</p></body></html>",
	})
	if got, err := ExtractText("book.epub", epub); err != nil || got != "First chapter.\n\nSecond chapter.\n" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := ExtractText("bad.epub", []byte("nope")); err == nil {
		t.Fatal("bad epub accepted")
	}
}

func TestTxEpubZipBomb(t *testing.T) {
	bomb := txZip(t, map[string]string{
		"META-INF/container.xml": `<rootfile full-path="c.opf"/>`,
		"c.opf":                  `<package><item id="a" href="a.xhtml"/><itemref idref="a"/></package>`,
		"a.xhtml":                "<p>" + strings.Repeat("boom ", 200) + "</p>",
	})
	if _, err := txEpub(bomb, 200); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("%v", err)
	}
	// Повтор одной главы в spine тоже расходует бюджет.
	rep := txZip(t, map[string]string{
		"META-INF/container.xml": `<rootfile full-path="c.opf"/>`,
		"c.opf":                  `<package><item id="a" href="a.xhtml"/>` + strings.Repeat(`<itemref idref="a"/>`, 100) + `</package>`,
		"a.xhtml":                "<p>" + strings.Repeat("boom ", 200) + "</p>",
	})
	if _, err := txEpub(rep, 10000); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("%v", err)
	}
}

func TestTxGlue(t *testing.T) {
	for glued, want := range map[string]string{
		"nineteenthcentury": "nineteenth century", "distastethis": "distaste this", "1984was": "1984 was",
		"appendixwas": "appendix was", "presumablysince": "presumably since",
	} {
		if got, _ := RepairGlue("the text "+glued+" goes on", ""); !strings.Contains(got, want) {
			t.Errorf("%s: %q", glued, got)
		}
	}
	for glued, want := range map[string]string{"ивот": "и вот", "непонял": "не понял"} {
		if got, _ := RepairGlue("тут "+glued+" дальше", ""); !strings.Contains(got, want) {
			t.Errorf("%s: %q", glued, got)
		}
	}
	for _, w := range []string{"telescreen telescreen telescreen", "x pillowed y", "x sleepiest y", "x meagreness y", "x 4th y",
		"x forty-five y", "x don't y", "x погода y", "x человечество y", "he said dogeared and left", "he said overfulfilment and left",
		"doublethink is doublethink and doublethink again"} {
		if got, _ := RepairGlue(w, ""); got != w {
			t.Errorf("%q -> %q", w, got)
		}
	}
	text := strings.Repeat("the nineteenthcentury ", 4) + "in the nineteenth century"
	if _, f := RepairGlue(text, ""); len(f) != 4 {
		t.Errorf("%v", f)
	}
	got, f := RepairGlue("да Distastethis", "en")
	if got != "да Distaste this" || len(f) != 1 || f[0].Start != 3 || f[0].End != 15 {
		t.Errorf("%q %v", got, f)
	}
}

func TestTxAlign(t *testing.T) {
	p := GaleChurchAlign([]string{"Short one.", "Another short line here."}, []string{"Короткое.", "Ещё одна короткая строка."}, 0)
	if len(p) != 2 || p[0].Status != "aligned" || p[1].Status != "aligned" {
		t.Fatalf("%v", p)
	}
	p = GaleChurchAlign([]string{"Only."}, nil, 2)
	if len(p) != 1 || p[0].Status != "unaligned" || p[0].ParaIdx != 2 {
		t.Fatalf("%v", p)
	}
}

func txPDF(pages []string) []byte {
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	b.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 4+2*i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(pages)))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	for i, c := range pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c), c))
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	return b.Bytes()
}

func TestTxPDF(t *testing.T) {
	page := func(n int, lines ...string) string {
		s := "BT /F1 10 Tf 12 TL 40 700 Td (Running Header) Tj T* "
		for _, l := range lines {
			s += "(" + l + ") Tj T* "
		}
		return s + fmt.Sprintf("(%d) Tj ET", n)
	}
	raw := txPDF([]string{
		page(1, "The ship slowly entered the orbit and the pilot checked the nine-", "teenth instrument on the main navigation screen without delay.", "End of the first page."),
		page(2, "Below the planet drifted wrapped in clouds and far ahead shone", "the distant stars of the constellation Orion over the horizon.", "End of the second page."),
		page(3, "The connection with the base worked without any interference", "and the pilot smiled while looking through the round window.", "End of the third page."),
	})
	r, err := LoadPDF(raw, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalPages != 3 || r.Scanned || r.Removed["headers"] != 3 || r.Removed["page_numbers"] != 3 {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Text, "nineteenth instrument") || strings.Contains(r.Text, "Running Header") {
		t.Fatalf("%q", r.Text)
	}
	r, _ = LoadPDF(raw, 2, 2)
	if r.First != 2 || r.Last != 2 || !strings.Contains(r.Text, "planet") || strings.Contains(r.Text, "ship") {
		t.Fatalf("%+v", r)
	}
	r, err = LoadPDF(txPDF([]string{""}), 1, 0)
	if err != nil || !r.Scanned {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := LoadPDF([]byte("nope"), 1, 0); err == nil {
		t.Fatal("garbage accepted")
	}
	// Обрезанный файл не должен ронять разбор.
	for i := 0; i < len(raw); i += 37 {
		LoadPDF(raw[:i], 1, 0)
	}
}
