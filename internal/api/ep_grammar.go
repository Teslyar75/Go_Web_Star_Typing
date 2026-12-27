package api

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", "/api/english/grammar/index", epGrammarIndexRoute)
	on("GET", "/api/english/grammar/lessons/{unit_id}", epGrammarLessonRoute)
	on("POST", "/api/english/grammar/check", epGrammarCheck)
}

var epSources = []string{"murphy", "advanced"}

type epGrammarBook struct {
	Index   []M                        `json:"index"`
	Modules []M                        `json:"modules"`
	Lessons map[string]json.RawMessage `json:"lessons"`
}

func epGrammar() map[string]*epGrammarBook {
	return content.Cached[map[string]*epGrammarBook]("ep_grammar")
}

var (
	epMurphyID = regexp.MustCompile(`^u\d{3}$`)
	epAdvID    = regexp.MustCompile(`^adv\d{3}$`)
	epToken    = regexp.MustCompile(`[a-zA-Z']+`)
	epPunct    = regexp.MustCompile(` ([,.!?;:])`)
)

func epSourceOf(uid string) string {
	if epAdvID.MatchString(epLower(uid)) {
		return "advanced"
	}
	return "murphy"
}

func epIsSource(s string) bool { return s == "murphy" || s == "advanced" }

// epGrammarIndex — grammar_data.index; пустой source — оба каталога (только чтение).
func epGrammarIndex(source string) []M {
	if source == "" {
		return append(append([]M{}, epGrammar()["murphy"].Index...), epGrammar()["advanced"].Index...)
	}
	return epGrammar()[source].Index
}

// epGrammarLesson — копия урока; ошибка 400 при неверном id, 404 если урока нет.
func epGrammarLesson(uid, source string) (M, error) {
	uid = epLower(uid)
	src := epSourceOf(uid)
	if source != "" {
		src = epLower(source)
	}
	re := epMurphyID
	if src == "advanced" {
		re = epAdvID
	}
	if !epIsSource(src) || !re.MatchString(uid) {
		return nil, herr(400, "unit_id")
	}
	raw, ok := epGrammar()[src].Lessons[uid]
	if !ok {
		return nil, herr(404, "lesson not found")
	}
	var m M
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func epGrammarLevels(rows []M) []string {
	set := map[string]bool{}
	for _, r := range rows {
		if l := str(r["level"]); l != "" {
			set[l] = true
		}
	}
	out := epSorted(set)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func epGrammarIndexRoute(c *ctx) (any, error) {
	g := epGrammar()
	var rows, mods []M
	if c.epQHas("source") {
		src := epLower(c.q("source"))
		if !epIsSource(src) {
			return nil, herr(400, "source")
		}
		rows, mods = g[src].Index, append([]M{}, g[src].Modules...)
	} else {
		rows = epGrammarIndex("")
		mods = append(append([]M{}, g["murphy"].Modules...), g["advanced"].Modules...)
	}
	sources := []M{}
	for _, s := range epSources {
		sources = append(sources, M{"id": s, "total": len(g[s].Index), "levels": epGrammarLevels(g[s].Index)})
	}
	return M{"total": len(rows), "levels": epGrammarLevels(rows), "sources": sources, "modules": mods, "lessons": rows}, nil
}

var epSeedBySlug = sync.OnceValue(func() map[string]*enSeed {
	rows := seedRows()
	out := make(map[string]*enSeed, len(rows))
	for i := range rows {
		r := &rows[i]
		w := strings.TrimSpace(r.Word)
		if w == "" || r.Rank == 0 {
			continue
		}
		if slug := epLower(orS(r.Slug, w)); slug != "" {
			out[slug] = r
		}
	}
	return out
})

func epGrammarVocab(lesson M) []M {
	vocab := epSeedBySlug()
	seen := map[string]bool{}
	out := []M{}
	add := func(text string) {
		for _, tok := range epToken.FindAllString(text, -1) {
			form := strings.ToLower(tok)
			if seen[form] {
				continue
			}
			seen[form] = true
			r := vocab[form]
			if r == nil || r.Tr == "" {
				continue
			}
			var m struct{ IPA, Respelling string }
			_ = json.Unmarshal([]byte(r.Meta), &m)
			w := strings.TrimSpace(r.Word)
			var ipa, resp any
			if m.IPA != "" {
				ipa = m.IPA
			}
			if m.Respelling != "" {
				resp = m.Respelling
			}
			out = append(out, M{"lemma": w, "translation": r.Tr, "pronunciation": orS(m.IPA, m.Respelling, "—"),
				"word": w, "ru": r.Tr, "ipa": ipa, "respelling": resp})
		}
	}
	for _, e := range arr(lesson["examples"]) {
		add(epOr(obj(e)["en"]))
	}
	for _, e := range arr(lesson["exercises"]) {
		ex := obj(e)
		add(epOr(ex["q"]))
		for _, o := range arr(ex["options"]) {
			add(epPyStr(o))
		}
		if a, ok := ex["a"].([]any); ok {
			for _, x := range a {
				add(epPyStr(x))
			}
		} else {
			add(epOr(ex["a"]))
		}
	}
	for _, t := range arr(lesson["traps"]) {
		add(epOr(obj(t)["good"]))
	}
	return out
}

func epDrillID(ex M, i int) string { return orS(epOr(ex["id"]), "e"+itoa(i+1)) }

func epGrammarLessonRoute(c *ctx) (any, error) {
	src := c.q("source")
	if c.epQHas("source") && !epIsSource(epLower(src)) {
		return nil, herr(400, "source")
	}
	data, err := epGrammarLesson(c.param("unit_id"), src)
	if err != nil {
		return nil, err
	}
	data["vocabulary"] = epGrammarVocab(data)
	lid := strings.ToLower(str(data["id"]))
	worked, err := c.workedKeys("en", "")
	if err != nil {
		return nil, err
	}
	for i, e := range arr(data["exercises"]) {
		ex := obj(e)
		id := epDrillID(ex, i)
		ex["id"] = id
		ex["worked"] = worked[exerciseKey(lid, id)]
	}
	data["worked"] = worked[lessonKey(lid)]
	return data, nil
}

var epApos = strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'", "`", "'")

func epNormalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(epApos.Replace(s)))
	s = strings.Join(strings.Fields(s), " ")
	s = epPunct.ReplaceAllString(s, "$1")
	return strings.TrimRight(s, " .!?")
}

func epAnswerOK(given string, variants []string) bool {
	g := epNormalize(given)
	if g == "" {
		return false
	}
	for _, v := range variants {
		if g == epNormalize(v) {
			return true
		}
	}
	return false
}

func epLessonAnswers(ex M) []string {
	if ex["type"] == "choice" {
		opts, ok := ex["options"].([]any)
		if !ok {
			return []string{}
		}
		a, has := ex["a"]
		if !has {
			a = 0
		}
		n, valid := epInt(a)
		if !valid {
			return []string{}
		}
		if n < 0 {
			n += len(opts)
		}
		if n < 0 || n >= len(opts) {
			return []string{}
		}
		return []string{epPyStr(opts[n])}
	}
	if s, ok := ex["a"].(string); ok {
		return []string{s}
	}
	out := []string{}
	for _, x := range arr(ex["a"]) {
		out = append(out, epPyStr(x))
	}
	return out
}

func epAnswerVerdict(ex M, given string, allowIndex bool) (bool, []string) {
	answers := epLessonAnswers(ex)
	check := answers
	if allowIndex && ex["type"] == "choice" {
		switch raw := ex["a"].(type) {
		case float64:
			if raw == float64(int(raw)) {
				check = append(append([]string{}, answers...), itoa(int(raw)))
			}
		case string:
			if epDigits(raw) {
				n, _ := strconv.Atoi(raw)
				check = append(append([]string{}, answers...), itoa(n))
			}
		}
	}
	return epAnswerOK(given, check), answers
}

func epGrammarCheck(c *ctx) (any, error) {
	b, err := c.epBody()
	if err != nil {
		return nil, err
	}
	lessonID, drillID, answer := b.s("lesson_id", "", true, 0, 0), b.s("drill_id", "", true, 0, 0), b.s("answer", "", true, 0, 0)
	source := b.optS("source", 0)
	if b.err != nil {
		return nil, b.err
	}
	src := epSourceOf(lessonID)
	if source != nil && *source != "" {
		src = epLower(*source)
	}
	if !epIsSource(src) {
		return nil, herr(400, "source")
	}
	data, err := epGrammarLesson(lessonID, src)
	if err != nil {
		if he, ok := err.(*httpErr); ok && he.code == 400 {
			return nil, herr(400, "lesson not found")
		}
		return nil, err
	}
	exercises := arr(data["exercises"])
	var ex M
	ids := make([]string, len(exercises))
	for i, e := range exercises {
		m := obj(e)
		ids[i] = epDrillID(m, i)
		if ex == nil && ids[i] == drillID {
			ex = m
		}
	}
	if ex == nil {
		return nil, herr(404, "drill not found")
	}
	correct, answers := epAnswerVerdict(ex, answer, src == "murphy")
	lid, did := strings.ToLower(str(data["id"])), strings.ToLower(drillID)
	if c.pid() != 0 {
		if _, err := c.log(store.StudyEvent{Section: "grammar", Lang: "en", Ref: lid + ":" + did, OK: store.Bool(correct), Checked: true}); err != nil {
			return nil, err
		}
		if correct {
			if _, err := c.markWorked("en", "exercise", exerciseKey(lid, did), 1, 1, 0); err != nil {
				return nil, err
			}
			if _, err := c.finishLesson("en", lid, ids); err != nil {
				return nil, err
			}
		}
	}
	feedback, first := "", ""
	if !correct {
		feedback = epOr(ex["why"])
	}
	if len(answers) > 0 {
		first = answers[0]
	}
	return M{"correct": correct, "score": float64(b2i(correct)), "feedback": feedback, "correct_answer": first, "answers": answers}, nil
}
