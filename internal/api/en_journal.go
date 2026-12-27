package api

import (
	"fmt"
	"strings"
)

var enStarRanks = []struct {
	at   int
	name string
}{{0, "Кадет"}, {100, "Пилот-стажёр"}, {300, "Мичман"}, {700, "Лейтенант"}, {1500, "Капитан-лейтенант"}, {3000, "Капитан"}, {6000, "Коммодор"}, {12000, "Адмирал флота"}}

func enPct(ok, n int) any {
	if n == 0 {
		return nil
	}
	return roundN(100*float64(ok)/float64(n), 1)
}

func enJournal(c *ctx) (any, error) {
	out, err := c.enProgress()
	if err != nil {
		return nil, err
	}
	pid := c.pid()
	day := today()
	stRank := "—"
	if p := c.opt(); p != nil {
		for _, r := range enStarRanks {
			if p.XP >= r.at {
				stRank = r.name
			}
		}
	}
	since := addDays(day, -89)
	revs, err := c.enDayCounts("english_review_log", since)
	if err != nil {
		return nil, err
	}
	spk, err := c.enDayCounts("english_speech_attempts", since)
	if err != nil {
		return nil, err
	}
	start := addDays(day, -(enWeekday(day) + 7*11))
	heat := []M{}
	xpBy := map[string]int{}
	for d := start; d <= day; d = addDays(d, 1) {
		xp := 3 * (revs[d] + spk[d])
		xpBy[d] = xp
		heat = append(heat, M{"date": d, "xp": xp, "today": d == day})
	}
	weeks := make([]int, 12)
	for w := range weeks {
		end := addDays(day, -7*(11-w))
		for i := 0; i < 7; i++ {
			weeks[w] += xpBy[addDays(end, -i)]
		}
	}

	type tally struct{ ok, n int }
	modes := map[string]*tally{"reading": {}, "questions": {}, "speaking": {}, "review": {}}
	att, err := c.rows(`SELECT mode, COUNT(*) AS n, COALESCE(SUM(ok!=0),0) AS ok FROM english_speech_attempts WHERE pilot_id=? AND created_at>=? GROUP BY mode`, pid, since)
	if err != nil {
		return nil, err
	}
	for _, a := range att {
		t := modes[str(a["mode"])]
		if t == nil {
			t = modes["speaking"]
		}
		t.n += integer(a["n"])
		t.ok += integer(a["ok"])
	}
	rv, err := c.row(`SELECT COUNT(*) AS n, COALESCE(SUM(grade>=3),0) AS ok FROM english_review_log WHERE pilot_id=? AND created_at>=?`, pid, since)
	if err != nil {
		return nil, err
	}
	modes["review"].n += integer(rv["n"])
	modes["review"].ok += integer(rv["ok"])
	modeOut := M{}
	totOK, totN := 0, 0
	for k, t := range modes {
		modeOut[k] = M{"ok": t.ok, "n": t.n, "pct": enPct(t.ok, t.n)}
		totOK += t.ok
		totN += t.n
	}

	counts, err := c.enSetCounts(`slug LIKE 'dev:%' OR slug LIKE 'dev-%'`)
	if err != nil {
		return nil, err
	}
	sets := []M{}
	for i, s := range enCatalog {
		sets = append(sets, M{"id": s.id, "code": s.code, "name": s.code + " · " + s.name, "known": counts[i][1], "total": counts[i][0]})
	}

	bad, err := c.rows(`SELECT l.word_id, l.grade, COALESCE(w.word,'?') AS word FROM english_review_log l LEFT JOIN vocab_words w ON w.id=l.word_id
		WHERE l.pilot_id=? AND l.created_at>=? AND l.grade<=2 ORDER BY l.id DESC LIMIT 40`, pid, addDays(day, -6))
	if err != nil {
		return nil, err
	}
	mistakes := []M{}
	seen := map[int]bool{}
	for _, r := range bad {
		if id := integer(r["word_id"]); !seen[id] {
			seen[id] = true
			mistakes = append(mistakes, r)
		}
	}
	badges, err := c.enBadges()
	if err != nil {
		return nil, err
	}
	out["st_rank"], out["weeks"], out["heat"] = stRank, weeks, heat
	out["accuracy"] = M{"overall": enPct(totOK, totN), "total": totN, "modes": modeOut}
	out["sets"], out["mistakes"], out["badges"] = sets, mistakes, badges
	return out, nil
}

type enBadge struct {
	id, title, desc string
}

func enBadgeList() []enBadge {
	out := []enBadge{{"first_step", "Первый шаг", "первое занятие этим языком"}}
	for _, n := range []int{10, 100, 500, 1000} {
		out = append(out, enBadge{fmt.Sprintf("known_%d", n), fmt.Sprintf("Словарный запас: %d", n), fmt.Sprintf("слов «знаю» или выучено: %d", n)})
	}
	out = append(out, enBadge{"set_1000", "Фундамент", "все слова набора top-1000 «знаю» или выучены"})
	for _, n := range []int{3, 7, 30} {
		out = append(out, enBadge{fmt.Sprintf("streak_%d", n), fmt.Sprintf("Серия языка: %d", n), fmt.Sprintf("этот язык без пропусков, дней подряд: %d", n)})
	}
	out = append(out,
		enBadge{"perfect_session", "Без ошибок", "10 верных ответов подряд"},
		enBadge{"speaker", "Голос", "50 ответов голосом с оценкой от 85"},
		enBadge{"reviewer", "Без долгов", "повторение слов 7 дней подряд"},
		enBadge{"dictation_7", "Чистый диктант", "7 диктантов без единой ошибки"},
		enBadge{"hard_word", "Трудное слово побеждено", "три ошибки в слове, потом три верных ответа подряд"},
	)
	for _, l := range []string{"A1", "A2", "B1", "B2", "C1", "C2"} {
		out = append(out, enBadge{"level_" + strings.ToLower(l), "Уровень " + l + " пройден", "изучены все уроки «Пути» уровня " + l})
	}
	return out
}

// enStreak — длина непрерывной серии дней, в которую попал день n.
type enStreak map[int]bool

func (s enStreak) add(n int) int {
	if s[n] {
		return 0
	}
	s[n] = true
	size := 1
	for i := n - 1; s[i]; i-- {
		size++
	}
	for i := n + 1; s[i]; i++ {
		size++
	}
	return size
}

// enBadges — английские достижения по журналу занятий и карточкам.
func (c *ctx) enBadges() ([]M, error) {
	got := map[string]string{}
	pid := c.pid()
	if pid != 0 {
		has, err := c.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='pilot_achievements'`)
		if err != nil {
			return nil, err
		}
		if has > 0 {
			rs, err := c.rows(`SELECT achievement_id, earned_at, source FROM pilot_achievements WHERE pilot_id=? AND achievement_id LIKE 'en:%'`, pid)
			if err != nil {
				return nil, err
			}
			for _, r := range rs {
				d := cut(str(r["earned_at"]), 10)
				if strings.HasSuffix(str(r["source"]), "-before") {
					d = ""
				}
				got[strings.TrimPrefix(str(r["achievement_id"]), "en:")] = d
			}
		}
		events, err := c.rows(`SELECT day, section, ref, ok, score FROM study_events WHERE pilot_id=? AND lang='en' AND section!='typing' ORDER BY done_at, id`, pid)
		if err != nil {
			return nil, err
		}
		lang, review := enStreak{}, enStreak{}
		clean := map[string]bool{}
		hard := map[string][2]int{}
		perfect, spoken := 0, 0
		for _, e := range events {
			d := cut(str(e["day"]), 10)
			n := ordinal(d)
			if n == 0 {
				continue
			}
			win := func(id string) {
				if _, ok := got[id]; !ok {
					got[id] = d
				}
			}
			size := lang.add(n)
			for _, need := range []int{3, 7, 30} {
				if size >= need {
					win(fmt.Sprintf("streak_%d", need))
				}
			}
			win("first_step")
			sec, ref, score := str(e["section"]), str(e["ref"]), integer(e["score"])
			switch {
			case sec == "review":
				if review.add(n) >= 7 {
					win("reviewer")
				}
			case sec == "speaking" && score >= 85:
				if spoken++; spoken >= 50 {
					win("speaker")
				}
			case sec == "dictation" && score == 100:
				clean[ref] = true
				if len(clean) >= 7 {
					win("dictation_7")
				}
			}
			if e["ok"] == nil {
				continue
			}
			ok := truthy(e["ok"])
			if ok {
				if perfect++; perfect >= 10 {
					win("perfect_session")
				}
			} else {
				perfect = 0
			}
			if ref == "" {
				continue
			}
			h := hard[ref]
			if !ok {
				hard[ref] = [2]int{h[0] + 1, 0}
			} else if h[0] > 0 {
				h[1]++
				hard[ref] = h
				if h[0] >= 3 && h[1] >= 3 {
					win("hard_word")
				}
			}
		}
		known, err := c.count(`SELECT COUNT(*) FROM (`+enLearned+`)`, pid)
		if err != nil {
			return nil, err
		}
		for _, need := range []int{10, 100, 500, 1000} {
			id := fmt.Sprintf("known_%d", need)
			if _, ok := got[id]; !ok && known >= need {
				got[id] = ""
			}
		}
		if known >= 1000 {
			top, err := c.count(`SELECT COUNT(*) FROM vocab_words WHERE rank BETWEEN 1 AND 1000 AND id IN (`+enLearned+`)`, pid)
			if err != nil {
				return nil, err
			}
			if _, ok := got["set_1000"]; !ok && top >= 1000 {
				got["set_1000"] = ""
			}
		}
	}
	out := []M{}
	for _, b := range enBadgeList() {
		d, ok := got[b.id]
		var date any
		if d != "" {
			date = d
		}
		out = append(out, M{"id": b.id, "title": b.title, "desc": b.desc, "ok": ok, "date": date})
	}
	return out, nil
}
