package booktrim

import (
	_ "embed"
	"encoding/json"
	"reflect"
	"testing"
)

//go:embed testdata/data_book_trim.json
var examples []byte

// Те же примеры проверяют десктоп, сайт и мобильная читалка.
func TestSharedExamples(t *testing.T) {
	var d struct {
		Cases []struct {
			Text, Cut string
			Plan      Plan
		}
		AI []struct {
			Reply, By string
			Items     []Item
		}
		Prompt string
	}
	if err := json.Unmarshal(examples, &d); err != nil {
		t.Fatal(err)
	}
	for i, c := range d.Cases {
		got := Find(c.Text, nil, "")
		if !reflect.DeepEqual(got, c.Plan) {
			t.Errorf("пример %d:\n%+v\nнужно\n%+v", i, got, c.Plan)
		}
		var ranges [][2]int
		for _, x := range got.Items {
			ranges = append(ranges, x.Ranges...)
		}
		if s := Cut(c.Text, ranges); s != c.Cut {
			t.Errorf("пример %d: вырезано не то", i)
		}
	}
	for _, a := range d.AI {
		got := Find(d.Cases[0].Text, func(string) string { return a.Reply }, "")
		if got.By != a.By || !reflect.DeepEqual(got.Items, a.Items) {
			t.Errorf("%s:\n%+v\nнужно\n%+v", a.Reply, got, a.Items)
		}
	}
	if q := read(d.Cases[0].Text).prompt(0, 27, "Дорога", true); q != d.Prompt {
		t.Errorf("вопрос ИИ отличается:\n%s", q)
	}
}
