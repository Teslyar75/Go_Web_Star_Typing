package planet

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Решения образца на Python: одни и те же ответы должны судиться одинаково.
func TestParityWithTheSample(t *testing.T) {
	var rows map[string][][]json.RawMessage
	if err := load("testdata/parity.json.gz", func(n string) (fs.File, error) { return os.Open(n) }, &rows); err != nil {
		t.Fatal(err)
	}
	check := func(kind string, run func(r []json.RawMessage) (got, want any)) {
		bad := 0
		for _, r := range rows[kind] {
			if got, want := run(r); !reflect.DeepEqual(got, want) {
				if bad++; bad <= 5 {
					t.Errorf("%s %s: вышло %v, у образца %v", kind, r[:len(r)-1], got, want)
				}
			}
		}
		t.Logf("%s: %d ответов, расхождений %d", kind, len(rows[kind]), bad)
		if len(rows[kind]) == 0 {
			t.Errorf("%s: нечего сверять", kind)
		}
	}
	check("same", func(r []json.RawMessage) (any, any) {
		return Same(as[[]string](r[1]), as[string](r[2]), as[string](r[0])), as[bool](r[3])
	})
	check("heard", func(r []json.RawMessage) (any, any) {
		return Quality(as[[]string](r[1]), as[string](r[2]), as[string](r[0])), as[int](r[3])
	})
	check("digits", func(r []json.RawMessage) (any, any) {
		return Digits(as[string](r[1]), as[string](r[0])), as[string](r[2])
	})
	check("spell", func(r []json.RawMessage) (any, any) {
		return Spelled(as[string](r[0]), as[string](r[1])), as[bool](r[2])
	})
	check("judge", func(r []json.RawMessage) (any, any) {
		m := Judge(&Task{Wants: as[[]string](r[0]), Minimum: as[int](r[1])}, as[string](r[2]))
		return []any{m.Points, m.Words, m.Score()}, []any{as[[]bool](r[3]), as[int](r[4]), as[int](r[5])}
	})
}

func as[T any](raw json.RawMessage) (v T) {
	if err := json.Unmarshal(raw, &v); err != nil {
		panic(err)
	}
	return v
}

func TestEveryPaperCanBePassed(t *testing.T) {
	p := A1()
	sizes := map[string]int{"interview": 8, "words": 10, "rule": 10, "listen": 8, "read": 6, "scene": 10, "story": 2, "letter": 6, "test": 12}
	for _, th := range p.Themes[:len(p.Themes)-1] {
		for _, part := range Parts {
			for _, lang := range p.Target {
				for _, ui := range []string{"ru", "en", "fr"} {
					for seed := range 4 {
						tasks := p.Paper(th.ID, part, lang, ui, seed)
						if want := sizes[part]; len(tasks) != want && (th.ID != "family" || part == "test") {
							t.Fatalf("%s %s: %d заданий, нужно %d", th.ID, part, len(tasks), want)
						}
						if !reflect.DeepEqual(tasks, p.Paper(th.ID, part, lang, ui, seed)) {
							t.Fatalf("%s %s: лист не повторяется", th.ID, part)
						}
						for _, k := range tasks {
							switch {
							case k.Prompt == "" || strings.ContainsAny(k.Prompt+k.Answer()+k.Line, "{}"):
								t.Fatalf("%s %s %s: пустое задание или разметка: %+v", th.ID, part, lang, k)
							case k.Kind == "open":
								if len(k.Answers) > 0 {
									if m := Judge(&k, k.Answer()); m.Covered() != len(m.Points) || m.Words < m.Minimum {
										t.Fatalf("%s %s %s: образец рассказа не проходит: %+v", th.ID, part, lang, m)
									}
								}
							case k.Kind == "choice":
								if u := slices.Compact(slices.Sorted(slices.Values(k.Options))); len(u) != len(k.Options) || !slices.Contains(u, k.Answer()) {
									t.Fatalf("%s %s: варианты %v, верный %q", th.ID, part, k.Options, k.Answer())
								}
								fallthrough
							default:
								a := k.Answer()
								if k.Kind == "spell" {
									a = strings.Join(strings.Split(a, ""), " ")
								}
								if !k.Right(a, lang) {
									t.Fatalf("%s %s %s: верный ответ %q не принят", th.ID, part, lang, a)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestRepeatsCloseTheTheme(t *testing.T) {
	r, at := &Row{}, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if r.Open("test") || !r.Open("letter") {
		t.Fatal("проверка открывается только после всех частей")
	}
	for _, p := range Parts[:8] {
		if !r.Record(p, 60, at) || r.Record(p, 90, at) {
			t.Fatal(p, "заправка даётся один раз")
		}
	}
	if !r.Open("test") || !r.Record("test", 80, at) || r.Due != "2027-01-02" || r.Record("test", 100, at) {
		t.Fatal("в тот же день повтор не засчитывается", r)
	}
	at = at.AddDate(0, 0, 1)
	if r.Record("test", 40, at) || r.Due != "2027-01-03" {
		t.Fatal("несданный повтор — завтра", r)
	}
	for _, days := range []int{1, 7, 30} {
		at = at.AddDate(0, 0, days)
		if !r.Record("test", 70, at) {
			t.Fatal("повтор в свой день", days, r)
		}
	}
	if !r.Closed() || r.Due != "" {
		t.Fatal("тема закрыта", r)
	}
}

func TestReadGrade(t *testing.T) {
	if n, c, ok := ReadGrade("```json\n{\"language\": 2, \"comment\": \"ok\"}\n```"); !ok || n != 2 || c != "ok" {
		t.Fatal(n, c, ok)
	}
	for _, s := range []string{"", "хорошо", `{"language": 9}`, `{"language": true}`, `{"comment": "x"}`} {
		if _, _, ok := ReadGrade(s); ok {
			t.Fatal("оценки тут нет:", s)
		}
	}
}

func TestMockExam(t *testing.T) {
	p, sizes := A1(), map[string]int{"listen": 10, "read": 10, "letter": 6, "interview": 9}
	for _, lang := range p.Target {
		for _, part := range Modules {
			for seed := range 40 {
				tasks := p.Paper(Final, part, lang, "uk", seed)
				if n := len(tasks); n != sizes[part] && (part != "letter" || n < 6 || n > 7) {
					t.Fatalf("%s: %d заданий", part, n)
				}
				for i, k := range tasks {
					if k.Prompt == "" || k.Kind != "open" && !k.Right(answerText(k), lang) {
						t.Fatalf("%s %s: задание не сдать: %+v", part, lang, k)
					}
					if open := k.Kind == "open"; open != (part == "letter" && i == len(tasks)-1 || part == "interview" && i == 0) {
						t.Fatalf("%s: рассказ не на своём месте (%d)", part, i)
					}
				}
			}
		}
	}
	if p.Paper(Final, "words", "en", "ru", 0) != nil && len(p.Paper(Final, "words", "en", "ru", 0)) > 0 {
		t.Fatal("в экзамене только четыре модуля")
	}
	r := &Row{}
	for i, m := range Modules {
		if level, fuel := r.RecordExam(m, 59+i); level || fuel != (i > 0) {
			t.Fatal(m, level, fuel)
		}
	}
	if level, _ := r.RecordExam("listen", 60); !level || !r.Passed() || !r.Closed() {
		t.Fatal("все четыре модуля сданы — уровень подтверждён", r)
	}
	if level, fuel := r.RecordExam("listen", 90); level || fuel || r.Best["listen"] != 90 {
		t.Fatal("подтверждают один раз", r)
	}
}

func answerText(k Task) string {
	if k.Kind == "spell" {
		return strings.Join(strings.Split(k.Answer(), ""), " ")
	}
	return k.Answer()
}

func TestIntroHasPicturesAndAllLanguages(t *testing.T) {
	p := A1()
	if len(p.Intro) != 8 {
		t.Fatal(len(p.Intro))
	}
	for i, x := range p.Intro {
		if x.Art == "frame" && (x.N < 0 || x.N >= len(p.Frames)) || x.Art != "frame" && x.Art != "planet" && x.Art != "surface" {
			t.Fatal(i, x.Art, x.N)
		}
		for _, v := range x.Text {
			if v == "" {
				t.Fatal(i, "нет перевода")
			}
		}
	}
}
