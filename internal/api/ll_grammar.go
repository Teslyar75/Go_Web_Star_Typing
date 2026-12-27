package api

import (
	"slices"
	"sort"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", llBase+"/grammar/levels", llGrammarLevels)
	on("GET", llBase+"/grammar/lessons", func(c *ctx) (any, error) { return c.llGrammarList(c.param("code"), c.q("level")) })
	on("GET", llBase+"/grammar/lessons/{lesson_id}", func(c *ctx) (any, error) {
		out, err := c.llGrammarDetail(c.param("code"), c.param("lesson_id"))
		if err != nil {
			return nil, err
		}
		return out, nil
	})
	on("GET", llBase+"/grammar/tables", llGrammarTables)
	on("POST", llBase+"/grammar/check", llGrammarCheck)
}

func llGrammarLevels(c *ctx) (any, error) {
	g := content.GrammarOf(c.param("code"))
	if g == nil {
		return []M{}, nil
	}
	return llNonNil(g.Levels), nil
}

func llGrammarTables(c *ctx) (any, error) {
	g := content.GrammarOf(c.param("code"))
	out := []M{}
	if g == nil {
		return out, nil
	}
	level := strings.ToUpper(c.q("level"))
	for _, t := range g.Tables {
		if level == "" || str(t["level"]) == level {
			out = append(out, t)
		}
	}
	return out, nil
}

func llLessonRow(ls M, order int) M {
	sub := llGet(ls, "subtitle", "")
	module := sub
	if !truthy(sub) {
		module = strings.Join(strList(ls["topics"]), ", ")
	}
	return M{
		"id": llGet(ls, "id", ""), "n": orInt(ls["order"], order), "level": llGet(ls, "level", ""),
		"module": module, "title": llGet(ls, "title", ""), "en": "", "summary": sub,
		"theory_count": len(arr(ls["theory"])), "exercise_count": len(arr(ls["drills"])),
	}
}

// llGrammarList — список уроков грамматики с отметками пилота из c.
func (c *ctx) llGrammarList(code, level string) (any, error) {
	rows := []M{}
	if g := content.GrammarOf(code); g != nil {
		lv := strings.ToUpper(level)
		for _, ls := range g.Lessons {
			if lv != "" && str(ls["level"]) != lv {
				continue
			}
			row := llLessonRow(ls, len(rows)+1)
			if lv != "" {
				// Список одного уровня эталон строит по кратким карточкам.
				row["theory_count"] = 0
			}
			rows = append(rows, row)
		}
	}
	worked, err := c.workedKeys(code, "lesson")
	if err != nil {
		return nil, err
	}
	key := func(r M) string { return lessonKey(str(r["id"])) }
	rows = llNonNil(unworkedFirst(rows, key, worked))
	levels := []any{}
	for _, r := range rows {
		r["worked"] = worked[key(r)]
		levels = append(levels, r["level"])
	}
	return M{"total": len(rows), "levels": levels, "lessons": rows}, nil
}

func llLesson(g *content.Grammar, id string) M {
	if g == nil || id == "" {
		return nil
	}
	prefix, _, _ := strings.Cut(id, "-")
	prefix = strings.ToUpper(prefix)
	for _, ls := range g.Lessons {
		if str(ls["id"]) == id && str(ls["level"]) == prefix {
			return ls
		}
	}
	return nil
}

func llTable(g *content.Grammar, id string) M {
	for _, t := range g.Tables {
		if str(t["id"]) == id {
			return t
		}
	}
	return nil
}

func llAnswers(d M) []string {
	if s, ok := d["answer"].(string); ok {
		if s == "" {
			return []string{}
		}
		return []string{s}
	}
	return strList(d["answer"])
}

var llVariantPairs = map[string][][2]string{
	"de": {{"ä", "ae"}, {"ö", "oe"}, {"ü", "ue"}},
	"es": {{"á", "a"}, {"é", "e"}, {"í", "i"}, {"ó", "o"}, {"ú", "u"}, {"ñ", "n"}},
	"fr": {{"à", "a"}, {"é", "e"}, {"è", "e"}, {"ê", "e"}, {"ç", "c"}, {"ù", "u"}},
	"it": {{"à", "a"}, {"è", "e"}, {"é", "e"}, {"ì", "i"}, {"ò", "o"}, {"ù", "u"}},
}

func llVariants(value, code string) []string {
	set := map[string]bool{value: true}
	for _, pr := range llVariantPairs[code] {
		items := make([]string, 0, len(set))
		for s := range set {
			items = append(items, s)
		}
		for _, s := range items {
			set[strings.ReplaceAll(s, pr[0], pr[1])] = true
			set[strings.ReplaceAll(s, pr[1], pr[0])] = true
		}
	}
	set[speech.FoldKey(value)] = true
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// llAccepted — эталоны: кнопки сверяются точно, ввод допускает варианты написания.
func llAccepted(code string, answers []string, typ string) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, a := range answers {
		if a = strings.TrimSpace(a); a != "" {
			add(a)
		}
	}
	base := slices.Clone(out)
	switch typ {
	case "fill", "transform":
		for _, a := range base {
			for _, v := range llVariants(a, code) {
				add(v)
			}
		}
	case "reorder":
		for _, a := range base {
			add(strings.TrimRight(a, ".!?"))
		}
	}
	return out
}

var llEngineNorm = map[string]*strings.Replacer{
	"de": strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss"),
	"es": strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n"),
	"fr": strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "ä", "a",
		"ô", "o", "ö", "o", "î", "i", "ï", "i", "ù", "u", "û", "u", "ü", "u", "ç", "c"),
	"it": strings.NewReplacer("à", "a", "è", "e", "é", "e", "ì", "i", "ò", "o", "ù", "u"),
}

type llVerdict struct {
	correct  bool
	feedback string
	answer   any
}

// llValidate — мягкая проверка движка плагина.
func llValidate(code string, expected []string, answer, why string) llVerdict {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		if r := llEngineNorm[code]; r != nil {
			s = r.Replace(s)
		}
		return strings.TrimRight(s, ".")
	}
	got := norm(answer)
	v := llVerdict{}
	for _, e := range expected {
		if norm(e) == got {
			v.correct = true
			break
		}
	}
	if !v.correct {
		v.feedback = why
	}
	if len(expected) > 0 {
		v.answer = expected[0]
	}
	return v
}

// llGrammarDetail — урок грамматики с теорией, упражнениями и отметками пилота из c.
func (c *ctx) llGrammarDetail(code, lessonID string) (M, error) {
	g := content.GrammarOf(code)
	ls := llLesson(g, lessonID)
	if ls == nil {
		return nil, herr(404, "lesson not found")
	}
	bridge := obj(g.Bridges[lessonID])
	worked, err := c.workedKeys(code, "")
	if err != nil {
		return nil, err
	}
	theory, examples := []M{}, []M{}
	for _, raw := range arr(ls["theory"]) {
		bl := obj(raw)
		switch str(bl["kind"]) {
		case "text":
			theory = append(theory, M{"p": llGet(bl, "text", "")})
		case "rule":
			theory = append(theory, M{"h": llGet(bl, "title", ""), "p": llGet(bl, "text", "")})
		case "table":
			if t := llTable(g, str(bl["ref"])); t != nil {
				theory = append(theory, M{"h": llGet(t, "title", ""),
					"table": M{"head": llGet(t, "columns", []any{}), "rows": llGet(t, "rows", []any{})}})
			}
		case "example":
			examples = append(examples, M{"en": orS(bl["de"], bl["text"]), "ru": orS(bl["ru"], bl["translation"])})
		}
	}
	drills := []M{}
	for _, raw := range arr(ls["drills"]) {
		d := obj(raw)
		typ := getS(d, "type", "fill")
		drills = append(drills, M{
			"id": llGet(d, "id", ""), "type": typ, "q": llGet(d, "prompt", ""),
			"options": llNonNil(slices.Clone(arr(d["options"]))),
			"a":       llAccepted(code, llAnswers(d), typ), "why": llGet(d, "why", ""),
			"worked": worked[exerciseKey(lessonID, str(d["id"]))],
		})
	}
	canDo := llNonNil(slices.Clone(arr(bridge["can_do"])))
	if s, ok := bridge["can_do"].(string); ok {
		canDo = []any{s}
	}
	traps := []M{}
	if trap := bridge["trap"]; truthy(trap) {
		traps = append(traps, M{"bad": "", "good": "", "why": trap})
	}
	out := llLessonRow(ls, integer(ls["order"]))
	return llMerge(out, M{
		"worked": worked[lessonKey(lessonID)], "can_do": canDo, "bridge": llGet(bridge, "bridge", ""),
		"traps": traps, "theory": theory, "examples": examples, "exercises": drills,
	}), nil
}

func llGrammarCheck(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	lessonID := b.str("lesson_id", "", true)
	drillID := b.str("drill_id", "", true)
	answer := strings.TrimSpace(b.str("answer", "", true))
	if b.err != nil {
		return nil, b.err
	}
	code := c.param("code")
	ls := llLesson(content.GrammarOf(code), lessonID)
	if ls == nil {
		return nil, herr(404, "lesson not found")
	}
	var drill M
	ids := []string{}
	for _, raw := range arr(ls["drills"]) {
		d := obj(raw)
		id := str(d["id"])
		if id != "" {
			ids = append(ids, id)
		}
		if s, ok := d["id"].(string); ok && s == drillID && drill == nil {
			drill = d
		}
	}
	if drill == nil {
		return nil, herr(404, "drill not found")
	}
	expected := llAnswers(drill)
	why := str(drill["why"])
	verdict := llValidate(code, expected, answer, why)
	correct := slices.Contains(llAccepted(code, expected, getS(drill, "type", "fill")), answer)
	if c.pid() != 0 {
		if _, err := c.log(store.StudyEvent{Section: "grammar", Lang: code, Ref: lessonID + ":" + drillID,
			OK: store.Bool(correct), Checked: true}); err != nil {
			return nil, err
		}
		if correct {
			if _, err := c.markWorked(code, "exercise", exerciseKey(lessonID, drillID), 1, 1, 0); err != nil {
				return nil, err
			}
			if _, err := c.finishLesson(code, lessonID, ids); err != nil {
				return nil, err
			}
		}
	}
	feedback, score := "", 1.0
	if !correct {
		feedback, score = orS(why, verdict.feedback), 0.0
	}
	return M{"correct": correct, "score": score, "feedback": feedback,
		"correct_answer": verdict.answer, "answers": expected}, nil
}
