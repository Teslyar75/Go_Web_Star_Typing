package api

import (
	"slices"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var (
	drillMu    sync.Mutex
	drillCards = map[string][]M{}
	drillOrder []string
)

func drillPick(code, level, name string, lesson int) ([]M, error) {
	ls, err := pathLessons(code, level)
	if err != nil {
		return nil, err
	}
	if lesson > len(ls) {
		return nil, herr(404, "lesson not found")
	}
	key := code + "/" + level + "/" + name + "/" + itoa(lesson)
	drillMu.Lock()
	defer drillMu.Unlock()
	if cs, ok := drillCards[key]; ok {
		return cs, nil
	}
	cs := mylingo.Pick(code, level, name, mylingo.WordsOf(ls, lesson))
	drillCards[key] = cs
	drillOrder = append(drillOrder, key)
	if len(drillOrder) > 24 {
		delete(drillCards, drillOrder[0])
		drillOrder = drillOrder[1:]
	}
	return cs, nil
}

func drillName(code, name string) error {
	if !slices.Contains(mylingo.DrillNames(code, 0), name) {
		return herr(404, "unknown drill")
	}
	return nil
}

func (c *ctx) drillRepeat(code string, slugs []string) error {
	if code == "en" {
		ws := make([]M, len(slugs))
		for i, s := range slugs {
			ws[i] = M{"slug": s, "word": s}
		}
		if err := c.epAttachIDs(ws); err != nil {
			return err
		}
		for _, w := range ws {
			id := int64(integer(w["id"]))
			if id == 0 {
				continue
			}
			card, err := c.enCard(id)
			if err != nil {
				return err
			}
			ease := num(card["ease"])
			if ease == 0 {
				ease = 2.5
			}
			card["ease"], card["interval"], card["reps"] = enSM2(ease, integer(card["interval"]), integer(card["reps"]), 1)
			card["due"] = today()
			if err := c.saveCard(card); err != nil {
				return err
			}
		}
		return nil
	}
	p, err := c.loadProgress(code)
	if err != nil {
		return err
	}
	for _, s := range slugs {
		card := p.card(s).next(1)
		card.Due = today()
		if err := p.updateCard(s, card); err != nil {
			return err
		}
	}
	return nil
}

func init() {
	const base = "/api/languages/{code}/drills"
	on("GET", base, func(c *ctx) (any, error) {
		lesson, err := c.qr("lesson", 0, 0, 1<<30)
		if err != nil {
			return nil, err
		}
		code := c.param("code")
		levels, level, err := pathLevelOf(code, c.q("level"))
		if err != nil {
			return nil, err
		}
		out, err := c.pathGate(code, level)
		if err != nil {
			return nil, err
		}
		recs, err := c.pathProgress()
		if err != nil {
			return nil, err
		}
		list := []M{}
		if truthy(out["unlocked"]) {
			for _, n := range mylingo.DrillNames(code, lesson) {
				cs, err := drillPick(code, level, n, lesson)
				if err != nil {
					return nil, err
				}
				list = append(list, M{"name": n, "stats": mylingo.Stats(cs, recs)})
			}
		}
		out["code"], out["level"], out["levels"], out["lesson"], out["drills"] = code, level, levels, lesson, list
		return out, nil
	})
	on("GET", base+"/{name}", func(c *ctx) (any, error) {
		code, name, level := c.param("code"), c.param("name"), c.q("level")
		if !c.r.URL.Query().Has("level") {
			return nil, herr(422, "level required")
		}
		lesson, err := c.qr("lesson", 0, 0, 1<<30)
		if err != nil {
			return nil, err
		}
		if err := drillName(code, name); err != nil {
			return nil, err
		}
		if err := c.pathOpen(code, level); err != nil {
			return nil, err
		}
		recs, err := c.pathProgress()
		if err != nil {
			return nil, err
		}
		cs, err := drillPick(code, level, name, lesson)
		if err != nil {
			return nil, err
		}
		cards := []M{}
		for _, x := range mylingo.Session(cs, recs, name) {
			cards = append(cards, mylingo.Public(code, name, x, obj(recs[str(x["key"])])))
		}
		opts := [][2]string{}
		if name == mylingo.Gender {
			opts = append(opts, mylingo.Options[code]...)
		}
		letters := ""
		if name == mylingo.Dictation {
			letters = mylingo.Letters[code]
		}
		return M{"level": level, "lesson": lesson, "cards": cards, "options": opts, "letters": letters}, nil
	})
	on("POST", base+"/{name}/answer", func(c *ctx) (any, error) {
		if _, err := c.me(); err != nil {
			return nil, err
		}
		var b struct {
			Level, ID    *string
			Mode         *string
			Text, Option string
			Words, Said  []string
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		mode := "full"
		if b.Mode != nil {
			mode = *b.Mode
		}
		if b.Level == nil || b.ID == nil || rlen(*b.Level) > 8 || rlen(*b.ID) > 200 || mode != "full" && mode != "gaps" ||
			rlen(b.Text) > 400 || len(b.Words) > 8 || rlen(b.Option) > 4 || len(b.Said) > 8 {
			return nil, herr(422, "invalid answer")
		}
		code, name, level := c.param("code"), c.param("name"), *b.Level
		if err := drillName(code, name); err != nil {
			return nil, err
		}
		if err := c.pathOpen(code, level); err != nil {
			return nil, err
		}
		cs, err := drillPick(code, level, name, 0)
		if err != nil {
			return nil, err
		}
		var card M
		for _, x := range cs {
			if str(x["id"]) == *b.ID {
				card = x
				break
			}
		}
		if card == nil {
			return nil, herr(404, "card not found")
		}
		var got M
		score := 0
		var missed []string
		switch {
		case name == mylingo.Gender:
			got = mylingo.Answer(code, card, b.Option)
			score = 100 * b2i(truthy(got["ok"]))
		case mylingo.IsChoice(name):
			got = mylingo.Choose(card, b.Option)
			score = 100 * b2i(truthy(got["ok"]))
		case name == mylingo.Shadow:
			said := make([]string, len(b.Said))
			for i, s := range b.Said {
				said[i] = cut(s, 400)
			}
			got = mylingo.Heard(str(card["text"]), said)
			score = integer(got["score"])
		default:
			var r mylingo.Checked
			if mode == "full" {
				r = mylingo.Check(str(card["text"]), b.Text)
			} else {
				ws := make([]string, len(b.Words))
				for i, w := range b.Words {
					ws[i] = cut(w, 80)
				}
				r = mylingo.CheckGaps(card, ws)
			}
			score = r.Score
			ls, err := pathLessons(code, level)
			if err != nil {
				return nil, err
			}
			missed = mylingo.MissedSlugs(card, r.Words, mylingo.WordsOf(ls, 0))
			got = M{"score": r.Score, "ok": r.OK, "marks": r.Marks, "words": r.Words, "missed": missed}
		}
		key := str(card["key"])
		recs, err := c.pathProgress()
		if err != nil {
			return nil, err
		}
		if err := c.savePathItem(key, mylingo.RecordDrill(obj(recs[key]), name, score, mylingo.NowMS())); err != nil {
			return nil, err
		}
		if _, err := c.log(store.StudyEvent{Section: name, Lang: code, Ref: key, Score: store.Int(score), OK: store.Bool(truthy(got["ok"])), Checked: name != mylingo.Shadow}); err != nil {
			return nil, err
		}
		if len(missed) > 0 {
			if err := c.drillRepeat(code, missed); err != nil {
				return nil, err
			}
		}
		return got, nil
	})
}
