package api

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

func wordKey(ref any) string { return "w:" + str(ref) }

func verbKey(lemma string) string { return "verb:" + strings.ToLower(strings.TrimSpace(lemma)) }

func lessonKey(id string) string { return "lesson:" + strings.ToLower(strings.TrimSpace(id)) }

func exerciseKey(lesson, drill string) string {
	return "exercise:" + strings.ToLower(strings.TrimSpace(lesson)) + ":" + strings.ToLower(strings.TrimSpace(drill))
}

func langOr(l string) string {
	if l == "" {
		return "en"
	}
	return strings.ToLower(l)
}

func (c *ctx) markWorked(lang, kind, key string, progress, total, attempts int) (bool, error) {
	pid := c.pid()
	if pid == 0 || key == "" {
		return false, nil
	}
	key = cut(key, 200)
	total = max(1, total)
	err := c.exec(`INSERT INTO course_item_progress(pilot_id, language, kind, item_key, progress, total, attempts, worked, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(pilot_id, language, kind, item_key) DO UPDATE SET
		progress=MAX(progress, excluded.progress), total=excluded.total, attempts=attempts+excluded.attempts,
		worked=(MAX(progress, excluded.progress) >= excluded.total), updated_at=excluded.updated_at`,
		pid, langOr(lang), kind, key, max(0, progress), total, max(0, attempts), b2i(progress >= total), nowStamp())
	if err != nil {
		return false, err
	}
	n, err := c.count(`SELECT worked FROM course_item_progress WHERE pilot_id=? AND language=? AND kind=? AND item_key=?`, pid, langOr(lang), kind, key)
	return n != 0, err
}

func (c *ctx) workedKeys(lang, kind string) (map[string]bool, error) {
	out := map[string]bool{}
	pid := c.pid()
	if pid == 0 {
		return out, nil
	}
	q := `SELECT item_key FROM course_item_progress WHERE pilot_id=? AND language=? AND worked=1`
	args := []any{pid, langOr(lang)}
	if kind != "" {
		q += ` AND kind=?`
		args = append(args, kind)
	}
	keys, err := c.strs(q, args...)
	for _, k := range keys {
		out[k] = true
	}
	return out, err
}

func (c *ctx) finishLesson(lang, lesson string, ids []string) (bool, error) {
	if c.pid() == 0 || len(ids) == 0 {
		return false, nil
	}
	done, err := c.workedKeys(lang, "exercise")
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if !done[exerciseKey(lesson, id)] {
			return false, nil
		}
	}
	return c.markWorked(lang, "lesson", lessonKey(lesson), 1, 1, 0)
}

func unworkedFirst[T any](items []T, key func(T) string, worked map[string]bool) []T {
	out := append([]T(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return !worked[key(out[i])] && worked[key(out[j])] })
	return out
}

// sortRow — раздел быстрой сортировки «Знаю / Не знаю».
type sortRow struct {
	Known      bool
	Mark       string
	ReturnedAt int64
}

func (s sortRow) mark() string {
	if s.Mark == "known" || s.Mark == "unknown" {
		return s.Mark
	}
	if s.Known {
		return "known"
	}
	return ""
}

func (s sortRow) place(mark string) sortRow {
	before := s.mark()
	s.Mark = mark
	s.Known = mark == "known"
	if mark != "" {
		s.ReturnedAt = 0
	} else if before != "" {
		s.ReturnedAt = time.Now().UnixMilli()
	}
	return s
}

func isView(v string) bool { return v == "main" || v == "known" || v == "unknown" }

func pickView[T comparable](items []T, rows map[T]sortRow, view string) ([]T, M) {
	groups := map[string][]T{"main": {}, "known": {}, "unknown": {}}
	for _, it := range items {
		g := rows[it].mark()
		if g == "" {
			g = "main"
		}
		groups[g] = append(groups[g], it)
	}
	counts := M{"main": len(groups["main"]), "known": len(groups["known"]), "unknown": len(groups["unknown"])}
	chosen := groups[view]
	if view == "main" {
		sort.SliceStable(chosen, func(i, j int) bool { return rows[chosen[i]].ReturnedAt < rows[chosen[j]].ReturnedAt })
	}
	return chosen, counts
}

func itoa(n int) string { return strconv.Itoa(n) }
