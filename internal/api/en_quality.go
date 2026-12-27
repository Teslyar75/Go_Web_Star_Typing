package api

import (
	"fmt"
	"sort"
	"strings"
)

// Слоты качества карточки (english_quality.py). Запись хранится в card_progress.wh_q.

var enQGroups = []string{"A", "B", "C", "D", "E"}

var enQTitles = map[string]string{"A": "слово", "B": "чтение", "C": "перевод", "D": "аудио", "E": "своё"}

var enQThresholds = map[string][]int{"A": {80, 80, 85, 90}, "B": {80, 85}, "C": {85, 88, 90}, "D": {80, 85}, "E": {0}}

var enQKinds = map[string]map[string]int{
	"word":     {"A": 4, "B": 10, "C": 3, "D": 2, "E": 1},
	"verb":     {"A": 6, "B": 6, "C": 4, "D": 3, "E": 1},
	"sentence": {"A": 2, "B": 6, "C": 8, "D": 3, "E": 1},
}

type enSlot struct {
	key, group string
	n, need    int
}

func enSlots(kind string, nSents int) []enSlot {
	spec, ok := enQKinds[kind]
	if !ok {
		spec = enQKinds["word"]
	}
	nSents = max(1, nSents)
	var out []enSlot
	for _, g := range enQGroups {
		if g == "B" {
			bMax := min(spec["B"], 2*nSents)
			pairs := min(nSents, max(1, bMax/2))
			added := 0
			for si := 0; si < pairs; si++ {
				for part := 0; part < 2 && added < bMax; part++ {
					out = append(out, enSlot{fmt.Sprintf("b%d%d", si, part), "B", si, enQThresholds["B"][part]})
					added++
				}
			}
			continue
		}
		th := enQThresholds[g]
		for i := 0; i < spec[g]; i++ {
			out = append(out, enSlot{strings.ToLower(g) + itoa(i), g, i, th[min(i, len(th)-1)]})
		}
	}
	return out
}

func enGoal(v any, total int) int {
	g := 20
	if v != nil {
		if s, ok := v.(string); !ok || s != "" {
			g = integer(v)
		}
	}
	return clamp(g, 1, max(1, total))
}

func enDailyCap(settings M) int {
	v, ok := settings["quality_daily_cap"]
	if !ok || v == nil {
		return 4
	}
	return max(0, integer(v))
}

type enQuality struct {
	rec      M
	settings M
}

func enQualityOf(card, settings M) *enQuality {
	q := &enQuality{settings: settings}
	if r := parseObj(str(card["wh_q"])); len(r) > 0 {
		q.rec = r
	}
	return q
}

func (q *enQuality) flush(card M) {
	if q.rec == nil {
		card["wh_q"] = "{}"
		return
	}
	card["wh_q"] = toJSON(q.rec)
}

func (q *enQuality) done() M { return obj(q.rec["slots"]) }

func (q *enQuality) profile(n int) []enSlot {
	return enSlots(getS(q.rec, "kind", "word"), getI(q.rec, "n_sents", n))
}

func (q *enQuality) ensure(n int) {
	total := len(enSlots("word", n))
	if q.rec == nil {
		q.rec = M{"kind": "word", "n_sents": n, "goal": enGoal(q.settings["quality_goal"], total), "slots": M{}, "self": 0}
	}
	setdefault(q.rec, "kind", "word")
	setdefault(q.rec, "n_sents", n)
	setdefault(q.rec, "slots", M{})
	setdefault(q.rec, "self", 0)
	g, ok := q.rec["goal"]
	if !ok {
		g = 20
	}
	q.rec["goal"] = enGoal(g, total)
}

func (q *enQuality) complete(n int) bool {
	if len(q.rec) == 0 {
		return false
	}
	g, ok := q.rec["goal"]
	if !ok {
		g = 20
	}
	return len(q.done()) >= enGoal(g, len(q.profile(n)))
}

func (q *enQuality) left() int {
	cp := enDailyCap(q.settings)
	if cp == 0 {
		return 1000000
	}
	day, used := today(), 0
	for _, v := range q.done() {
		if a := arr(v); len(a) > 1 && str(a[1]) == day {
			used++
		}
	}
	return max(0, cp-used)
}

func (q *enQuality) dueToday() bool {
	return len(q.done()) > 0 && !q.complete(5) && q.left() > 0
}

func (q *enQuality) average() float64 {
	sum, n := 0, 0
	for _, v := range q.done() {
		if a := arr(v); len(a) > 0 && a[0] != nil {
			sum += integer(a[0])
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return roundN(float64(sum)/float64(n), 1)
}

// auto зачитывает первый подходящий слот группы.
func (q *enQuality) auto(group string, score int, si *int, self bool, n int) (string, *enSlot) {
	q.ensure(n)
	done := q.done()
	var cand, own []enSlot
	for _, s := range q.profile(n) {
		if _, ok := done[s.key]; ok || s.group != group {
			continue
		}
		cand = append(cand, s)
		if group == "B" && si != nil && s.n == *si {
			own = append(own, s)
		}
	}
	if len(own) > 0 {
		cand = own
	}
	if len(cand) == 0 {
		return "full", nil
	}
	slot := cand[0]
	for _, s := range cand {
		if s.need <= score {
			slot = s
			break
		}
	}
	if q.left() <= 0 {
		return "cap", &slot
	}
	if !self && score < slot.need {
		return "low", &slot
	}
	var val any = score
	res := "ok"
	if self {
		val, res = nil, "self"
		q.rec["self"] = integer(q.rec["self"]) + 1
	}
	done[slot.key] = []any{val, today()}
	q.rec["slots"] = done
	return res, &slot
}

type enQCounts struct {
	filled, goal int
	by           M
	keys         []string
	hint         string
}

func (q *enQuality) counts(n int) enQCounts {
	slots := enSlots(getS(q.rec, "kind", "word"), orInt(q.rec["n_sents"], n))
	done := q.done()
	g := q.rec["goal"]
	if !truthy(g) {
		g = q.settings["quality_goal"]
	}
	out := enQCounts{goal: enGoal(g, len(slots)), by: M{}, keys: []string{}}
	by := map[string][]int{}
	for _, k := range enQGroups {
		by[k] = []int{0, 0}
		out.by[k] = by[k]
	}
	for _, s := range slots {
		by[s.group][1]++
		if _, ok := done[s.key]; ok {
			by[s.group][0]++
			out.filled++
			out.keys = append(out.keys, s.key)
		}
	}
	sort.Strings(out.keys)
	if out.filled >= out.goal {
		out.hint = "готово"
		return out
	}
	for _, k := range enQGroups {
		if f, t := by[k][0], by[k][1]; f < t {
			out.hint = fmt.Sprintf("%s · %d/%d", enQTitles[k], f, t)
			break
		}
	}
	return out
}
