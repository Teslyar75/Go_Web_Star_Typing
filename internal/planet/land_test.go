package planet

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"testing"
)

// Приказы, доклады и решения образца: GO должен строить те же фразы и судить так же.
func TestSectorsMatchTheSample(t *testing.T) {
	var rows map[string][][]json.RawMessage
	if err := load("testdata/sectors.json.gz", func(n string) (fs.File, error) { return os.Open(n) }, &rows); err != nil {
		t.Fatal(err)
	}
	l := &A1().Land
	check := func(kind string, run func(r []json.RawMessage) (got, want any)) {
		bad := 0
		for _, r := range rows[kind] {
			if got, want := run(r); !reflect.DeepEqual(got, want) {
				if bad++; bad <= 6 {
					t.Errorf("%s %s: вышло %v, у образца %v", kind, r, got, want)
				}
			}
		}
		t.Logf("%s: %d, расхождений %d", kind, len(rows[kind]), bad)
		if len(rows[kind]) == 0 {
			t.Errorf("%s: нечего сверять", kind)
		}
	}
	check("sentence", func(r []json.RawMessage) (any, any) {
		thing, at, level, anchor := as[string](r[0]), A1().targetAt(as[string](r[1])), as[int](r[2]), as[string](r[3])
		return []string{l.Sentence(thing, at, level, anchor), l.Sentence(thing, A1().uiAt("ru"), level, anchor), l.order(l.Things[thing].Gap[at], at, level, anchor)},
			[]string{as[string](r[4]), as[string](r[5]), as[string](r[6])}
	})
	// сектор, в котором очередь за нужной вещью, а едут к anchor
	at := func(r []json.RawMessage) *Sector {
		s := &Sector{ID: "a1-1", Lang: as[string](r[1]), UI: "ru", Queue: []string{as[string](r[0])}, Jobs: []Job{{Thing: as[string](r[3])}}}
		s.Raised = as[int](r[2])
		return s
	}
	check("order", func(r []json.RawMessage) (any, any) { return at(r).judgeTyped(as[string](r[4]), "Max"), as[int](r[5]) })
	check("heard", func(r []json.RawMessage) (any, any) {
		level, quality := at(r).judgeHeard([]string{as[string](r[4])}, "Max")
		return [2]int{level, quality}, [2]int{as[int](r[5]), as[int](r[6])}
	})
	check("flight", func(r []json.RawMessage) (any, any) {
		s, places, want := &Sector{Lang: "en", UI: "ru", Queue: as[[]string](r[0])}, [][3]int{}, as[[][]json.RawMessage](r[3])
		for _, level := range as[[]int](r[1]) {
			s.accept(level, SectorVerdict{})
			j := s.Jobs[len(s.Jobs)-1]
			places = append(places, [3]int{j.Place, j.Stop[0], j.Stop[1]})
		}
		report := make([]Item, len(want))
		for i, w := range want {
			report[i] = Item{as[string](w[0]), as[[]string](w[1])}
		}
		return []any{places, s.Report}, []any{as[[][3]int](r[2]), report}
	})
}

func TestSectorFromFirstOrderToStars(t *testing.T) {
	none := func(string) int { return 0 }
	for _, lang := range A1().Target {
		for _, th := range A1().Land.Themes {
			s := NewSector(th.ID, lang, "ru", 3, nil, nil, none)
			for !s.Over() {
				if s.Task("Max") == "" || s.Hint() != "" {
					t.Fatal(lang, th.ID, "задание пустое или подсказка без просьбы", s.Hint())
				}
				if v := s.Answer(s.Phrase(s.Level()), nil, "Max"); !v.OK {
					t.Fatal(lang, th.ID, "верный ответ не принят", v)
				}
			}
			if s.Points != sectorFull || s.Percent() != 100 || s.Stars() != 3 || s.Step() != 11 || s.Size() != 11 {
				t.Fatal(lang, th.ID, s.Points, s.Percent(), s.Stars(), s.Step())
			}
		}
	}
	s := NewSector("a1-1", "en", "ru", 1, nil, nil, none)
	if v := s.Answer(s.land().Things[s.Thing()].Words[0][0], nil, "Max"); !v.Word || s.Misses != 0 {
		t.Fatal("одно слово — ещё не приказ, но и не ошибка", v)
	}
	s.Raise(1)
	s.Raise(5)
	s.Raise(-1)
	if s.Level() != 2 || s.Plan() != 1 {
		t.Fatal("ступень", s.Level())
	}
	s.Answer("zzz", nil, "Max")
	if v := s.Answer("zzz", nil, "Max"); v.Lesson == "" || s.Hint() != s.Phrase(2) {
		t.Fatal("после второй ошибки — урок и вся фраза", v)
	}
	if v := s.Won(); !v.OK || v.Got != 0 || s.Misses != 1 { // фразу уже показали после первой ошибки
		t.Fatal("Орион принял фразу: ошибка снята", v, s.Misses)
	}
	first := s.Queue[0]
	if s.Later(); s.Queue[len(s.Queue)-1] != first || len(s.Queue) != 7 {
		t.Fatal("отложенный приказ — в конец", s.Queue)
	}
}

func TestGuestsComeToWordsAlreadySaid(t *testing.T) {
	old := []string{"tree", "stone"}
	if s := NewSector("a1-2", "en", "ru", 0, old, nil, func(string) int { return 0 }); slices.Contains(s.Queue, "tree") {
		t.Fatal("новую тему сначала проходят целиком")
	}
	s := NewSector("a1-2", "en", "ru", 0, old, nil, func(t string) int { return map[string]int{"moon": 5, "star": 2}[t] })
	if !slices.Contains(s.Queue, "tree") || !slices.Contains(s.Queue, "stone") || slices.Contains(s.Queue, "moon") || slices.Contains(s.Queue, "star") || len(s.Queue) != 8 {
		t.Fatal(s.Queue)
	}
}
