package api

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var (
	pathMu    sync.Mutex
	pathBuilt = map[string][]mylingo.Lesson{}
	pathOrder []string
)

func pathLevels(code string) ([]string, error) {
	if code == "en" {
		var out []string
		for _, l := range mylingo.Levels {
			if len(epCefrWords(l)) > 0 {
				out = append(out, l)
			}
		}
		return out, nil
	}
	l := content.Lang(code)
	if l == nil {
		return nil, herr(404, "unknown learning language")
	}
	return l.CEFRLevels, nil
}

func pathLevelOf(code, want string) ([]string, string, error) {
	levels, err := pathLevels(code)
	if err != nil {
		return nil, "", err
	}
	if len(levels) == 0 {
		return nil, "", herr(404, "no levels")
	}
	if !slices.Contains(levels, want) {
		want = levels[0]
	}
	return levels, want, nil
}

func pathWords(code, level string) []*mylingo.Item {
	d := content.Dict(code)
	var ws []*content.Word
	for _, s := range d.ByCEFR(level) {
		if w := d.Word(s); w != nil {
			ws = append(ws, w)
		}
	}
	sort.SliceStable(ws, func(i, j int) bool {
		a, b := orInt(ws[i].Rank, 1e9), orInt(ws[j].Rank, 1e9)
		if a != b {
			return a < b
		}
		return strings.ToLower(ws[i].Lemma) < strings.ToLower(ws[j].Lemma)
	})
	out := []*mylingo.Item{}
	for _, w := range ws {
		seen := map[string]bool{}
		ex := []M{}
		for _, e := range w.Ex {
			t := strings.ToLower(strings.TrimSpace(e[0]))
			if t != "" && !seen[t] && len(ex) < 5 {
				seen[t] = true
				ex = append(ex, M{"en": e[0], "ru": e[1]})
			}
		}
		if w.Lemma == "" || len(ex) == 0 {
			continue
		}
		tr := w.Tr["ru"]
		if len(tr) == 0 {
			tr = w.Tr["en"]
		}
		var gloss []string
		for _, t := range tr {
			if t != "" && len(gloss) < 3 {
				gloss = append(gloss, t)
			}
		}
		out = append(out, mylingo.WordItem(code, M{"slug": w.Slug, "word": w.Lemma, "pos": w.Pos, "freq_rank": w.Rank,
			"ru": strings.Join(gloss, "; "), "sentences": ex}, wordID(w.Slug)))
	}
	return out
}

func pathBuild(code, level string) []mylingo.Lesson {
	if code == "en" {
		src := epCefrWords(level)
		words := make([]*mylingo.Item, len(src))
		for i, w := range src {
			r := w.rec()
			r["freq_rank"] = w.FreqRank
			words[i] = mylingo.WordItem("en", r, 0)
		}
		var verbs []M
		for _, v := range epAllVerbs() {
			verbs = append(verbs, v.summary())
		}
		return mylingo.BuildLevel("en", level, words, epGrammarIndex(""), verbs, epPhrasalVerbs(), epWF().Entries)
	}
	var grammar []M
	if g := content.GrammarOf(code); g != nil {
		for i, ls := range g.Lessons {
			grammar = append(grammar, llLessonRow(ls, i+1))
		}
	}
	return mylingo.BuildLevel(code, level, pathWords(code, level), grammar, nil, nil, nil)
}

// pathLessons — собранные уроки уровня (только чтение).
func pathLessons(code, level string) ([]mylingo.Lesson, error) {
	levels, err := pathLevels(code)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(levels, level) {
		return nil, herr(404, "unknown level")
	}
	key := code + "/" + level
	pathMu.Lock()
	defer pathMu.Unlock()
	if l, ok := pathBuilt[key]; ok {
		return l, nil
	}
	l := pathBuild(code, level)
	if len(l) > 0 {
		pathBuilt[key] = l
		pathOrder = append(pathOrder, key)
		if len(pathOrder) > 8 {
			delete(pathBuilt, pathOrder[0])
			pathOrder = pathOrder[1:]
		}
	}
	return l, nil
}

type pathPilot struct {
	progress    M
	done, known map[string]bool
	ids         map[string]int
	marks       map[string]string
	view        *mylingo.View
}

func (c *ctx) pathPilot(code string, lessons []mylingo.Lesson) (*pathPilot, error) {
	p := &pathPilot{known: map[string]bool{}, ids: map[string]int{}, marks: map[string]string{}}
	var err error
	if p.progress, err = c.pathProgress(); err != nil {
		return nil, err
	}
	if p.done, err = c.workedKeys(code, "lesson"); err != nil {
		return nil, err
	}
	if code != "en" {
		ks, err := c.knownSlugs(code)
		if err != nil {
			return nil, err
		}
		for s := range ks {
			p.known["word:"+s] = true
		}
	} else if c.pid() != 0 {
		var words []M
		for _, l := range lessons {
			for _, b := range l.Blocks {
				if b.Kind == "words" {
					for _, it := range b.Items {
						words = append(words, M{"slug": it.Slug, "word": it.Label})
					}
				}
			}
		}
		if err := c.epAttachIDs(words); err != nil {
			return nil, err
		}
		for _, w := range words {
			if id := integer(w["id"]); id != 0 {
				p.ids[str(w["slug"])] = id
			}
		}
		if p.marks, err = c.epVerbMarks(); err != nil {
			return nil, err
		}
		ks, err := c.epKnownSlugs()
		if err != nil {
			return nil, err
		}
		for s := range ks {
			p.known["word:"+s] = true
		}
		ph, err := c.epPhrasalKnown()
		if err != nil {
			return nil, err
		}
		for s := range ph {
			p.known["phrasal:"+s] = true
		}
		st, err := c.enSettings()
		if err != nil {
			return nil, err
		}
		if wf, ok := st["wf_known"].([]any); ok {
			for _, x := range wf {
				p.known["formation:"+str(x)] = true
			}
		}
		vs, err := c.workedKeys("en", "verb")
		if err != nil {
			return nil, err
		}
		for k := range vs {
			p.known[k] = true
		}
	}
	p.view = &mylingo.View{Rec: p.rec, Known: p.isKnown, Mark: func(it *mylingo.Item) string { return p.marks[it.SourceID] }, Now: mylingo.NowMS()}
	return p, nil
}

func (p *pathPilot) key(it *mylingo.Item) string {
	if it.Kind == "word" {
		if id := p.ids[it.Slug]; id != 0 {
			return "w:" + itoa(id)
		}
	}
	return it.Key
}

func (p *pathPilot) rec(it *mylingo.Item) M {
	k := p.key(it)
	a := obj(p.progress[k])
	if k == it.Key {
		return a
	}
	b := obj(p.progress[it.Key])
	switch {
	case len(a) > 0 && len(b) > 0:
		return mylingo.MergeItem(a, b)
	case len(a) > 0:
		return a
	}
	return b
}

func (p *pathPilot) isKnown(it *mylingo.Item) bool {
	switch it.Kind {
	case "word":
		return p.known["word:"+it.Slug] || p.known["word:"+strings.ToLower(it.Slug)]
	case "grammar":
		return p.done[lessonKey(it.SourceID)]
	case "verb":
		return p.known[verbKey(it.SourceID)]
	}
	return p.known[it.Kind+":"+it.SourceID]
}

func pathTopic(l mylingo.Lesson) M {
	return M{"id": l.ID, "index": l.Index, "topic": M{"ru": l.Topic}, "part": l.Part, "style": l.Style}
}

func (p *pathPilot) brief(it *mylingo.Item) M {
	out := M{"key": it.Key, "kind": it.Kind, "info": p.view.Item(it)}
	for k, v := range map[string]string{"label": it.Label, "num": it.Num, "ipa": it.IPA, "ru": it.RU, "detail": it.Detail,
		"affix": it.Affix, "tag": it.Tag, "level": it.Level, "v2": it.V2, "v3": it.V3} {
		if v != "" {
			out[k] = v
		}
	}
	if it.Irregular {
		out["irregular"] = true
	}
	return out
}

func (c *ctx) pathGate(code, level string) (M, error) {
	if code != "en" {
		return M{"unlocked": true}, nil
	}
	rows, err := c.epCefrLevelInfo(level, c.isDev())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if str(r["id"]) == level {
			out := M{"unlocked": truthy(r["unlocked"])}
			if h := str(r["hint"]); h != "" {
				out["hint"] = M{"ru": h}
			}
			return out, nil
		}
	}
	return M{"unlocked": true}, nil
}

func (c *ctx) pathOpen(code, level string) error {
	g, err := c.pathGate(code, level)
	if err != nil {
		return err
	}
	if !truthy(g["unlocked"]) {
		return herr(403, M{"code": "level_locked"})
	}
	return nil
}

func (c *ctx) pathFind() (string, string, []mylingo.Lesson, mylingo.Lesson, error) {
	code, level := c.param("code"), c.param("level")
	n, err := c.paramInt("n")
	if err != nil {
		return code, level, nil, mylingo.Lesson{}, err
	}
	if err := c.pathOpen(code, level); err != nil {
		return code, level, nil, mylingo.Lesson{}, err
	}
	ls, err := pathLessons(code, level)
	if err != nil {
		return code, level, nil, mylingo.Lesson{}, err
	}
	if n < 1 || n > int64(len(ls)) {
		return code, level, nil, mylingo.Lesson{}, herr(404, "lesson not found")
	}
	return code, level, ls, ls[n-1], nil
}

func pathItem(l mylingo.Lesson, key string) (*mylingo.Item, error) {
	for _, b := range l.Blocks {
		for _, it := range b.Items {
			if it.Key == key {
				return it, nil
			}
		}
	}
	return nil, herr(404, "card not found")
}

func pathOr(v any) any {
	if truthy(v) {
		return v
	}
	return ""
}

func (c *ctx) pathCard(code string, it *mylingo.Item, p *pathPilot) (M, error) {
	rec := p.rec(it)
	out := p.brief(it)
	steps, theory := []M{}, []M{}
	switch it.Kind {
	case "verb":
		v := epFindVerb(it.SourceID)
		if v == nil {
			v = &epVerb{Lemma: it.SourceID}
		}
		tables := map[string]map[string]map[string]string{}
		for _, m := range epModes {
			tables[m] = epConjTable(it.SourceID, m, it.V2, it.V3)
		}
		for _, t := range epVerbTenses(v) {
			ex := obj(t["example"])
			forms := [][]string{}
			for _, m := range epModes {
				forms = append(forms, []string{m, strings.Join(epConjUnique(tables[m][str(t["key"])]), " · ")})
			}
			steps = append(steps, M{"tense": t["tense"], "tense_ru": t["tense_ru"], "form": t["en"], "ru": ex["ru"],
				"en": orS(ex["en"], t["en"]), "forms": forms})
		}
		out["forms"] = []string{it.Label, it.V2, it.V3, v.Ing}
	case "grammar":
		var data M
		var err error
		if code == "en" {
			data, err = epGrammarLesson(it.SourceID, it.Source)
		} else {
			anon := &ctx{Context: c.Context, a: c.a, w: c.w, r: c.r, params: c.params, loaded: true}
			data, err = anon.llGrammarDetail(code, it.SourceID)
		}
		if err != nil {
			return nil, err
		}
		for _, x := range arr(data["examples"]) {
			if e := obj(x); truthy(e["en"]) {
				steps = append(steps, M{"en": e["en"], "ru": pathOr(e["ru"])})
			}
		}
		for _, x := range arr(data["theory"]) {
			t := obj(x)
			if len(theory) < 4 && (truthy(t["p"]) || truthy(t["formula"])) {
				theory = append(theory, M{"h": pathOr(t["h"]), "p": pathOr(t["p"]), "formula": pathOr(t["formula"])})
			}
		}
	default:
		for _, e := range it.Examples {
			steps = append(steps, M{"en": e.EN, "ru": e.RU})
		}
	}
	now := mylingo.NowMS()
	for i, s := range steps {
		s["info"] = mylingo.ExampleStatus(rec, i, now)
	}
	out["say"], out["steps"], out["theory"] = orS(it.Say, it.Label), steps, theory
	return out, nil
}

func init() {
	const base = "/api/languages/{code}/path"
	on("GET", base, func(c *ctx) (any, error) {
		code := c.param("code")
		levels, level, err := pathLevelOf(code, c.q("level"))
		if err != nil {
			return nil, err
		}
		out, err := c.pathGate(code, level)
		if err != nil {
			return nil, err
		}
		out["code"], out["level"], out["levels"] = code, level, levels
		if !truthy(out["unlocked"]) {
			out["lessons"], out["next"], out["info"] = []M{}, -1, mylingo.Aggregate(nil)
			return out, nil
		}
		ls, err := pathLessons(code, level)
		if err != nil {
			return nil, err
		}
		p, err := c.pathPilot(code, ls)
		if err != nil {
			return nil, err
		}
		rows := []M{}
		infos := make([]mylingo.Info, len(ls))
		for i, l := range ls {
			r := pathTopic(l)
			counts := [][]any{}
			for _, b := range l.Blocks {
				counts = append(counts, []any{b.Kind, len(b.Items)})
			}
			infos[i] = p.view.Lesson(l)
			r["counts"], r["info"] = counts, infos[i]
			rows = append(rows, r)
		}
		info := mylingo.Aggregate(infos)
		if info.Total > 0 && info.Done == info.Total {
			if err := c.achGrant(code + ":level_" + strings.ToLower(level)); err != nil {
				return nil, err
			}
		}
		out["lessons"], out["info"], out["next"] = rows, info, mylingo.NextOf(infos)
		return out, nil
	})
	on("GET", base+"/{level}/{n}", func(c *ctx) (any, error) {
		code, level, ls, l, err := c.pathFind()
		if err != nil {
			return nil, err
		}
		p, err := c.pathPilot(code, []mylingo.Lesson{l})
		if err != nil {
			return nil, err
		}
		blocks := []M{}
		infos := []mylingo.Info{}
		for _, b := range l.Blocks {
			items := []M{}
			kids := []mylingo.Info{}
			for _, it := range b.Items {
				items = append(items, p.brief(it))
				kids = append(kids, p.view.Item(it))
			}
			bi := p.view.Block(b)
			infos = append(infos, bi)
			blocks = append(blocks, M{"kind": b.Kind, "info": bi, "items": items, "next": mylingo.NextOf(kids)})
		}
		out := pathTopic(l)
		out["level"], out["total"], out["blocks"], out["info"], out["next"] = level, len(ls), blocks, p.view.Lesson(l), mylingo.NextOf(infos)
		return out, nil
	})
	on("GET", base+"/{level}/{n}/card", func(c *ctx) (any, error) {
		key := c.q("key")
		if !c.r.URL.Query().Has("key") || rlen(key) > 200 {
			return nil, herr(422, "invalid key")
		}
		code, _, _, l, err := c.pathFind()
		if err != nil {
			return nil, err
		}
		it, err := pathItem(l, key)
		if err != nil {
			return nil, err
		}
		p, err := c.pathPilot(code, []mylingo.Lesson{l})
		if err != nil {
			return nil, err
		}
		return c.pathCard(code, it, p)
	})
	on("POST", base+"/{level}/{n}/result", func(c *ctx) (any, error) {
		if _, err := c.me(); err != nil {
			return nil, err
		}
		var b struct {
			Key   *string `json:"key"`
			Step  *int    `json:"step"`
			Score *int    `json:"score"`
			Mark  *string `json:"mark"`
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if b.Key == nil || rlen(*b.Key) > 200 || b.Step != nil && (*b.Step < 0 || *b.Step > 60) ||
			b.Score != nil && (*b.Score < 0 || *b.Score > 100) || b.Mark != nil && *b.Mark != "known" && *b.Mark != "review" {
			return nil, herr(422, "invalid result")
		}
		if (b.Score == nil) == (b.Mark == nil) {
			return nil, herr(422, "score or mark")
		}
		code, _, _, l, err := c.pathFind()
		if err != nil {
			return nil, err
		}
		it, err := pathItem(l, *b.Key)
		if err != nil {
			return nil, err
		}
		one := []mylingo.Lesson{l}
		p, err := c.pathPilot(code, one)
		if err != nil {
			return nil, err
		}
		rec, now := p.rec(it), mylingo.NowMS()
		switch {
		case b.Score != nil && b.Step == nil:
			rec = mylingo.RecordWord(rec, *b.Score, now)
		case b.Score != nil:
			rec = mylingo.RecordExample(rec, *b.Step, *b.Score, now)
		case b.Step != nil:
			rec = mylingo.SetManual(rec, *b.Step, *b.Mark, now)
		default:
			rec = mylingo.SetKnown(rec, *b.Mark == "known", now)
		}
		key := p.key(it)
		if err := c.savePathItem(key, rec); err != nil {
			return nil, err
		}
		if b.Score != nil && (it.Kind != "verb" || b.Step == nil) {
			if _, err := c.log(store.StudyEvent{Section: "path", Lang: code, Ref: key, Score: b.Score, OK: store.Bool(*b.Score >= mylingo.PassScore)}); err != nil {
				return nil, err
			}
		}
		if it.Kind == "verb" {
			if b.Score != nil && b.Step != nil && *b.Step < len(epTenses) {
				_, err = c.epSaveScore(it.SourceID, epTenses[*b.Step][0], *b.Score)
			} else if b.Mark != nil && b.Step == nil {
				m := "unknown"
				if *b.Mark == "known" {
					m = "known"
				}
				err = c.epPlaceVerb(strings.ToLower(it.SourceID), m)
			}
			if err != nil {
				return nil, err
			}
		}
		if p, err = c.pathPilot(code, one); err != nil {
			return nil, err
		}
		return c.pathCard(code, it, p)
	})
}
