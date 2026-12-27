package content

import "testing"

func TestContent(t *testing.T) {
	for _, code := range []string{"en", "de", "es", "fr", "it"} {
		if Lang(code) == nil {
			t.Fatal(code)
		}
		d := Dict(code)
		a1 := d.ByCEFR("A1")
		if len(a1) < 100 || d.Word(a1[0]) == nil {
			t.Fatal(code, len(a1))
		}
		if g := GrammarOf(code); (g == nil) != (code == "en") || g != nil && len(g.Lessons) == 0 {
			t.Fatal("grammar", code)
		}
	}
	if Dict("xx") != nil || !Has("en_seed") || JSON("i18n_ru") == nil {
		t.Fatal("content")
	}
}
