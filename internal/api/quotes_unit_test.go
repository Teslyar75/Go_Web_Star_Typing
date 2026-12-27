package api

import (
	"context"
	"testing"
)

// StubQuotes подменяет внешние источники цитат в тестах.
func StubQuotes(fn func(context.Context, string) (any, error)) func() {
	old := qtFetch
	qtFetch = fn
	qtMu.Lock()
	clear(qtCache)
	qtMu.Unlock()
	return func() { qtFetch = old }
}

func TestQuoteParse(t *testing.T) {
	text, author := qtParse("{|\n| style=x | '''Words are, of course, the most powerful drug used by mankind.'''\n|}\n— [[Rudyard Kipling]]")
	if text != "Words are, of course, the most powerful drug used by mankind." || author != "Rudyard Kipling" {
		t.Fatalf("%q %q", text, author)
	}
	if text, _ := qtParse("short"); text != "" {
		t.Fatal(text)
	}
}

func TestAchievementTally(t *testing.T) {
	tl := achLoadTally("{}")
	have := map[string]bool{}
	got := map[string]achGot{}
	feed := func(e M) {
		for k, g := range tl.feed(e, have) {
			got[k], have[k] = g, true
		}
	}
	for d := 1; d <= 7; d++ {
		feed(M{"day": "2026-01-0" + string(rune('0'+d)), "section": "review", "lang": "de", "ok": true, "ref": "haus"})
	}
	for _, k := range []string{"days_7", "de:streak_7", "de:reviewer", "de:first_step"} {
		if _, ok := got[k]; !ok {
			t.Fatal(k, got)
		}
	}
	tl = achLoadTally(toJSON(tl))
	feed(M{"day": "2026-01-20", "section": "typing", "lang": "en"})
	if got["comeback"].value != 13 || tl.langs()["en"] {
		t.Fatal(got["comeback"], tl.langs())
	}
	for i := range 6 {
		feed(M{"day": "2026-01-20", "section": "practice", "lang": "fr", "ref": "mot", "ok": i >= 3})
	}
	if _, ok := got["fr:hard_word"]; !ok {
		t.Fatal(got)
	}
	if _, ok := achRuleOf("en:gender_100"); ok {
		t.Fatal("en gender")
	}
	found := map[string]achGot{}
	achCheck(map[string]achFact{"cpm": achMany([]achPoint{{"2026-02-02", 250}, {"2026-01-01", 220}}), "schulte": achMany([]achPoint{{"", 30}})}, nil,
		func(k string, g achGot) { found[k] = g })
	if found["cpm_200"].day != "2026-01-01" || found["schulte_35"].value != 30 {
		t.Fatal(found)
	}
}
