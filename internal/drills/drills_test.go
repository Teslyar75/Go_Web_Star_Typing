package drills

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Подсчёт совпадает с Python-оригиналом: testdata/finish.json.
func TestFinish(t *testing.T) {
	raw, err := os.ReadFile("testdata/finish.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][3]json.RawMessage
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var code string
		var in M
		var want M
		_ = json.Unmarshal(c[0], &code)
		_ = json.Unmarshal(c[1], &in)
		_ = json.Unmarshal(c[2], &want)
		n := func(k string) int { return int(in[k].(float64)) }
		s := Stats{Words: n("words"), Right: n("right"), Total: n("total"), Level: n("level"), Found: n("found"), Errors: n("errors"), Pace: in["pace"].(float64)}
		switch x := in["secs"].(type) {
		case float64:
			s.Secs = []float64{x}
		case []any:
			for _, v := range x {
				s.Secs = append(s.Secs, v.(float64))
			}
		}
		var got M
		b, _ := json.Marshal(Finish(code, s))
		_ = json.Unmarshal(b, &got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s\n получили %s\n ждали %s", code, c[1], b, c[2])
		}
	}
}

func TestMake(t *testing.T) {
	book := strings.Repeat("Корабль медленно вышел из тихой гавани. Капитан долго смотрел на далёкий берег. ", 3) +
		strings.Repeat(data.Texts["ru"]+" ", 3)
	numbers := strings.Repeat("1 2 3 4 5 6. ", 200)
	for seed := uint64(0); seed < 40; seed++ {
		for _, code := range Codes() {
			if Kind(code) == "grid" {
				continue
			}
			for _, src := range [][2]string{{"", "ru"}, {"", "en"}, {"", "zz"}, {book, "ru"}, {numbers, "de"}} {
				d := Make(code, src[0], src[1], 250, 100, rand.New(rand.NewPCG(seed, 1)))
				b, _ := json.Marshal(d)
				var m M
				_ = json.Unmarshal(b, &m)
				check := func(x any) {
					q := x.(M)
					opts, ok := q["options"].([]any)
					if !ok {
						return
					}
					seen := map[any]bool{}
					for _, o := range opts {
						if seen[o] {
							t.Fatalf("%s: повтор варианта %v", code, q)
						}
						seen[o] = true
					}
					if a := int(q["answer"].(float64)); a < 0 || a >= len(opts) {
						t.Fatalf("%s: нет ответа %v", code, q)
					}
				}
				for _, k := range []string{"quiz", "items"} {
					if l, ok := m[k].([]any); ok {
						if len(l) < 4 {
							t.Fatalf("%s %s: мало заданий: %d", code, src[1], len(l))
						}
						for _, x := range l {
							check(x)
						}
					}
				}
				if l, ok := m["levels"].([]any); ok {
					for _, lv := range l {
						for _, x := range lv.(M)["items"].([]any) {
							check(x)
						}
					}
				}
				if l, ok := m["targets"].([]any); ok && len(l) != 8 {
					t.Fatalf("%s: целей %d", code, len(l))
				}
			}
		}
	}
}
