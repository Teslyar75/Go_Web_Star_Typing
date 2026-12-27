package mylingo

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func sample(lang string, n int) []*Item {
	d := content.Dict(lang)
	var out []*Item
	for i, slug := range d.ByCEFR("A1") {
		if len(out) == n {
			break
		}
		w := d.Word(slug)
		ex := []M{}
		for _, e := range w.Ex {
			ex = append(ex, M{"en": e[0], "ru": e[1]})
		}
		out = append(out, WordItem(lang, M{"slug": slug, "word": w.Lemma, "freq_rank": w.Rank, "topic": w.Topic, "sentences": ex}, i+1))
	}
	return out
}

func TestBuildLevel(t *testing.T) {
	words := sample("de", 90)
	g := []M{{"id": "g1", "n": 1.0, "title": "Artikel", "level": "A1"}, {"id": "g2", "n": 2.0, "title": "Plural", "level": "A1"}}
	lessons := BuildLevel("de", "A1", words, g, nil, nil, nil)
	if len(lessons) < 2 || lessons[0].ID != "de:A1-L1" {
		t.Fatalf("lessons: %d", len(lessons))
	}
	if n := len(WordsOf(lessons, 0)); n != 90 {
		t.Fatalf("words %d", n)
	}
	for _, l := range lessons {
		for _, b := range l.Blocks {
			if b.Kind == "grammar" && b.Items[0].Num != "A1 #1" && b.Items[0].Num != "A1 #2" {
				t.Fatal(b.Items[0].Num)
			}
		}
	}
	if BaseLevel("b1.2") != "B1" || FreqTag(10) != "top-1000" || FreqTag(1500) != "top-3000" || Prefix("en") != "" {
		t.Fatal("helpers")
	}
	if !IsIrregular("go", "went", "gone") || IsIrregular("stop", "stopped", "stopped") {
		t.Fatal("irregular")
	}
}

func TestProgress(t *testing.T) {
	it := &Item{Key: "de:w:1", Kind: "word", N: 2}
	now := int64(1_000_000)
	rec := M{}
	st := func() Info { return ItemStatus(it, rec, false, "", now) }
	if st().Status != NotStarted {
		t.Fatal(st())
	}
	rec = RecordExample(rec, 0, 40, now)
	if st().Status != NeedsReview {
		t.Fatal(st())
	}
	rec = RecordExample(rec, 0, 90, now)
	if s := st(); s.Status != InProgress || s.Done != 1 {
		t.Fatal(s)
	}
	rec = SetManual(rec, 1, "known", now)
	if st().Status != Mastered {
		t.Fatal(st())
	}
	w := &Item{Key: "w:1", Kind: "word"}
	if s := ItemStatus(w, RecordWord(M{}, 85, now), false, "", now); s.Status != Mastered {
		t.Fatal(s)
	}
	if s := ItemStatus(w, SetKnown(M{}, true, now), false, "", now); s.Status != Mastered {
		t.Fatal(s)
	}
	m := MergeItem(M{"at": 1.0, "examples": M{"0": M{"at": 5.0, "best": 90.0}}}, M{"at": 2.0, "known": true, "examples": M{"0": M{"at": 3.0, "best": 10.0}}})
	e := obj(obj(m["examples"])["0"])
	if Num(e["best"]) != 90 || Num(e["at"]) != 5 || m["known"] != true {
		t.Fatal(m)
	}
	marks := MergeMarks(M{"marks": M{"k": "known"}}, M{"marks": M{"x": "bad", "y": "unknown"}, "returned": []any{"k", "z"}})
	if mm := obj(marks["marks"]); len(mm) != 2 || len(marks["returned"].([]string)) != 1 {
		t.Fatal(marks)
	}
	v := &View{Rec: func(*Item) M { return rec }, Known: func(*Item) bool { return false }, Mark: func(*Item) string { return "" }, Now: now}
	if s := v.Lesson(Lesson{Blocks: []Block{{"words", []*Item{it}}}}); s.Status != Mastered {
		t.Fatal(s)
	}
}

func TestDrills(t *testing.T) {
	words := sample("de", 100)
	cards := Pick("de", "A1", Dictation, words)
	s := Session(cards, M{}, Dictation)
	if len(s) != 10 {
		t.Fatal(len(s))
	}
	key := s[0]["key"].(string)
	recs := M{key: RecordDrill(M{}, Dictation, 100, 1)}
	if st := Stats(cards, recs); st["known"] != 1 || st["started"] != 1 {
		t.Fatal(st)
	}
	if c := Check("Das ist gut.", "das ist gut"); !c.OK || c.Score != 100 {
		t.Fatal(c)
	}
	if c := Check("Das ist gut.", "Das ist schlecht"); c.OK || len(c.Words) == 0 {
		t.Fatal(c)
	}
	if r := RecordDrill(M{}, Gender, 100, 1); r["known"] != false {
		t.Fatal("choice needs two hits")
	}
	for _, lang := range []string{"en", "de", "es", "fr", "it"} {
		ws := sample(lang, 200)
		if lang == "en" { // английские примеры берутся из пакетов CEFR
			ws = []*Item{{Slug: "house", Label: "house", Examples: []Example{{EN: "This is my house.", RU: "Это мой дом."}}}}
		}
		for _, name := range DrillNames(lang, 0) {
			cs := Pick(lang, "A1", name, ws)
			if len(cs) == 0 {
				t.Fatal(lang, name)
			}
			pub := Public(lang, name, cs[0], M{})
			if _, ok := pub["right"]; ok {
				t.Fatal("leak")
			}
			switch name {
			case Gender:
				if Answer(lang, cs[0], cs[0]["option"].(string))["ok"] != true {
					t.Fatal(lang)
				}
			case Sounds, Meaning:
				if Choose(cs[0], strconv.Itoa(cs[0]["right"].(int)))["ok"] != true {
					t.Fatal(lang)
				}
			}
		}
	}
	if WithArticle("fr", "maison", "f") != "la maison" || OptionOf("it", "studente", "m") != "lo" {
		t.Fatal("article")
	}
}

func TestModule(t *testing.T) {
	h := Handler(fstest.MapFS{"index.html": {Data: []byte("<html>mylingo</html>")}, "assets/a.js": {Data: []byte("1")}})
	for p, want := range map[string]string{"/mobile-module/": "mylingo", "/mobile-module/assets/a.js": "1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(p, w.Code, w.Body.String())
		}
	}
	if !Owns("/mobile-module") || Owns("/mobile-modules") {
		t.Fatal("owns")
	}
	if m, err := ParseMessage(HostMessage("theme", M{"dark": true})); err != nil || m.Type != "theme" {
		t.Fatal(err)
	}
	if _, err := ParseMessage([]byte(`{"source":"x","v":1,"type":"ready"}`)); err == nil {
		t.Fatal("foreign message")
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Referer", "http://x/mobile-module/index.html")
	if ClientOf(r) != "mobile" {
		t.Fatal(ClientOf(r))
	}
}
