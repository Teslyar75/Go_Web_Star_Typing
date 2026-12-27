package api

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

var epLevels = [][3]string{
	{"A1", "A1 · ВЫЖИВАНИЕ", "easy"},
	{"A2", "A2 · БЫТ", "easy"},
	{"B1.1", "B1.1 · ПОРОГ", "medium"},
	{"B1.2", "B1.2 · ПОРОГ+", "medium"},
	{"B2.1", "B2.1 · СВОБОДНО", "medium"},
	{"B2.2", "B2.2 · СВОБОДНО+", "tricky"},
	{"C1", "C1 · ПРОДВИНУТЫЙ", "tricky"},
	{"C2", "C2 · МАСТЕРСТВО", "tricky"},
}

const (
	epBlockSize = 50
	epUnlockPct = 80
	epPageSize  = 24
	epCefrTotal = 8648
)

func epLevelTitle(level string) (string, bool) {
	for _, l := range epLevels {
		if l[0] == level {
			return l[1], true
		}
	}
	return level, false
}

// epCefrWord — слово уровня; FreqRank нужен «Пути».
type epCefrWord struct {
	Word, Slug, Pos, Ru, IPA, Definition, Difficulty, Level, Topic string
	Order, FreqRank                                                int
	Gaps                                                           []string
	Sentences                                                      [][2]string
}

func (w *epCefrWord) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&w.Word, &w.Slug, &w.Pos, &w.Ru, &w.IPA, &w.Definition, &w.Difficulty, &w.Order, &w.Topic, &w.Gaps, &w.Sentences, &w.FreqRank})
}

type epCefrData struct {
	levels map[string][]*epCefrWord
	by     map[string]*epCefrWord
}

var epCefr = sync.OnceValue(func() *epCefrData {
	d := &epCefrData{by: map[string]*epCefrWord{}}
	if err := content.Load("ep_cefr", &d.levels); err != nil {
		panic(err)
	}
	for _, l := range epLevels {
		for _, w := range d.levels[l[0]] {
			w.Level = l[0]
			for _, k := range []string{w.Slug, strings.ToLower(w.Word)} {
				if _, ok := d.by[k]; !ok {
					d.by[k] = w
				}
			}
		}
	}
	return d
})

// epCefrWords — слова уровня CEFR (только чтение).
func epCefrWords(level string) []*epCefrWord { return epCefr().levels[level] }

func epFindCefr(needle string) *epCefrWord {
	n := epLower(needle)
	if n == "" {
		return nil
	}
	return epCefr().by[n]
}

func epPairs(xs [][2]string) []M {
	out := make([]M, 0, len(xs))
	for _, x := range xs {
		out = append(out, M{"en": x[0], "ru": x[1]})
	}
	return out
}

func (w *epCefrWord) rec() M {
	return M{"word": w.Word, "slug": w.Slug, "pos": w.Pos, "ru": w.Ru, "ipa": w.IPA, "definition": w.Definition,
		"difficulty": w.Difficulty, "sentences": epPairs(w.Sentences), "level": w.Level, "cefr_order": w.Order,
		"topic": w.Topic, "gaps": append([]string{}, w.Gaps...)}
}

// card — card_view из english_packs.
func (w *epCefrWord) card(id int, known bool) M {
	return M{"id": id, "word": w.Word, "slug": w.Slug, "pos": w.Pos, "ru": w.Ru, "translation": w.Ru, "ipa": w.IPA,
		"definition": cut(w.Definition, 280), "difficulty": orS(w.Difficulty, "easy"), "rank": w.Order + 1,
		"known": known, "topic": w.Topic, "has_examples": len(w.Sentences) > 0, "gaps": append([]string{}, w.Gaps...)}
}

func epLevelCounts() M {
	levels, total := []M{}, 0
	for _, l := range epLevels {
		ws, ok := epCefr().levels[l[0]]
		total += len(ws)
		levels = append(levels, M{"id": l[0], "title": l[1], "total": len(ws), "ready": ok})
	}
	return M{"total": total, "levels": levels, "expected_total": epCefrTotal}
}

// --- глаголы ---

type epVerbEx struct {
	En, Ru, Form string
	Source       int
}

func (e *epVerbEx) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&e.En, &e.Ru, &e.Form, &e.Source})
}

type epVerb struct {
	Lemma    string     `json:"lemma"`
	V2       string     `json:"v2"`
	V3       string     `json:"v3"`
	S        string     `json:"s"`
	Ing      string     `json:"ing"`
	IPA      string     `json:"ipa"`
	Ru       string     `json:"ru"`
	CEFR     string     `json:"cefr"`
	Rank     int        `json:"rank"`
	Examples []epVerbEx `json:"examples"`
}

type epVerbData struct {
	all  []*epVerb
	by   map[string]*epVerb
	deck []*epVerb
}

var epVerbs = sync.OnceValue(func() *epVerbData {
	d := &epVerbData{by: map[string]*epVerb{}}
	if err := content.Load("ep_verbs", &d.all); err != nil {
		panic(err)
	}
	for _, v := range d.all {
		if _, ok := d.by[v.Lemma]; !ok {
			d.by[v.Lemma] = v
		}
	}
	d.deck = append([]*epVerb{}, d.all...)
	rank := func(v *epVerb) int {
		if v.Rank == 0 {
			return 1e9
		}
		return v.Rank
	}
	sort.SliceStable(d.deck, func(i, j int) bool {
		a, b := d.deck[i], d.deck[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		return epLower(a.Lemma) < epLower(b.Lemma)
	})
	return d
})

// epAllVerbs — все глаголы паков (только чтение).
func epAllVerbs() []*epVerb { return epVerbs().all }

func epFindVerb(lemma string) *epVerb { return epVerbs().by[epLower(lemma)] }

func (v *epVerb) summary() M {
	return M{"lemma": v.Lemma, "ru": v.Ru, "v2": v.V2, "v3": v.V3, "s": v.S, "ing": v.Ing, "ipa": v.IPA,
		"cefr": v.CEFR, "rank": v.Rank, "irregular": v.V2 != ""}
}

func epSearchVerbs(q string, limit int) []*epVerb {
	pool := epAllVerbs()
	q = epLower(q)
	if q == "" {
		return pool[:min(limit, len(pool))]
	}
	var first, second []*epVerb
	for _, v := range pool {
		forms := append([]string{v.Lemma}, strings.Split(v.V2, "/")...)
		forms = append(forms, strings.Split(v.V3, "/")...)
		pre, in := false, strings.Contains(strings.ToLower(v.Ru), q)
		for _, f := range forms {
			if f = epLower(f); f == "" {
				continue
			}
			pre = pre || strings.HasPrefix(f, q)
			in = in || strings.Contains(f, q)
		}
		if pre {
			first = append(first, v)
		} else if in {
			second = append(second, v)
		}
		if len(first) >= limit {
			break
		}
	}
	out := append(first, second...)
	return out[:min(limit, len(out))]
}

var epTenseForm = map[string][]string{
	"present_simple": {"v1", "s"}, "future_simple": {"v1"}, "past_simple": {"v2"},
	"present_continuous": {"ing"}, "past_continuous": {"ing"}, "future_continuous": {"ing"},
	"present_perfect_continuous": {"ing"}, "past_perfect_continuous": {"ing"}, "future_perfect_continuous": {"ing"},
	"present_perfect": {"v3"}, "past_perfect": {"v3"}, "future_perfect": {"v3"},
}

const (
	epHave = `(?:have|has|'ve|'s|haven't|hasn't)`
	epBe   = `(?:am|is|are|'m|'s|'re|isn't|aren't)`
	epWill = `(?:will|shall|'ll|won't)`
	epGap  = `(?:\s+(?:not|never|always|already|just|ever|also|still|i|you|he|she|it|we|they))*\s+`
	epHad  = `(?:had|'d|hadn't)`
	epWas  = `(?:was|were|wasn't|weren't)`
)

func epAuxRe(aux string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|\b)` + aux + epGap + `$`)
}

var epAux = map[string]*regexp.Regexp{
	"present_continuous":         epAuxRe(epBe),
	"past_continuous":            epAuxRe(epWas),
	"present_perfect":            epAuxRe(epHave),
	"past_perfect":               epAuxRe(epHad),
	"future_simple":              epAuxRe(epWill),
	"future_continuous":          epAuxRe(epWill + epGap + "be"),
	"future_perfect":             epAuxRe(epWill + epGap + "have"),
	"present_perfect_continuous": epAuxRe(epHave + epGap + "been"),
	"past_perfect_continuous":    epAuxRe(epHad + epGap + "been"),
	"future_perfect_continuous":  epAuxRe(epWill + epGap + "have" + epGap + "been"),
}

var epNotSimple = regexp.MustCompile(`(?i)(?:\b(?:to|will|shall|would|should|could|can|may|might|must|did|didn't|let|have|has|had|be|is|are|` +
	`was|were|been|am|won't|can't|couldn't|wouldn't|shouldn't)|'(?:ll|d|ve|s|re|m))` + epGap + `$`)

// epTenseFits — глагол стоит в предложении именно в этом времени.
func epTenseFits(re *regexp.Regexp, text, tense string) bool {
	text = strings.ReplaceAll(text, "’", "'")
	aux := epAux[tense]
	for _, m := range re.FindAllStringIndex(text, -1) {
		before := text[:m[0]]
		if aux == nil {
			if !epNotSimple.MatchString(before) {
				return true
			}
		} else if aux.MatchString(before) {
			return true
		}
	}
	return false
}

func (v *epVerb) exampleFor(tense string) *epVerbEx {
	keys, ok := epTenseForm[tense]
	if !ok {
		keys = []string{"v1"}
	}
	want := map[string]bool{}
	for _, k := range keys {
		val := map[string]string{"v1": v.Lemma, "s": v.S, "v2": v.V2, "v3": v.V3, "ing": v.Ing}[k]
		for _, x := range strings.Split(val, "/") {
			if x = strings.TrimSpace(x); x != "" {
				want[x] = true
			}
		}
	}
	if len(want) > 0 {
		alts := epSorted(want)
		for i, a := range alts {
			alts[i] = regexp.QuoteMeta(a)
		}
		re := regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)\b`)
		for i := range v.Examples {
			if epTenseFits(re, v.Examples[i].En, tense) {
				return &v.Examples[i]
			}
		}
	}
	for i := range v.Examples {
		if want[v.Examples[i].Form] {
			return &v.Examples[i]
		}
	}
	if len(v.Examples) > 0 {
		return &v.Examples[0]
	}
	return nil
}

// epVerbTenses — english_packs.verb_tenses.
func epVerbTenses(v *epVerb) []M {
	out := make([]M, 0, len(epTenses))
	for _, t := range epTenses {
		en := epConjugate(v.Lemma, t[0], "I", "affirmative", v.V2, v.V3)
		ru, exEn, exRu := "", "", ""
		if ex := v.exampleFor(t[0]); ex != nil {
			exEn, exRu = ex.En, ex.Ru
			ru = exEn + " — " + exRu
			if ex.Source != 0 {
				ru += " (tatoeba.org #" + itoa(ex.Source) + ")"
			}
		}
		out = append(out, M{"key": t[0], "tense": t[1], "tense_ru": t[2], "hint": t[3], "en": en, "ru": ru,
			"example": M{"en": exEn, "ru": exRu}})
	}
	return out
}

// epPhrasalVerbs — фразовые глаголы (только чтение).
func epPhrasalVerbs() []M { return content.Cached[[]M]("ep_phrasal") }

type epFormation struct {
	Version    any `json:"version"`
	Title      any `json:"title"`
	Lang       any `json:"lang"`
	Categories any `json:"categories"`
	Entries    []M `json:"entries"`
}

func epWF() *epFormation { return content.Cached[*epFormation]("ep_formation") }

func epWFID(e M) string {
	if id := epOr(e["id"]); id != "" {
		return id
	}
	get := func(k, def string) string {
		if v, ok := e[k]; ok {
			return epPyStr(v)
		}
		return def
	}
	return get("category", "wf") + "__" + get("base", "") + "__" + get("derived", "")
}
