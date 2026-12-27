package api

import (
	"sort"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
)

const (
	maxPathItems = 60_000
	sharedSet    = "*"
)

func (c *ctx) pathRow() (M, error) {
	if c.pid() == 0 {
		return nil, nil
	}
	return c.row(`SELECT progress, marks FROM path_progress WHERE pilot_id=?`, c.pid())
}

func (c *ctx) pathProgress() (M, error) {
	r, err := c.pathRow()
	return parseObj(str(r["progress"])), err
}

func (c *ctx) savePath(progress, marks M) error {
	return c.exec(`INSERT INTO path_progress(pilot_id, progress, marks, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(pilot_id) DO UPDATE SET progress=excluded.progress, marks=excluded.marks, updated_at=excluded.updated_at`,
		c.pid(), toJSON(progress), toJSON(marks), nowStamp())
}

// savePathItem записывает одну карточку «Пути».
func (c *ctx) savePathItem(key string, rec M) error {
	r, err := c.pathRow()
	if err != nil {
		return err
	}
	p := parseObj(str(r["progress"]))
	p[key] = rec
	return c.savePath(p, parseObj(str(r["marks"])))
}

type wordRow struct {
	sortRow
	table string
	id    any
}

// wordRows — разделы слов и глаголов пилота по ключам модуля.
func (c *ctx) wordRows() (map[string]wordRow, error) {
	out := map[string]wordRow{}
	pid := c.pid()
	rs, err := c.rows(`SELECT id, word_id, known, mark, returned_at FROM card_progress WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		out["w:"+str(r["word_id"])] = wordRow{cardSort(r), "card_progress", r["id"]}
	}
	if rs, err = c.rows(`SELECT id, lemma, mark, returned_at FROM verb_marks WHERE pilot_id=?`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		out["v:"+str(r["lemma"])] = wordRow{cardSort(r), "verb_marks", r["id"]}
	}
	if rs, err = c.rows(`SELECT id, language, slug, known, mark, returned_at FROM language_word_progress WHERE pilot_id=?`, pid); err != nil {
		return nil, err
	}
	for _, r := range rs {
		out[str(r["language"])+":w:"+itoa(wordID(str(r["slug"])))] = wordRow{cardSort(r), "language_word_progress", r["id"]}
	}
	return out, nil
}

func (c *ctx) takeWordMarks(incoming map[string]M) error {
	rows, err := c.wordRows()
	if err != nil {
		return err
	}
	for _, state := range incoming {
		for key, v := range obj(state["marks"]) {
			mark, _ := v.(string)
			r, ok := rows[key]
			if !ok || mark != "known" && mark != "unknown" || r.mark() != "" || r.ReturnedAt != 0 {
				continue
			}
			r.sortRow = r.place(mark)
			rows[key] = r
			if r.table == "verb_marks" {
				err = c.exec(`UPDATE verb_marks SET mark=?, returned_at=0, updated_at=? WHERE id=? AND pilot_id=?`, mark, nowStamp(), r.id, c.pid())
			} else {
				err = c.exec(`UPDATE `+r.table+` SET mark=?, known=?, returned_at=0 WHERE id=? AND pilot_id=?`, mark, b2i(r.Known), r.id, c.pid())
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *ctx) pathOut() (M, error) {
	r, err := c.pathRow()
	if err != nil {
		return nil, err
	}
	marks := parseObj(str(r["marks"]))
	rows, err := c.wordRows()
	if err != nil {
		return nil, err
	}
	back := []string{}
	shared := M{}
	for k, w := range rows {
		m := w.mark()
		if m != "" || w.ReturnedAt != 0 {
			shared[k] = m
		}
		if m == "" && w.ReturnedAt != 0 {
			back = append(back, k)
		}
	}
	sort.Slice(back, func(i, j int) bool {
		a, b := rows[back[i]].ReturnedAt, rows[back[j]].ReturnedAt
		if a != b {
			return a < b
		}
		return back[i] < back[j]
	})
	for _, v := range marks {
		state, ok := v.(M)
		if !ok {
			continue
		}
		mine := obj(state["marks"])
		for k := range mine {
			if w, ok := rows[k]; ok {
				mine[k] = w.mark()
			}
		}
		ret := []any{}
		for _, k := range arr(state["returned"]) {
			if _, ok := rows[str(k)]; !ok {
				ret = append(ret, k)
			}
		}
		for _, k := range back {
			if _, ok := mine[k]; ok {
				ret = append(ret, k)
			}
		}
		state["marks"], state["returned"] = mine, ret
	}
	if len(shared) > 0 {
		marks[sharedSet] = M{"marks": shared, "returned": back}
	}
	return M{"progress": parseObj(str(r["progress"])), "marks": marks}, nil
}

func init() {
	on("GET", "/api/integration/path", func(c *ctx) (any, error) {
		if _, err := c.me(); err != nil {
			return nil, err
		}
		return c.pathOut()
	})
	on("POST", "/api/integration/path", func(c *ctx) (any, error) {
		if _, err := c.me(); err != nil {
			return nil, err
		}
		var b struct {
			Progress map[string]M `json:"progress"`
			Marks    map[string]M `json:"marks"`
			Full     bool         `json:"full"`
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if len(b.Progress) > maxPathItems || len(b.Marks) > 5000 {
			return nil, herr(422, "too many items")
		}
		delete(b.Marks, sharedSet)
		if len(b.Progress) > 0 || len(b.Marks) > 0 {
			r, err := c.pathRow()
			if err != nil {
				return nil, err
			}
			progress, marks := parseObj(str(r["progress"])), parseObj(str(r["marks"]))
			for k, item := range b.Progress {
				k = cut(k, 200)
				progress[k] = mylingo.MergeItem(obj(progress[k]), item)
			}
			if len(progress) > maxPathItems {
				return nil, herr(413, M{"code": "too_large"})
			}
			if len(b.Marks) > 0 {
				if err := c.takeWordMarks(b.Marks); err != nil {
					return nil, err
				}
				for id, state := range b.Marks {
					id = cut(id, 200)
					marks[id] = mylingo.MergeMarks(obj(marks[id]), state)
				}
			}
			if err := c.savePath(progress, marks); err != nil {
				return nil, err
			}
		}
		if b.Full {
			return c.pathOut()
		}
		return M{"ok": true}, nil
	})
}
