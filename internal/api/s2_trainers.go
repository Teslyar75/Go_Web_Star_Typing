package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func init() {
	on("GET", "/api/lounge/trainers/{trainer}/lessons", s2TrainerLessons)
	on("GET", "/api/lounge/trainers/{trainer}/lessons/{lesson_id}", s2TrainerLesson)
	on("GET", "/api/lounge/trainers/{trainer}/references", s2TrainerRefs)
	on("GET", "/api/lounge/trainers/{trainer}/progress", s2TrainerProgress)
	on("POST", "/api/lounge/trainers/{trainer}/lessons/{lesson_id}/done", s2TrainerDone)
}

type s2TrainerPack struct {
	Version string `json:"version"`
	Lessons []struct {
		Trainer  string          `json:"trainer"`
		LessonID string          `json:"lesson_id"`
		OrderNo  int             `json:"order_no"`
		ModuleID string          `json:"module_id"`
		TitleKey string          `json:"title_key"`
		Keys     string          `json:"keys"`
		Body     json.RawMessage `json:"body"`
	} `json:"lessons"`
	References []struct {
		Trainer  string          `json:"trainer"`
		TopicID  string          `json:"topic_id"`
		OrderNo  int             `json:"order_no"`
		TitleKey string          `json:"title_key"`
		BlurbKey string          `json:"blurb_key"`
		Theory   json.RawMessage `json:"theory"`
		Entries  json.RawMessage `json:"entries"`
	} `json:"references"`
}

var s2SeedMu sync.Mutex

func s2Trainer(c *ctx) (string, error) {
	switch name := c.param("trainer"); name {
	case "vim", "docker", "linux", "powershell":
		return name, nil
	}
	return "", herr(404, "unknown trainer")
}

// s2SeedTrainer заполняет пустой контент тренажёра из встроенного пакета.
func s2SeedTrainer(c *ctx, name string) error {
	n, err := c.count(`SELECT (SELECT COUNT(*) FROM content_lessons WHERE trainer=?) * (SELECT COUNT(*) FROM content_references WHERE trainer=?)`, name, name)
	if err != nil || n > 0 {
		return err
	}
	s2SeedMu.Lock()
	defer s2SeedMu.Unlock()
	pack := content.Cached[*s2TrainerPack]("s2_trainers")
	return s2Tx(c, func(tx *sql.Tx) error {
		var lessons, refs int
		if err := tx.QueryRowContext(c, `SELECT (SELECT COUNT(*) FROM content_lessons WHERE trainer=?), (SELECT COUNT(*) FROM content_references WHERE trainer=?)`,
			name, name).Scan(&lessons, &refs); err != nil {
			return err
		}
		if lessons > 0 && refs > 0 {
			return nil
		}
		version := pack.Version
		var active string
		err := tx.QueryRowContext(c, `SELECT version FROM content_versions WHERE active=1 LIMIT 1`).Scan(&active)
		switch {
		case err == nil:
			version = active
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(c, `INSERT INTO content_versions(version, built_at, schema_version, source, licenses, active)
				VALUES(?,?,1,'desktop','',1) ON CONFLICT(version) DO UPDATE SET active=1`, version, nowStamp()); err != nil {
				return err
			}
		default:
			return err
		}
		if lessons == 0 {
			for _, l := range pack.Lessons {
				if l.Trainer != name {
					continue
				}
				if _, err := tx.ExecContext(c, `INSERT INTO content_lessons(content_version, trainer, lesson_id, order_no, module_id, title_key, keys, body_json)
					VALUES(?,?,?,?,?,?,?,?)`, version, name, l.LessonID, l.OrderNo, l.ModuleID, l.TitleKey, l.Keys, string(l.Body)); err != nil {
					return err
				}
			}
		}
		if refs == 0 {
			for _, r := range pack.References {
				if r.Trainer != name {
					continue
				}
				if _, err := tx.ExecContext(c, `INSERT INTO content_references(content_version, trainer, topic_id, order_no, title_key, blurb_key, theory_json, entries_json)
					VALUES(?,?,?,?,?,?,?,?)`, version, name, r.TopicID, r.OrderNo, r.TitleKey, r.BlurbKey, string(r.Theory), string(r.Entries)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func s2ContentVersion(c *ctx) (string, error) {
	vs, err := c.strs(`SELECT version FROM content_versions ORDER BY active=1 DESC, version DESC LIMIT 1`)
	if err != nil || len(vs) == 0 {
		return "none", err
	}
	return vs[0], nil
}

func s2LessonBody(r M) M {
	body := parseObj(str(r["body_json"]))
	setdefault(body, "id", str(r["lesson_id"]))
	setdefault(body, "title", str(r["title_key"]))
	setdefault(body, "keys", str(r["keys"]))
	return body
}

func s2Seeded(c *ctx) (string, error) {
	name, err := s2Trainer(c)
	if err != nil {
		return "", err
	}
	return name, s2SeedTrainer(c, name)
}

func s2TrainerLessons(c *ctx) (any, error) {
	name, err := s2Seeded(c)
	if err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT lesson_id, title_key, keys, body_json FROM content_lessons WHERE trainer=? ORDER BY order_no, lesson_id`, name)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, herr(503, name+" trainer content is not seeded in the shared database")
	}
	lessons := make([]M, len(rows))
	for i, r := range rows {
		lessons[i] = s2LessonBody(r)
	}
	v, err := s2ContentVersion(c)
	if err != nil {
		return nil, err
	}
	return M{"trainer": name, "content_version": v, "lessons": lessons}, nil
}

func s2TrainerLesson(c *ctx) (any, error) {
	name, err := s2Seeded(c)
	if err != nil {
		return nil, err
	}
	r, err := c.row(`SELECT lesson_id, title_key, keys, body_json FROM content_lessons WHERE trainer=? AND lesson_id=?`, name, c.param("lesson_id"))
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, herr(404, "lesson not found")
	}
	return s2LessonBody(r), nil
}

func s2Loads(s string, def any) any {
	if s == "" {
		return def
	}
	return parseAny(s, def)
}

func s2TrainerRefs(c *ctx) (any, error) {
	name, err := s2Seeded(c)
	if err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT topic_id, title_key, blurb_key, theory_json, entries_json FROM content_references WHERE trainer=? ORDER BY order_no, topic_id`, name)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, herr(503, name+" trainer references are not seeded in the shared database")
	}
	topics := make([]M, len(rows))
	for i, r := range rows {
		topics[i] = M{"id": str(r["topic_id"]), "title": str(r["title_key"]), "blurb": str(r["blurb_key"]),
			"theory": s2Loads(str(r["theory_json"]), []any{}), "commands": s2Loads(str(r["entries_json"]), []any{})}
	}
	v, err := s2ContentVersion(c)
	if err != nil {
		return nil, err
	}
	return M{"trainer": name, "content_version": v, "topics": topics}, nil
}

func s2Progress(c *ctx, name string) (M, error) {
	done, state := []string{}, M{}
	if pid := c.pid(); pid != 0 {
		rows, err := c.rows(`SELECT lesson_id, state_json FROM trainer_progress WHERE pilot_id=? AND trainer=? ORDER BY lesson_id`, pid, name)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			id, payload := str(r["lesson_id"]), parseObj(str(r["state_json"]))
			if truthy(payload["done"]) {
				done = append(done, id)
			}
			state[id] = payload
		}
	}
	return M{"trainer": name, "done": done, "state": state}, nil
}

func s2TrainerProgress(c *ctx) (any, error) {
	name, err := s2Trainer(c)
	if err != nil {
		return nil, err
	}
	return s2Progress(c, name)
}

// s2TrainerDone идемпотентен: повтор не меняет rev.
func s2TrainerDone(c *ctx) (any, error) {
	name, err := s2Trainer(c)
	if err != nil {
		return nil, err
	}
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	if err := s2SeedTrainer(c, name); err != nil {
		return nil, err
	}
	id := c.param("lesson_id")
	n, err := c.count(`SELECT COUNT(*) FROM content_lessons WHERE trainer=? AND lesson_id=?`, name, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, herr(404, "lesson not found")
	}
	err = s2Tx(c, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(c, `SELECT state_json FROM trainer_progress WHERE pilot_id=? AND trainer=? AND lesson_id=?`, p.ID, name, id).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(c, `INSERT INTO trainer_progress(pilot_id, trainer, lesson_id, state_json, rev, updated_at) VALUES(?,?,?,?,1,?)`,
				p.ID, name, id, `{"done": true}`, nowStamp())
			return err
		}
		if err != nil {
			return err
		}
		payload := parseObj(raw)
		if truthy(payload["done"]) {
			return nil
		}
		payload["done"] = true
		_, err = tx.ExecContext(c, `UPDATE trainer_progress SET state_json=?, rev=rev+1, updated_at=? WHERE pilot_id=? AND trainer=? AND lesson_id=?`,
			toJSON(payload), nowStamp(), p.ID, name, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s2Progress(c, name)
}
