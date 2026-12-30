package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/courses"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// Курсы отсека «Отдых». Формат прогресса общий с Python-версией сайта.

// s10Slots — сколько программ считается одновременно.
var s10Slots = make(chan struct{}, 3)

// s10Hits — ограничитель частых запусков: ключ → моменты обращений.
var s10Hits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func s10Limit(key string, n int, per time.Duration) error {
	now := time.Now()
	s10Hits.Lock()
	defer s10Hits.Unlock()
	if len(s10Hits.m) > 5000 {
		for k, v := range s10Hits.m {
			if now.Sub(v[len(v)-1]) > per {
				delete(s10Hits.m, k)
			}
		}
	}
	live := s10Hits.m[key][:0]
	for _, t := range s10Hits.m[key] {
		if now.Sub(t) < per {
			live = append(live, t)
		}
	}
	if len(live) >= n {
		s10Hits.m[key] = live
		return herr(429, "too many requests")
	}
	s10Hits.m[key] = append(live, now)
	return nil
}

// s10Who — пилот или адрес гостя: ключ для ограничителя.
func s10Who(c *ctx) string {
	if p := c.opt(); p != nil {
		return "p" + strconv.FormatInt(p.ID, 10)
	}
	host := c.r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i > 0 {
		host = host[:i]
	}
	return "ip" + host
}

type s10State struct {
	c      *ctx
	pilot  *store.Pilot
	course string
	*courses.State
}

func s10Load(c *ctx, course string) (*s10State, error) {
	st := &s10State{c, c.opt(), course, (&courses.State{}).Fix()}
	if st.pilot == nil {
		return st, nil
	}
	var raw string
	err := c.db().QueryRowContext(c, `SELECT state_json FROM lounge_course_progress WHERE pilot_id=? AND course=?`, st.pilot.ID, course).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(raw), st.State) != nil {
		return nil, herr(500, "course progress is damaged")
	}
	st.Fix()
	return st, nil
}

func (st *s10State) save(gained int) error {
	if st.pilot == nil { // у гостя хранить прогресс негде: общий на всех был бы чужим
		return nil
	}
	return s2Tx(st.c, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(st.c, `INSERT INTO lounge_course_progress(pilot_id, course, state_json, updated_at) VALUES(?,?,?,?)
			ON CONFLICT(pilot_id, course) DO UPDATE SET state_json=excluded.state_json, updated_at=excluded.updated_at`,
			st.pilot.ID, st.course, toJSON(st.State), nowStamp()); err != nil || gained == 0 {
			return err
		}
		if _, err := s2AddXP(st.c, tx, st.pilot.ID, gained); err != nil {
			return err
		}
		_, err := tx.ExecContext(st.c, `INSERT INTO lounge_scores(pilot_id, callsign, game, score, created_at) VALUES(?,?,?,?,?)`,
			st.pilot.ID, st.pilot.Callsign, "course_"+st.course, st.Score(), nowStamp())
		return err
	})
}

func (st *s10State) brief(out M) M {
	out["done"], out["due"], out["score"], out["saved"] = st.Done(), st.Due(unixNow()), st.Score(), st.pilot != nil
	return out
}

func (st *s10State) record(it *courses.Item, ok bool, out M) (any, error) {
	gained := st.Record(it.ID, ok, it.XP, unixNow())
	if ok && it.Step() {
		st.Forget(it.ID)
	}
	if err := st.save(gained); err != nil {
		return nil, err
	}
	out["xp_gained"] = gained
	return st.brief(out), nil
}

func s10Course(c *ctx) (id, lang string, err error) {
	id = c.param("course")
	if lang = courses.Lang(id); lang == "" {
		return "", "", herr(404, "unknown course")
	}
	return id, lang, nil
}

func s10Item(course, id string) (*courses.Item, error) {
	if it := courses.Find(course, id); it != nil {
		return it, nil
	}
	return nil, herr(404, "unknown task")
}

// s10Public — задание без ответов: верный вариант и решение остаются на сервере.
func s10Public(it *courses.Item) M {
	out := M{"id": it.ID, "kind": it.Kind, "prompt": it.Prompt, "xp": it.XP}
	switch it.Kind {
	case "quiz":
		out["options"] = it.Options
	case "code":
		out["title"], out["start"], out["page"] = it.Title, it.Start, it.Page
		out["need"], out["hints"] = append([]string{}, strings.Fields(it.Need)...), len(it.Hint)
	case "file", "take", "do":
		out["title"], out["paths"], out["run"], out["own"] = it.Title, append([]string{}, it.Paths...), it.Run, it.Own != ""
	}
	return out
}

func init() {
	const base = "/api/lounge/courses"
	on("GET", base, func(c *ctx) (any, error) {
		out := []M{}
		for _, x := range courses.Courses {
			st, err := s10Load(c, x.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, M{"id": x.ID, "lang": x.Lang, "lessons": len(courses.Lessons(x.ID)),
				"items": courses.ItemCount(x.ID), "score": st.Score()})
		}
		return out, nil
	})
	on("GET", base+"/harness.py", func(*ctx) (any, error) { return M{"source": courses.PyHarness}, nil })
	on("GET", base+"/harness.js", func(*ctx) (any, error) { return M{"source": courses.WebHarness()}, nil })
	on("GET", base+"/{course}", func(c *ctx) (any, error) {
		id, lang, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		lessons := []M{}
		for _, l := range courses.Lessons(id) {
			items := make([]M, len(l.Items))
			for i, it := range l.Items {
				items[i] = s10Public(it)
			}
			lessons = append(lessons, M{"id": l.ID, "title": l.Title, "module": l.Module, "theory": l.Theory, "items": items})
		}
		return st.brief(M{"id": id, "lang": lang, "lessons": lessons, "lesson": st.Lesson, "drafts": st.Drafts}), nil
	})
	files := func(c *ctx) (string, *courses.Item, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return "", nil, err
		}
		it, err := s10Item(id, c.param("item"))
		if err == nil && it.Kind != "file" && it.Kind != "take" {
			err = herr(422, "no files in this step")
		}
		return id, it, err
	}
	on("GET", base+"/{course}/files/{item}", func(c *ctx) (any, error) {
		id, it, err := files(c)
		if err != nil {
			return nil, err
		}
		out := []M{}
		for _, s := range it.Files(id) {
			text := ""
			if !s.Image() {
				text = string(s.Read())
			}
			out = append(out, M{"path": s.Path, "text": text, "image": s.Image()})
		}
		return out, nil
	})
	on("GET", base+"/{course}/files/{item}/zip", func(c *ctx) (any, error) {
		id, it, err := files(c)
		if err != nil {
			return nil, err
		}
		b, err := it.Zip(id)
		if err != nil {
			return nil, err
		}
		writeBytes(c, 200, "application/zip", b, map[string]string{
			"Content-Disposition": `attachment; filename="` + id + "-" + it.ID + `.zip"`})
		return handled, nil
	})
	// Папка ученика отсюда не видна: свой файл сверяем по вставленному тексту, остальное он отмечает сам.
	on("POST", base+"/{course}/step", func(c *ctx) (any, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("item")
		item, mine := f.str("item", "", 0, 64), f.str("code", "", 0, 200000)
		if f.err != nil {
			return nil, f.err
		}
		it, err := s10Item(id, item)
		if err != nil {
			return nil, err
		}
		if !it.Step() {
			return nil, herr(422, "not a project step")
		}
		ok, why := true, ""
		if it.Kind == "file" && it.Own == "" {
			if strings.TrimSpace(mine) == "" {
				return nil, herr(422, "empty file")
			}
			ok, why = courses.Compare(mine, string(it.Files(id)[0].Read()))
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		after := ""
		if ok {
			after = it.After
		}
		return st.record(it, ok, M{"ok": ok, "message": why, "after": after})
	})
	on("POST", base+"/{course}/answer", func(c *ctx) (any, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("item")
		f.need("value")
		item := f.str("item", "", 0, 64)
		if f.err != nil {
			return nil, f.err
		}
		it, err := s10Item(id, item)
		if err != nil {
			return nil, err
		}
		if it.Kind != "quiz" && it.Kind != "answer" {
			return nil, herr(422, "code task")
		}
		ok := false
		switch v := f.m["value"].(type) {
		case float64:
			ok = v == float64(int(v)) && it.CheckChoice(int(v)) || it.Kind == "answer" && it.CheckText(str(v))
		case string:
			ok = it.Kind == "answer" && it.CheckText(v)
		default:
			return nil, herr(422, "invalid value")
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		explain := ""
		if ok {
			explain = it.Explain
		}
		return st.record(it, ok, M{"ok": ok, "explain": explain})
	})

	// code читает тело с кодом; item == nil — «просто выполнить».
	code := func(c *ctx, course string) (string, *courses.Item, error) {
		f, err := s2Body(c)
		if err != nil {
			return "", nil, err
		}
		f.need("code")
		src, item := f.str("code", "", 0, courses.MaxCode), f.str("item", "", 0, 64)
		if f.err != nil || item == "" {
			return src, nil, f.err
		}
		it, err := s10Item(course, item)
		if err == nil && it.Kind != "code" {
			err = herr(422, "not a code task")
		}
		return src, it, err
	}
	on("POST", base+"/{course}/run", func(c *ctx) (any, error) {
		id, lang, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		if courses.ClientSide(lang) {
			return nil, herr(422, "this code runs in the browser")
		}
		if err := s10Limit("course:"+s10Who(c), 40, time.Minute); err != nil {
			return nil, err
		}
		src, it, err := code(c, id)
		if err != nil {
			return nil, err
		}
		wait := time.NewTimer(8 * time.Second)
		defer wait.Stop()
		select {
		case s10Slots <- struct{}{}:
		case <-wait.C:
			return nil, herr(503, "busy")
		case <-c.Done():
			return nil, c.Err()
		}
		res, err := func() (courses.Result, error) {
			defer func() { <-s10Slots }()
			return courses.Run(id, src, it)
		}()
		if err != nil {
			return nil, err
		}
		out := M{"output": res.Output, "error": res.Error, "ok": res.OK, "message": res.Message, "image": res.Image}
		if it == nil {
			return out, nil
		}
		out["after"] = ""
		if res.OK {
			out["after"] = it.After
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		return st.record(it, res.OK, out)
	})
	on("POST", base+"/{course}/job", func(c *ctx) (any, error) {
		id, lang, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		if !courses.ClientSide(lang) {
			return nil, herr(422, "this code runs on the server")
		}
		src, it, err := code(c, id)
		if err != nil {
			return nil, err
		}
		out := M{"job": courses.Job(lang, it, src), "rule": "", "after": ""}
		if it != nil {
			out["rule"], out["after"] = it.Rules(src, lang), it.After
		}
		return out, nil
	})
	on("POST", base+"/{course}/result", func(c *ctx) (any, error) {
		id, lang, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("item")
		f.need("ok")
		item, ok := f.str("item", "", 0, 64), f.bool("ok", false)
		if f.err != nil {
			return nil, f.err
		}
		it, err := s10Item(id, item)
		if err != nil {
			return nil, err
		}
		if !courses.ClientSide(lang) || it.Kind != "code" {
			return nil, herr(422, "not a browser task")
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		return st.record(it, ok, M{})
	})
	on("POST", base+"/{course}/hint", func(c *ctx) (any, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("item")
		f.need("level")
		item, level := f.str("item", "", 0, 64), f.intIn("level", 1, 1, 20)
		if f.err != nil {
			return nil, f.err
		}
		it, err := s10Item(id, item)
		if err != nil {
			return nil, err
		}
		if it.Kind != "code" {
			return nil, herr(422, "not a code task")
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		n, solution := min(level, len(it.Hint)), ""
		if level > len(it.Hint) {
			level, solution = courses.SolutionLevel, it.Solution
		}
		st.NoteHint(it.ID, level)
		return M{"hints": it.Hint[:n], "total": len(it.Hint), "solution": solution}, st.save(0)
	})
	on("PUT", base+"/{course}/draft", func(c *ctx) (any, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("item")
		f.need("code")
		item, src := f.str("item", "", 0, 64), f.str("code", "", 0, courses.MaxCode)
		if f.err != nil {
			return nil, f.err
		}
		it, err := s10Item(id, item)
		if err != nil {
			return nil, err
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		if s := strings.TrimSpace(src); s != "" && s != strings.TrimSpace(it.Start) {
			st.Drafts[it.ID] = src
		} else {
			delete(st.Drafts, it.ID)
		}
		return M{"ok": true}, st.save(0)
	})
	on("PUT", base+"/{course}/place", func(c *ctx) (any, error) {
		id, _, err := s10Course(c)
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("lesson")
		lesson := f.str("lesson", "", 0, 64)
		if f.err != nil {
			return nil, f.err
		}
		st, err := s10Load(c, id)
		if err != nil {
			return nil, err
		}
		for _, l := range courses.Lessons(id) {
			if l.ID == lesson {
				st.Lesson = lesson
				return M{"ok": true}, st.save(0)
			}
		}
		return M{"ok": true}, nil
	})
}
