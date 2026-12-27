package docfmt

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/scheme"
)

func TestParity(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs []struct {
		Title, Body, Txt, Md, Html, Docx string
		Back                             [2]string
	}
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	bad := 0
	diff := func(what, body, got, want string) {
		if got == want {
			return
		}
		if bad++; bad <= 12 {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			from := max(0, i-60)
			t.Errorf("%s %q\n получили …%s\n ждали    …%s", what, body, got[from:min(len(got), i+120)], want[from:min(len(want), i+120)])
		}
	}
	for _, x := range cs {
		c := Content{}
		if x.Body != "" {
			c.Segments = []Segment{{Text: x.Body}}
		}
		diff("txt", x.Body, string(TXT(x.Title, c)), x.Txt)
		md, _, _ := MD(x.Title, c)
		diff("md", x.Body, string(md), x.Md)
		h, _ := HTML(x.Title, c)
		diff("html", x.Body, string(h), x.Html)
		d, _ := DOCX(x.Title, c)
		z, _ := open(d)
		doc, _ := z.read("word/document.xml")
		diff("docx", x.Body, string(doc), x.Docx)
		title, back, err := readDOCX(d)
		if err != nil {
			t.Fatal(err)
		}
		s := ""
		for _, g := range back.Segments {
			s += g.Text
		}
		diff("чтение docx", x.Body, title+"\x00"+s, x.Back[0]+"\x00"+x.Back[1])
	}
	t.Logf("%d документов, расхождений %d", len(cs), bad)
}

func TestPictures(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 900, 300))
	im.Set(5, 5, color.NRGBA{255, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	flow, site := scheme.Templates()[0].Data, scheme.Templates()[4].Data
	draw := func(s *scheme.Scheme) []byte { r, _, _, _ := s.PNG(); return r }
	c := Content{Segments: []Segment{{Text: "до\n"}, {Image: "images/1.png", Width: 400}, {Text: "\nпосле\n"}, {Image: "images/2.png"}, {Image: "images/3.png", Width: 560}},
		Images:  map[string][]byte{"images/1.png": b.Bytes(), "images/2.png": draw(flow), "images/3.png": draw(site)},
		Schemes: map[string]*scheme.Scheme{"images/2.png": flow, "images/3.png": site}}
	st, err := STDOC("Имя", c, time.Unix(1, 0), time.Time{}, "flow")
	if err != nil {
		t.Fatal(err)
	}
	title, back, kind, err := Read("x.stdoc", st)
	if err != nil || title != "Имя" || kind != "flow" || len(back.Segments) != 5 || len(back.Schemes) != 2 || len(back.Images) != 1 || back.Segments[1].Width != 400 {
		t.Errorf("stdoc: %v %q %q %+v", err, title, kind, back.Segments)
	}
	d, err := DOCX("Имя", c)
	if err != nil {
		t.Fatal(err)
	}
	title, back, _, err = Read("x.docx", d)
	if err != nil || title != "Имя" || len(back.Images) != 2+len(site.Pages) {
		t.Errorf("docx: %v %q %d", err, title, len(back.Images))
	}
	if h, err := HTML("", c); err != nil || strings.Count(string(h), "<img ") != 2+len(site.Pages) {
		t.Errorf("html: %v", err)
	}
	if raw, zipped, err := MD("", c); err != nil || !zipped || len(raw) < 1000 {
		t.Errorf("md: %v", err)
	}
	if _, _, _, err := Read("a.exe", nil); err == nil {
		t.Error("чужой файл принят")
	}
}
