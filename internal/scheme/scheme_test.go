package scheme

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"reflect"
	"strings"
	"testing"
)

type cases struct {
	Cases []struct {
		Data  json.RawMessage `json:"data"`
		Words string          `json:"words"`
		SVG   string          `json:"svg"`
	} `json:"cases"`
	Texts [][2]json.RawMessage `json:"texts"`
	Bad   []json.RawMessage    `json:"bad"`
}

func same(a, b []byte) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return reflect.DeepEqual(x, y)
}

// Раскладка и SVG совпадают с Python-оригиналом до символа.
func TestCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	for i, x := range c.Cases {
		s, err := Clean(x.Data)
		if err != nil {
			t.Fatal(i, err)
		}
		if !same([]byte(s.JSON()), x.Data) {
			t.Errorf("%d: данные\n%s\n%s", i, s.JSON(), x.Data)
		}
		if s.Words() != x.Words {
			t.Errorf("%d: надписи %q / %q", i, s.Words(), x.Words)
		}
		if got := s.SVG(); got != x.SVG {
			a, b := strings.Split(got, "\n"), strings.Split(x.SVG, "\n")
			for k := range min(len(a), len(b)) {
				if a[k] != b[k] {
					t.Errorf("%d строка %d (%d/%d):\n %s\n %s", i, k, len(a), len(b), a[k], b[k])
					break
				}
			}
		}
		if i < 12 {
			p, w, h, err := s.PNG()
			if err != nil {
				t.Fatal(err)
			}
			im, err := png.Decode(bytes.NewReader(p))
			if err != nil || w <= 0 || h <= 0 || im.Bounds().Dx() < 10 {
				t.Errorf("%d: png %v %dx%d", i, err, w, h)
			}
			if d := os.Getenv("SCHEME_OUT"); d != "" {
				_ = os.WriteFile(d+"/s"+string(rune('a'+i))+".png", p, 0o644)
			}
		}
		if s.Kind == "site" {
			if z, err := s.Site(); err != nil || len(z) < 500 {
				t.Errorf("%d: zip %v", i, err)
			}
		}
	}
	for _, x := range c.Texts {
		var src string
		_ = json.Unmarshal(x[0], &src)
		s, err := FromText(src)
		if err != nil || !same([]byte(s.JSON()), x[1]) {
			t.Errorf("%q: %v\n%s\n%s", src, err, s.JSON(), x[1])
		}
	}
	for _, x := range c.Bad {
		if _, err := Clean(x); err == nil {
			t.Errorf("принято: %s", x)
		}
	}
	if len(Templates()) != 7 {
		t.Error("заготовки")
	}
}
