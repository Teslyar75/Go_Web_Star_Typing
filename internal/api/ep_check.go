package api

import (
	"math"
	"sort"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

const epPass = 80

func epPracticeLang(l string) bool {
	switch l {
	case "en", "de", "es", "fr", "it":
		return true
	}
	return false
}

var epCheckApos = strings.NewReplacer("’", "'", "`", "'")

func epCheckNorm(s string) string {
	s = epFold(epCheckApos.Replace(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r != '\'' && !epWordRune(r) }), " ")
}

// epRatio — difflib.SequenceMatcher(None, a, b).ratio().
func epRatio(as, bs string) float64 {
	a, b := []rune(as), []rune(bs)
	if len(a)+len(b) == 0 {
		return 1
	}
	b2j := map[rune][]int{}
	for j, r := range b {
		b2j[r] = append(b2j[r], j)
	}
	if len(b) >= 200 {
		limit := len(b)/100 + 1
		for r, js := range b2j {
			if len(js) > limit {
				delete(b2j, r)
			}
		}
	}
	longest := func(alo, ahi, blo, bhi int) (int, int, int) {
		bi, bj, size := alo, blo, 0
		prev := map[int]int{}
		for i := alo; i < ahi; i++ {
			next := map[int]int{}
			for _, j := range b2j[a[i]] {
				if j < blo {
					continue
				}
				if j >= bhi {
					break
				}
				k := prev[j-1] + 1
				next[j] = k
				if k > size {
					bi, bj, size = i-k+1, j-k+1, k
				}
			}
			prev = next
		}
		for bi > alo && bj > blo && a[bi-1] == b[bj-1] {
			bi, bj, size = bi-1, bj-1, size+1
		}
		for bi+size < ahi && bj+size < bhi && a[bi+size] == b[bj+size] {
			size++
		}
		return bi, bj, size
	}
	matches := 0
	queue := [][4]int{{0, len(a), 0, len(b)}}
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		i, j, k := longest(q[0], q[1], q[2], q[3])
		if k == 0 {
			continue
		}
		matches += k
		if q[0] < i && q[2] < j {
			queue = append(queue, [4]int{q[0], i, q[2], j})
		}
		if i+k < q[1] && j+k < q[3] {
			queue = append(queue, [4]int{i + k, q[1], j + k, q[3]})
		}
	}
	return 2 * float64(matches) / float64(len(a)+len(b))
}

func epRound(v float64) int { return int(math.RoundToEven(v)) }

func epSame(given string, wanted []string) int {
	got := epCheckNorm(given)
	best := 0
	for _, w := range wanted {
		want := epCheckNorm(w)
		if want != "" && got == want {
			return 100
		}
		lg, lw := rlen(got), rlen(want)
		if lg+lw > 0 && epRound(200*float64(min(lg, lw))/float64(lg+lw)) <= best {
			continue
		}
		if lg+lw > 20000 {
			continue
		}
		best = max(best, epRound(100*epRatio(got, want)))
	}
	return min(best, epPass-1)
}

var epVariantPairs = map[string][][2]string{
	"de": {{"ä", "ae"}, {"ö", "oe"}, {"ü", "ue"}},
	"es": {{"á", "a"}, {"é", "e"}, {"í", "i"}, {"ó", "o"}, {"ú", "u"}, {"ñ", "n"}},
	"fr": {{"à", "a"}, {"é", "e"}, {"è", "e"}, {"ê", "e"}, {"ç", "c"}, {"ù", "u"}},
	"it": {{"à", "a"}, {"è", "e"}, {"é", "e"}, {"ì", "i"}, {"ò", "o"}, {"ù", "u"}},
}

func epAccepted(code string, answers []string, typ string) map[string]bool {
	out := map[string]bool{}
	for _, a := range answers {
		if a = strings.TrimSpace(a); a != "" {
			out[a] = true
		}
	}
	for a := range epCopySet(out) {
		switch typ {
		case "fill", "transform":
			vs := map[string]bool{a: true}
			for _, p := range epVariantPairs[code] {
				for v := range epCopySet(vs) {
					vs[strings.ReplaceAll(v, p[0], p[1])] = true
					vs[strings.ReplaceAll(v, p[1], p[0])] = true
				}
			}
			vs[speech.FoldKey(a)] = true
			for v := range vs {
				out[v] = true
			}
		case "reorder":
			out[strings.TrimRight(a, ".!?")] = true
		}
	}
	return out
}

func epCopySet(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

type epDrill struct {
	id, typ, q, why, show string
	options               []string
	raw                   M
	answers               map[string]bool
}

func epStrs(v any) []string {
	out := []string{}
	for _, x := range arr(v) {
		out = append(out, epPyStr(x))
	}
	return out
}

func epLesson(lang, id string) (string, []epDrill, bool) {
	if lang == "en" {
		data, err := epGrammarLesson(id, "")
		if err != nil {
			return "", nil, false
		}
		var out []epDrill
		for i, e := range arr(data["exercises"]) {
			ex := obj(e)
			out = append(out, epDrill{id: epDrillID(ex, i), typ: orS(epOr(ex["type"]), "fill"), q: epOr(ex["q"]),
				options: epStrs(ex["options"]), raw: ex, why: epOr(ex["why"])})
		}
		return orS(epOr(data["title"]), id), out, true
	}
	g := content.GrammarOf(lang)
	if g == nil || id == "" {
		return "", nil, false
	}
	for _, l := range g.Lessons {
		if str(l["id"]) != id {
			continue
		}
		var out []epDrill
		for _, x := range arr(l["drills"]) {
			d := obj(x)
			var a []string
			if s, ok := d["answer"].(string); ok {
				a = []string{s}
			} else {
				a = epStrs(d["answer"])
			}
			typ := orS(epOr(d["type"]), "fill")
			show := ""
			if len(a) > 0 {
				show = a[0]
			}
			out = append(out, epDrill{id: epOr(d["id"]), typ: typ, q: epOr(d["prompt"]), options: epStrs(d["options"]),
				answers: epAccepted(lang, a, typ), show: show, why: epOr(d["why"])})
		}
		return orS(epOr(l["title"]), id), out, true
	}
	return "", nil, false
}

func (d epDrill) ok(given string) (bool, string) {
	if d.raw != nil {
		ok, answers := epAnswerVerdict(d.raw, given, false)
		if len(answers) > 0 {
			return ok, answers[0]
		}
		return ok, ""
	}
	return d.answers[strings.TrimSpace(given)], d.show
}

type epWordRow struct {
	word, tr, ipa string
	sents         []M
}

func (c *ctx) epWordRow(lang string, item M) (*epWordRow, error) {
	if lang == "en" {
		w, err := c.enWord(epID(item["word_id"]))
		if err != nil || w == nil {
			return nil, err
		}
		m := parseObj(str(w["meta"]))
		r := &epWordRow{word: str(w["word"]), tr: orS(w["translation"], m["ru"]), ipa: str(m["ipa"]), sents: []M{}}
		for _, x := range arr(m["sentences"]) {
			if s, ok := x.(M); ok && truthy(s["en"]) {
				r.sents = append(r.sents, M{"en": str(s["en"]), "ru": str(s["ru"])})
			}
		}
		return r, nil
	}
	v := content.Dict(lang)
	if v == nil {
		return nil, nil
	}
	w := v.Word(epOr(item["source_id"]))
	if w == nil {
		return nil, nil
	}
	j := c.wordJSON(w, nil, nil)
	return &epWordRow{word: w.Lemma, tr: str(j["translation"]), ipa: w.IPA, sents: epPairs(w.Ex)}, nil
}

func epSplitForms(raw string) []string {
	out := []string{raw}
	for _, x := range strings.FieldsFunc(raw, func(r rune) bool { return r == '/' || r == ',' }) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// epExercise — practice_check.exercise.
func (c *ctx) epExercise(lang string, item M) (M, error) {
	typ := orS(epOr(item["type"]), "word")
	ex := M{"key": item["key"], "lang": lang, "label": epOrAny(item["label"], ""), "translation": epOrAny(item["detail"], ""), "kind": "say"}
	switch typ {
	case "grammar":
		if src := epOr(item["source_id"]); src != "" {
			if title, drills, ok := epLesson(lang, src); ok && len(drills) > 0 {
				ds := make([]M, len(drills))
				for i, d := range drills {
					ds[i] = M{"id": d.id, "type": d.typ, "q": d.q, "options": d.options}
				}
				ex["kind"], ex["label"], ex["lesson_id"], ex["drills"] = "lesson", title, item["source_id"], ds
			}
		}
		return ex, nil
	case "verb":
		v := epFindVerb(orS(epOr(item["source_id"]), epOr(item["label"])))
		if v == nil {
			return ex, nil
		}
		sents := []M{}
		for _, e := range v.Examples[:min(3, len(v.Examples))] {
			sents = append(sents, M{"en": e.En, "ru": e.Ru})
		}
		ex["kind"], ex["label"], ex["v2"], ex["v3"] = "verb", v.Lemma, v.V2, v.V3
		ex["translation"], ex["ipa"], ex["sentences"] = v.Ru, v.IPA, sents
		return ex, nil
	}
	r, err := c.epWordRow(lang, item)
	if err != nil || r == nil {
		return ex, err
	}
	if typ == "sentence" {
		if i := integer(item["sentence_index"]); i >= 0 && i < len(r.sents) {
			s := r.sents[i]
			ex["kind"], ex["label"], ex["translation"], ex["word"] = "sentence", s["en"], s["ru"], r.word
		}
		return ex, nil
	}
	ex["kind"], ex["label"], ex["ipa"], ex["sentences"] = "word", r.word, r.ipa, r.sents[:min(3, len(r.sents))]
	if r.tr != "" {
		ex["translation"] = r.tr
	}
	return ex, nil
}

func epWrittenWord(lang string, item M) bool {
	switch item["type"] {
	case "word", "warehouse", "sentence":
		return truthy(item["word_id"]) || lang != "en"
	}
	return false
}

func epWithoutAnswers(ex M) M {
	out := clone(ex)
	out["exam"] = true
	if k := ex["kind"]; (k == "word" || k == "sentence") && truthy(ex["translation"]) {
		out["label"] = ""
	}
	for _, k := range []string{"v2", "v3", "ipa", "sentences", "word"} {
		delete(out, k)
	}
	return out
}

type epPart struct {
	id, answer, why, ref string
	ok                   bool
}

// epCheck — practice_check.check; ok=false, если пункт письменно не проверяется.
func (c *ctx) epCheck(lang string, item M, answers map[string]string) (int, []epPart, bool, error) {
	ex, err := c.epExercise(lang, item)
	if err != nil {
		return 0, nil, false, err
	}
	switch ex["kind"] {
	case "lesson":
		src := epPyStr(item["source_id"])
		_, drills, _ := epLesson(lang, src)
		parts, good := make([]epPart, 0, len(drills)), 0
		for _, d := range drills {
			ok, show := d.ok(answers[d.id])
			good += b2i(ok)
			parts = append(parts, epPart{d.id, show, d.why, src + ":" + d.id, ok})
		}
		return epRound(100 * float64(good) / float64(len(drills))), parts, true, nil
	case "verb":
		var parts []epPart
		good := 0
		for _, f := range []string{"v2", "v3"} {
			want := str(ex[f])
			ok := epSame(answers[f], epSplitForms(want)) == 100
			good += b2i(ok)
			parts = append(parts, epPart{id: f, answer: want, ok: ok})
		}
		return 50 * good, parts, true, nil
	case "word", "sentence":
		want := str(ex["label"])
		score := epSame(answers["text"], []string{want})
		return score, []epPart{{id: "text", answer: want, ok: score == 100}}, true, nil
	}
	return 0, nil, false, nil
}

func epValidItem(lang, typ, src string) bool {
	switch typ {
	case "grammar":
		_, _, ok := epLesson(lang, src)
		return ok
	case "word":
		v := content.Dict(lang)
		return v != nil && v.Word(src) != nil
	}
	return false
}

func epWordItem(slug, word, tr string, wid any) M {
	return M{"type": "word", "word_id": wid, "source_id": cut(slug, 48), "label": cut(word, 160), "translation": cut(tr, 240)}
}

// epPick — practice_check.pick: слова, уроки и глаголы для задания.
func (c *ctx) epPick(lang, kind, q, level string, offset, limit int) (M, error) {
	q = strings.TrimSpace(q)
	needle := epFold(q)
	items := []M{}
	switch kind {
	case "grammar":
		var rows [][4]string
		if lang == "en" {
			for _, r := range epGrammarIndex("") {
				rows = append(rows, [4]string{str(r["id"]), str(r["title"]), str(r["en"]), str(r["level"])})
			}
		} else if g := content.GrammarOf(lang); g != nil {
			for _, r := range g.Lessons {
				rows = append(rows, [4]string{str(r["id"]), str(r["title"]), str(r["subtitle"]), str(r["level"])})
			}
		}
		var hit [][4]string
		for _, r := range rows {
			if level != "" && !strings.HasPrefix(strings.ToUpper(r[3]), level) {
				continue
			}
			ok := needle == ""
			for _, x := range r {
				ok = ok || strings.Contains(epFold(x), needle)
			}
			if ok {
				hit = append(hit, r)
			}
		}
		for _, r := range page(hit, offset, limit) {
			var tr []string
			for _, x := range []string{r[3], r[2]} {
				if x != "" {
					tr = append(tr, x)
				}
			}
			items = append(items, M{"type": "grammar", "word_id": nil, "source_id": r[0], "label": cut(r[1], 160), "translation": cut(strings.Join(tr, " · "), 240)})
		}
		return M{"total": len(hit), "items": items}, nil
	case "verb":
		var hit []*epVerb
		if lang == "en" {
			for _, v := range epAllVerbs() {
				if (level == "" || strings.HasPrefix(v.CEFR, level)) &&
					(needle == "" || strings.Contains(v.Lemma, needle) || strings.Contains(epFold(v.Ru), needle)) {
					hit = append(hit, v)
				}
			}
		}
		for _, v := range page(hit, offset, limit) {
			items = append(items, M{"type": "verb", "word_id": nil, "source_id": v.Lemma, "label": v.Lemma, "translation": cut(v.Ru, 240)})
		}
		return M{"total": len(hit), "items": items}, nil
	}
	if lang == "en" {
		if err := c.ensureVocab(); err != nil {
			return nil, err
		}
		where, args := "1=1", []any{}
		if level != "" {
			slugs := []string{}
			for _, l := range epLevels {
				if strings.HasPrefix(l[0], level) {
					for _, w := range epCefrWords(l[0]) {
						slugs = append(slugs, w.Slug)
					}
				}
			}
			where += ` AND slug IN (SELECT value FROM json_each(?))`
			args = append(args, toJSON(slugs))
		}
		if needle != "" {
			like := "%" + strings.NewReplacer(`\`, "", "%", "", "_", "").Replace(needle) + "%"
			where += ` AND (lower(word) LIKE ? OR lower(translation) LIKE ?)`
			args = append(args, like, like)
		}
		total, err := c.count(`SELECT COUNT(*) FROM vocab_words WHERE `+where, args...)
		if err != nil {
			return nil, err
		}
		rows, err := c.rows(`SELECT id, word, slug, translation FROM vocab_words WHERE `+where+` ORDER BY lower(word)<>?, rank, id LIMIT ? OFFSET ?`,
			append(args, needle, limit, offset)...)
		if err != nil {
			return nil, err
		}
		for _, w := range rows {
			items = append(items, epWordItem(orS(w["slug"], strings.ToLower(str(w["word"]))), str(w["word"]), str(w["translation"]), w["id"]))
		}
		return M{"total": total, "items": items}, nil
	}
	v := content.Dict(lang)
	if v == nil {
		return M{"total": 0, "items": items}, nil
	}
	var found []*content.Word
	if needle != "" {
		for _, w := range v.Search(q) {
			if level == "" || strings.HasPrefix(w.CEFR, level) {
				found = append(found, w)
			}
		}
		sort.SliceStable(found, func(i, j int) bool { return epFold(found[i].Lemma) == needle && epFold(found[j].Lemma) != needle })
	} else {
		for _, s := range v.ByCEFR(orS(level, "A1")) {
			if w := v.Word(s); w != nil {
				found = append(found, w)
			}
		}
	}
	for _, w := range page(found, offset, limit) {
		items = append(items, epWordItem(w.Slug, w.Lemma, str(c.wordJSON(w, nil, nil)["translation"]), nil))
	}
	return M{"total": len(found), "items": items}, nil
}

// epFindWords — practice_check.find_words.
func (c *ctx) epFindWords(lang string, words []string) (M, error) {
	if lang == "en" {
		if err := c.ensureVocab(); err != nil {
			return nil, err
		}
	}
	items, missing := []M{}, []string{}
	seen, added := map[string]bool{}, map[string]bool{}
	for _, raw := range words {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		var hit M
		if lang == "en" {
			w, err := c.row(`SELECT id, word, slug, translation FROM vocab_words WHERE lower(word)=? ORDER BY id LIMIT 1`, strings.ToLower(raw))
			if err != nil {
				return nil, err
			}
			if w != nil {
				hit = epWordItem(orS(w["slug"], strings.ToLower(str(w["word"]))), str(w["word"]), str(w["translation"]), w["id"])
			}
		} else if v := content.Dict(lang); v != nil {
			w := v.Word(strings.ToLower(raw))
			if w == nil {
				w = findWord(v, raw)
			}
			if w != nil {
				hit = epWordItem(w.Slug, w.Lemma, str(c.wordJSON(w, nil, nil)["translation"]), nil)
			}
		}
		if hit == nil {
			missing = append(missing, cut(raw, 64))
		} else if k := toJSON(hit); !added[k] {
			added[k] = true
			items = append(items, hit)
		}
	}
	return M{"items": items, "missing": missing}, nil
}
