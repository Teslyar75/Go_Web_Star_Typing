package api

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

const (
	enFlipOK      = 80
	enPassQuality = 85
	enMaxDiff     = 3
	enWordKey     = -1
)

func enStars(avg float64) int {
	switch {
	case avg >= 95:
		return 3
	case avg >= 80:
		return 2
	case avg >= 60:
		return 1
	}
	return 0
}

func enCardSents(w M) []any {
	m := parseObj(str(w["meta"]))
	out := []any{}
	for _, s := range page(arr(m["sentences"]), 0, 5) {
		d := obj(s)
		if en := strings.TrimSpace(str(d["en"])); en != "" {
			out = append(out, M{"en": en, "ru": strings.TrimSpace(str(d["ru"]))})
		}
	}
	if ex := strings.TrimSpace(str(w["example"])); len(out) == 0 && ex != "" {
		out = append(out, M{"en": ex, "ru": strings.TrimSpace(str(m["example_ru"]))})
	}
	return out
}

func enWhCards(c *ctx) (any, error) {
	state := c.qs("state", "shelf")
	diff, err := c.enQInt("diff", 0)
	if err != nil {
		return nil, err
	}
	pools := map[string][]M{"shelf": {}, "away": {}, "done": {}, "today": {}}
	if _, ok := pools[state]; !ok {
		return nil, herr(400, "state must be shelf|away|done|today")
	}
	settings, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	cards, err := c.rows(`SELECT * FROM card_progress WHERE pilot_id=? ORDER BY id LIMIT 800`, c.pid())
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(cards))
	for _, card := range cards {
		ids = append(ids, int64(num(card["word_id"])))
	}
	ws, err := c.enWordsByIDs(ids)
	if err != nil {
		return nil, err
	}
	words := map[int64]M{}
	for _, w := range ws {
		words[enID(w)] = w
	}
	due := map[int]bool{}
	for _, card := range cards {
		w := words[int64(num(card["word_id"]))]
		if w == nil {
			continue
		}
		st := str(card["wh_state"])
		if st == "set" {
			continue
		}
		sents := enCardSents(w)
		n := len(sents)
		if n == 0 {
			continue
		}
		q := enQualityOf(card, settings)
		complete := q.complete(n)
		if complete && st != "away" && st != "done" {
			avg := q.average()
			st = "done"
			card["wh_state"], card["wh_avg"], card["wh_stars"] = st, avg, enStars(avg)
			if err := c.saveCard(card); err != nil {
				return nil, err
			}
		}
		pool := st
		if st != "away" && st != "done" {
			if complete || !truthy(card["known"]) && integer(card["interval"]) < 21 {
				continue
			}
			pool = "shelf"
		}
		o := enWordOut(w, card)
		cnt := q.counts(n)
		o["sentences"], o["n_sents"] = sents, n
		o["q_filled"], o["q_goal"], o["q_hint"] = cnt.filled, cnt.goal, cnt.hint
		o["left_today"], o["q_by"], o["q_done_keys"] = q.left(), cnt.by, cnt.keys
		o["difficulty_n"] = clamp(n, 1, 5)
		pools[pool] = append(pools[pool], o)
		if q.dueToday() {
			due[integer(o["id"])] = true
		}
	}
	for _, k := range []string{"shelf", "away"} {
		for _, o := range pools[k] {
			if due[integer(o["id"])] {
				pools["today"] = append(pools["today"], o)
			}
		}
	}
	list := []M{}
	for _, o := range pools[state] {
		if diff >= 1 && diff <= 3 {
			k := "difficulty_n"
			if state == "done" {
				k = "wh_stars"
			}
			if integer(o[k]) != diff {
				continue
			}
		}
		list = append(list, o)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if state == "done" {
			if x, y := integer(a["wh_stars"]), integer(b["wh_stars"]); x != y {
				return x > y
			}
			if x, y := num(a["wh_avg"]), num(b["wh_avg"]); x != y {
				return x > y
			}
			return integer(a["rank"]) < integer(b["rank"])
		}
		if x, y := integer(a["difficulty_n"]), integer(b["difficulty_n"]); x != y {
			return x < y
		}
		if x, y := integer(a["rank"]), integer(b["rank"]); x != y {
			return x < y
		}
		return strings.ToLower(str(a["word"])) < strings.ToLower(str(b["word"]))
	})
	counts := M{}
	for k, v := range pools {
		counts[k] = len(v)
	}
	return M{"cards": list, "counts": counts, "cap": enDailyCap(settings)}, nil
}

func enWhMove(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	state := b.oneOf("state", "", true, "shelf", "away", "done", "set")
	if b.err != nil {
		return nil, b.err
	}
	_, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	prev := str(card["wh_state"])
	card["wh_state"] = state
	switch state {
	case "shelf":
		card["wh_runs"], card["wh_stars"], card["wh_avg"] = 0, 0, 0
		placeCard(card, "known")
		if prev == "done" {
			if q := enQualityOf(card, nil); q.rec != nil {
				q.rec["slots"], q.rec["self"] = M{}, 0
				q.flush(card)
			}
		}
	case "away":
		card["known"], card["due"] = 0, today()
	case "set":
		placeCard(card, "")
	}
	return M{"ok": true, "state": state}, c.saveCard(card)
}

func enLoadRun(raw string) M {
	st := parseObj(raw)
	for _, k := range []string{"current", "best"} {
		st[k] = obj(st[k])
	}
	for _, k := range []string{"passes", "awards"} {
		st[k] = arr(st[k])
	}
	return st
}

func enAward(st M, key string) bool {
	awards := arr(st["awards"])
	for _, a := range awards {
		if str(a) == key {
			return false
		}
	}
	st["awards"] = append(awards, key)
	return true
}

func enRunN(w M) int {
	return min(enMaxDiff, len(arr(parseObj(str(w["meta"]))["sentences"])))
}

func enSaveCurrent(st M, scores map[int]int) {
	cur := M{}
	for k, v := range scores {
		if v > 0 {
			cur[itoa(k)] = v
		}
	}
	st["current"] = cur
}

// enFinishPass — итог прогона склада: incomplete | weak | pass | cleared.
func enFinishPass(card, st M, slug string, scores map[int]int, sel []bool) M {
	day := today()
	complete := scores[enWordKey] >= enFlipOK
	scoreMap := M{itoa(enWordKey): scores[enWordKey]}
	sum, n := scores[enWordKey], 1
	for i, on := range sel {
		if on {
			complete = complete && scores[i] >= enFlipOK
			scoreMap[itoa(i)] = scores[i]
			sum += scores[i]
			n++
		}
	}
	if !complete || n == 1 {
		enSaveCurrent(st, scores)
		return M{"status": "incomplete"}
	}
	avg := roundN(float64(sum)/float64(n), 1)
	stars := enStars(avg)
	goal := orInt(card["wh_goal"], 2)
	passes := arr(st["passes"])
	st["current"] = M{}
	if avg < enPassQuality {
		return M{"status": "weak", "avg": avg, "stars": stars, "done": len(passes), "goal": goal}
	}
	passes = append(passes, M{"avg": avg, "stars": stars, "scores": scoreMap, "day": day})
	st["passes"] = passes
	done := len(passes)
	card["wh_runs"] = done
	xp := 0
	if enAward(st, fmt.Sprintf("warehouse:pass:%s:%d:%s", slug, done, day)) {
		xp = 2
	}
	if done < goal {
		return M{"status": "pass", "avg": avg, "stars": stars, "done": done, "goal": goal, "xp": xp}
	}
	total, best := 0.0, 0
	for _, p := range passes {
		total += num(obj(p)["avg"])
		best = max(best, integer(obj(p)["stars"]))
	}
	final := roundN(total/float64(done), 1)
	prev, had := st["cleared"].(M)
	prevStars := integer(prev["stars"])
	cleared := M{"stars": max(prevStars, best), "avg": math.Max(num(prev["avg"]), final), "scores": scoreMap, "day": day, "passes": done}
	st["cleared"] = cleared
	card["wh_stars"], card["wh_avg"], card["wh_state"] = cleared["stars"], cleared["avg"], "done"
	st["passes"] = []any{}
	improved := best > prevStars
	if improved {
		if enAward(st, fmt.Sprintf("warehouse:clear:%s:%d", slug, best)) {
			xp += 5 * (best - prevStars)
		} else if !had && enAward(st, "warehouse:clear:"+slug) {
			xp += 5 * best
		}
	}
	return M{"status": "cleared", "avg": cleared["avg"], "stars": cleared["stars"], "done": done, "goal": goal, "xp": xp, "improved": improved || !had}
}

func enWhAttempt(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	key := b.need("key", -1, 2)
	score := b.need("score", 0, 100)
	if b.err != nil {
		return nil, b.err
	}
	w, err := c.enNeedWord(id)
	if err != nil {
		return nil, err
	}
	n := enRunN(w)
	if key >= n {
		return nil, herr(400, "bad sentence index")
	}
	card, err := c.enCard(id)
	if err != nil {
		return nil, err
	}
	st := enLoadRun(str(card["wh_run"]))
	sel := make([]bool, n)
	if raw, ok := st["sel"].([]any); ok && len(raw) == n {
		for i, v := range raw {
			sel[i] = truthy(v)
		}
	} else {
		for i := range sel {
			sel[i] = true
		}
		st["sel"] = sel
	}
	if integer(card["wh_goal"]) == 0 {
		s, err := c.enSettings()
		if err != nil {
			return nil, err
		}
		card["wh_goal"] = orInt(s["warehouse_passes"], 2)
	}
	if s := str(card["wh_state"]); (s == "" || s == "away") && truthy(card["known"]) {
		card["wh_state"] = "shelf"
	}
	slug := strings.ToLower(orS(w["slug"], w["word"]))
	scores := map[int]int{}
	for k, v := range obj(st["current"]) {
		if i, err := strconv.Atoi(k); err == nil {
			scores[i] = integer(v)
		}
	}
	scores[key] = max(scores[key], score)
	ok := score >= enFlipOK
	xp := 0
	best := obj(st["best"])
	best[itoa(key)] = max(integer(best[itoa(key)]), score)
	st["flips"] = integer(st["flips"]) + 1
	if ok {
		st["ok"] = integer(st["ok"]) + 1
		if enAward(st, fmt.Sprintf("warehouse:%s:%d:%s", slug, key, today())) {
			xp += 3
		}
	}
	next := key
	res := M{"status": "incomplete"}
	if ok {
		for j, on := range sel {
			if on && scores[j] < enFlipOK {
				next = j
				break
			}
		}
		res = enFinishPass(card, st, slug, scores, sel)
		if s := str(res["status"]); s != "incomplete" {
			scores = map[int]int{}
			if s != "cleared" {
				next = enWordKey
			}
		}
		xp += integer(res["xp"])
	} else {
		enSaveCurrent(st, scores)
	}
	card["english_xp"] = integer(card["english_xp"]) + xp
	card["wh_run"] = toJSON(st)
	if err := c.saveCard(card); err != nil {
		return nil, err
	}
	if _, err := c.addSpeech(id, "warehouse", score, ok, nil, false); err != nil {
		return nil, err
	}
	if err := c.addPilotXP(xp); err != nil {
		return nil, err
	}
	out := M{}
	for k, v := range scores {
		out[itoa(k)] = v
	}
	label, color := speech.Verdict(score)
	return M{
		"score": score, "ok": ok, "need": enFlipOK, "verdict": label, "color": color,
		"xp": xp, "next_key": next, "scores": out, "sel": sel,
		"runs": integer(card["wh_runs"]), "goal": orInt(card["wh_goal"], 2), "state": str(card["wh_state"]),
		"stars": integer(card["wh_stars"]), "avg": num(card["wh_avg"]), "result": res,
	}, nil
}

func enWhSelect(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	raw, ok := b.m["sel"].([]any)
	if !ok {
		b.bad("sel")
	}
	vals := make([]bool, len(raw))
	for i, v := range raw {
		if vals[i], ok = enParseBool(v); !ok {
			b.bad("sel")
		}
	}
	if b.err != nil {
		return nil, b.err
	}
	w, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	n := enRunN(w)
	st := enLoadRun(str(card["wh_run"]))
	sel := make([]bool, n)
	copy(sel, vals)
	if n > 0 {
		anyOn := false
		for _, v := range sel {
			anyOn = anyOn || v
		}
		if !anyOn {
			sel[0] = true
		}
		st["sel"] = sel
	}
	card["wh_run"] = toJSON(st)
	return M{"sel": sel}, c.saveCard(card)
}

func enWhQuality(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	group := b.oneOf("group", "", true, enQGroups...)
	score := b.need("score", 0, 100)
	self := b.bool("self_rated", false)
	var si *int
	if b.has("si") {
		v := b.optInt("si", 0)
		si = &v
	}
	if b.err != nil {
		return nil, b.err
	}
	w, err := c.enNeedWord(id)
	if err != nil {
		return nil, err
	}
	n := len(enCardSents(w))
	if n == 0 {
		return nil, herr(400, "no sentences")
	}
	card, err := c.enCard(id)
	if err != nil {
		return nil, err
	}
	settings, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	q := enQualityOf(card, settings)
	res, slot := q.auto(group, score, si, self, n)
	q.flush(card)
	cnt := q.counts(n)
	complete := false
	st := str(card["wh_state"])
	if q.complete(n) && st != "done" {
		avg := q.average()
		stars := enStars(avg)
		gain := 5
		if stars >= 2 {
			gain = 10
		}
		card["wh_avg"], card["wh_stars"], card["wh_state"] = avg, stars, "done"
		card["english_xp"] = integer(card["english_xp"]) + gain
		complete = true
	} else if st == "" {
		card["wh_state"] = "shelf"
	}
	if err := c.saveCard(card); err != nil {
		return nil, err
	}
	var key, need any
	if slot != nil {
		key = slot.key
		if res == "low" {
			t := 0
			for _, s := range enSlots("word", n) {
				if s.key == slot.key {
					t = s.need
				}
			}
			need = t
		}
	}
	return M{
		"ok": true, "result": res, "key": key, "need": need,
		"filled": cnt.filled, "goal": cnt.goal, "hint": cnt.hint, "by": cnt.by, "done_keys": cnt.keys,
		"left_today": q.left(), "complete": complete, "stars": integer(card["wh_stars"]), "avg": num(card["wh_avg"]),
		"state": str(card["wh_state"]), "cap": enDailyCap(settings),
	}, nil
}

func enWhQualityGoal(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	goal := b.need("goal", 5, 20)
	if b.err != nil {
		return nil, b.err
	}
	w, card, err := c.enWordCard(id)
	if err != nil {
		return nil, err
	}
	settings, err := c.enSettings()
	if err != nil {
		return nil, err
	}
	n := len(enCardSents(w))
	q := enQualityOf(card, settings)
	q.ensure(n)
	goal = enGoal(goal, len(enSlots("word", n)))
	q.rec["goal"] = goal
	q.flush(card)
	cnt := q.counts(n)
	return M{"ok": true, "goal": goal, "filled": cnt.filled, "hint": cnt.hint, "complete": q.complete(n)}, c.saveCard(card)
}

func enWhGoal(c *ctx) (any, error) {
	b, err := c.enBody()
	if err != nil {
		return nil, err
	}
	id := b.id("word_id")
	goal := b.need("goal", 1, 20)
	if b.err != nil {
		return nil, b.err
	}
	switch goal {
	case 1, 2, 3, 5:
	default:
		return nil, herr(400, "goal must be one of 1,2,3,5")
	}
	card, err := c.enCard(id)
	if err != nil {
		return nil, err
	}
	card["wh_goal"] = goal
	return M{"goal": goal}, c.saveCard(card)
}
