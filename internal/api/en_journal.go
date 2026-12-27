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

// enBadges — английские достижения из общего списка.
func (c *ctx) enBadges() ([]M, error) {
	got := map[string]string{}
	if c.pid() != 0 {
		all, err := c.achEarned()
		if err != nil {
			return nil, err
		}
		for k, g := range all {
			if id, ok := strings.CutPrefix(k, "en:"); ok {
				got[id] = g.day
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
