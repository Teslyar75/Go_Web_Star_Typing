package api

import (
	"strings"
)

// epTenses — 12 времён: ключ, название, перевод, подсказка.
var epTenses = [][4]string{
	{"present_simple", "Present Simple", "Настоящее простое", "регулярное действие"},
	{"present_continuous", "Present Continuous", "Настоящее длительное", "прямо сейчас"},
	{"present_perfect", "Present Perfect", "Настоящее совершенное", "результат к настоящему"},
	{"present_perfect_continuous", "Present Perfect Continuous", "Настоящее совершенное длительное", "длится до настоящего"},
	{"past_simple", "Past Simple", "Прошедшее простое", "завершённое действие"},
	{"past_continuous", "Past Continuous", "Прошедшее длительное", "процесс в прошлом"},
	{"past_perfect", "Past Perfect", "Прошедшее совершенное", "завершено до другого прошлого"},
	{"past_perfect_continuous", "Past Perfect Continuous", "Прошедшее совершенное длительное", "длилось до другого прошлого"},
	{"future_simple", "Future Simple", "Будущее простое", "решение или прогноз"},
	{"future_continuous", "Future Continuous", "Будущее длительное", "процесс в будущем"},
	{"future_perfect", "Future Perfect", "Будущее совершенное", "завершится к сроку"},
	{"future_perfect_continuous", "Future Perfect Continuous", "Будущее совершенное длительное", "будет длиться к сроку"},
}

var epPersons = [][3]string{
	{"I", "I", "I"}, {"you", "you", "you"}, {"he", "he", "he / she / it"}, {"we", "we", "we"}, {"they", "they", "they"},
}

var epModes = []string{"affirmative", "negative", "question"}

var (
	epStressed = epSet(`admit allot abet acquit appal annul begin befit beget commit compel concur confer control
corral defer deter distil dispel embed enrol equip excel expel extol forget forbid format
gossip handicap incur infer instil kidnap occur omit outbid outrun overlap patrol permit
prefer propel rebel recur refer regret remit repel retrofit submit transfer transmit unpin
unzip upset worship`)
	epNoDouble = epSet("fix mix box tax wax sew row bow vex")
	epCtoCK    = epSet("panic picnic mimic traffic frolic bivouac")
	epIngExc   = map[string]string{
		"be": "being", "see": "seeing", "flee": "fleeing", "agree": "agreeing", "free": "freeing",
		"dye": "dyeing", "eye": "eyeing", "hoe": "hoeing", "toe": "toeing", "canoe": "canoeing",
		"shoe": "shoeing", "singe": "singeing", "age": "ageing", "queue": "queuing",
		"die": "dying", "lie": "lying", "tie": "tying", "vie": "vying",
	}
)

func epVowel(r rune) bool { return strings.ContainsRune("aeiou", r) }

func epEnds(s string, sufs ...string) bool {
	for _, x := range sufs {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

func epDrop(s string, n int) string {
	r := []rune(s)
	return string(r[:len(r)-n])
}

func epLast(s string, n int) rune {
	r := []rune(s)
	return r[len(r)-n]
}

func epSyllables(w string) int {
	w = strings.ReplaceAll(strings.ToLower(w), "qu", "q")
	if strings.HasSuffix(w, "e") && !epEnds(w, "ee", "le") && rlen(w) > 2 {
		w = epDrop(w, 1)
	}
	n, in := 0, false
	for _, r := range w {
		v := strings.ContainsRune("aeiouy", r)
		if v && !in {
			n++
		}
		in = v
	}
	return max(1, n)
}

func epCVC(w string) bool {
	r := []rune(strings.ReplaceAll(strings.ToLower(w), "qu", "q"))
	if len(r) < 3 {
		return false
	}
	c1, v, c2 := r[len(r)-3], r[len(r)-2], r[len(r)-1]
	return !strings.ContainsRune("aeiouwxy", c2) && epVowel(v) && !epVowel(c1)
}

func epDoubles(w string) bool {
	w = strings.ToLower(w)
	if epNoDouble[w] || !epCVC(w) {
		return false
	}
	if epSyllables(w) == 1 || epStressed[w] {
		return true
	}
	for _, p := range []string{"over", "under", "out", "re", "up", "mis", "be", "for", "with"} {
		if rest, ok := strings.CutPrefix(w, p); ok && rlen(rest) >= 3 && epSyllables(rest) == 1 && epCVC(rest) && !epNoDouble[rest] {
			return true
		}
	}
	return false
}

func epIng(base string) string {
	b := epLower(base)
	if v, ok := epIngExc[b]; ok {
		return v
	}
	switch {
	case epCtoCK[b]:
		return b + "king"
	case strings.HasSuffix(b, "ie"):
		return epDrop(b, 2) + "ying"
	case strings.HasSuffix(b, "e") && !epEnds(b, "ee", "oe", "ye") && rlen(b) > 2:
		return epDrop(b, 1) + "ing"
	case epDoubles(b):
		return b + string(epLast(b, 1)) + "ing"
	}
	return b + "ing"
}

func epRegularPast(base string) string {
	b := epLower(base)
	switch {
	case epCtoCK[b]:
		return b + "ked"
	case strings.HasSuffix(b, "e"):
		return b + "d"
	case rlen(b) > 1 && strings.HasSuffix(b, "y") && !epVowel(epLast(b, 2)):
		return epDrop(b, 1) + "ied"
	case epDoubles(b):
		return b + string(epLast(b, 1)) + "ed"
	}
	return b + "ed"
}

func epThird(base string) string {
	b := epLower(base)
	switch b {
	case "be":
		return "is"
	case "have":
		return "has"
	case "do":
		return "does"
	case "go":
		return "goes"
	}
	if rlen(b) > 1 && strings.HasSuffix(b, "y") && !epVowel(epLast(b, 2)) {
		return epDrop(b, 1) + "ies"
	}
	if epEnds(b, "s", "x", "z", "ch", "sh", "o") {
		return b + "es"
	}
	return b + "s"
}

// epForms — english_conjugation.forms.
func epForms(base, v2, v3 string) map[string]string {
	b := epLower(base)
	if b == "be" {
		return map[string]string{"v1": "be", "s": "is", "v2": "was/were", "v3": "been", "ing": "being"}
	}
	rp := epRegularPast(b)
	return map[string]string{"v1": b, "s": epThird(b), "v2": orS(v2, rp), "v3": orS(v3, rp), "ing": epIng(b)}
}

// epIsIrregular — english_conjugation.is_irregular.
func epIsIrregular(base, v2, v3 string) bool {
	rp := epRegularPast(base)
	a, _, _ := strings.Cut(v2, "/")
	b, _, _ := strings.Cut(v3, "/")
	return a != rp || b != rp
}

func epFirst(form string) string {
	f, _, _ := strings.Cut(form, "/")
	return strings.TrimSpace(f)
}

// epConjugate — english_conjugation.conjugate; пустая строка при неизвестных аргументах.
func epConjugate(base, tense, person, mode, v2, v3 string) string {
	subj := ""
	for _, p := range epPersons {
		if p[0] == person {
			subj = p[1]
		}
	}
	if subj == "" || mode != "affirmative" && mode != "negative" && mode != "question" {
		return ""
	}
	f := epForms(base, v2, v3)
	b, ing, pp, past := f["v1"], f["ing"], epFirst(f["v3"]), epFirst(f["v2"])
	he := person == "he"
	have, beNow, bePast := "have", "are", "were"
	if he {
		have, beNow, bePast = "has", "is", "was"
	} else if person == "I" {
		beNow, bePast = "am", "was"
	}
	var aux, rest string
	switch tense {
	case "present_simple":
		if b == "be" {
			aux = beNow
		} else if mode == "affirmative" {
			if he {
				return subj + " " + f["s"]
			}
			return subj + " " + b
		} else {
			aux, rest = "do", b
			if he {
				aux = "does"
			}
		}
	case "past_simple":
		if b == "be" {
			aux = bePast
		} else if mode == "affirmative" {
			return subj + " " + past
		} else {
			aux, rest = "did", b
		}
	case "present_continuous":
		aux, rest = beNow, ing
	case "past_continuous":
		aux, rest = bePast, ing
	case "present_perfect":
		aux, rest = have, pp
	case "past_perfect":
		aux, rest = "had", pp
	case "present_perfect_continuous":
		aux, rest = have, "been "+ing
	case "past_perfect_continuous":
		aux, rest = "had", "been "+ing
	case "future_simple":
		aux, rest = "will", b
	case "future_continuous":
		aux, rest = "will", "be "+ing
	case "future_perfect":
		aux, rest = "will", "have "+pp
	case "future_perfect_continuous":
		aux, rest = "will", "have been "+ing
	default:
		return ""
	}
	tail := ""
	if rest != "" {
		tail = " " + rest
	}
	switch mode {
	case "affirmative":
		return subj + " " + aux + tail
	case "negative":
		return subj + " " + aux + " not" + tail
	}
	return strings.ToUpper(aux[:1]) + aux[1:] + " " + subj + tail + "?"
}

// epConjTable — english_conjugation.table: {время: {лицо: строка}}.
func epConjTable(base, mode, v2, v3 string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(epTenses))
	for _, t := range epTenses {
		row := make(map[string]string, len(epPersons))
		for _, p := range epPersons {
			row[p[0]] = epConjugate(base, t[0], p[0], mode, v2, v3)
		}
		out[t[0]] = row
	}
	return out
}

// epConjUnique — неповторяющиеся формы времени в порядке лиц.
func epConjUnique(row map[string]string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, p := range epPersons {
		if v, ok := row[p[0]]; ok && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func epIrregularTokens(base, v2, v3 string) []string {
	out := map[string]bool{}
	if v2 == "" && v3 == "" {
		return []string{}
	}
	rp := epRegularPast(base)
	for _, x := range []string{v2, v3} {
		for _, part := range strings.Split(x, "/") {
			if part = epLower(part); part != "" && part != rp {
				out[part] = true
			}
		}
	}
	if strings.ToLower(base) == "be" {
		for _, x := range []string{"am", "is", "are", "was", "were", "been"} {
			out[x] = true
		}
	}
	return epSorted(out)
}

// epConjugation — полная таблица спряжения (ответ /verbs/{lemma}/conjugation).
func epConjugation(lemma string) M {
	clean := epLower(lemma)
	var summary M
	if v := epFindVerb(clean); v != nil {
		summary = v.summary()
	} else {
		summary = M{"lemma": clean, "ru": "", "v2": "", "v3": "", "s": "", "ing": "", "ipa": "", "cefr": ""}
	}
	v2, v3 := strings.TrimSpace(str(summary["v2"])), strings.TrimSpace(str(summary["v3"]))
	tenses := []M{}
	for _, t := range epTenses {
		tenses = append(tenses, M{"key": t[0], "en": t[1], "ru": t[2]})
	}
	persons := []M{}
	for _, p := range epPersons {
		persons = append(persons, M{"key": p[0], "pronoun": p[1], "label": p[2]})
	}
	tables := M{}
	for _, m := range epModes {
		tables[m] = epConjTable(clean, m, v2, v3)
	}
	return M{"verb": summary, "forms": epForms(clean, v2, v3), "irregular": epIrregularTokens(clean, v2, v3),
		"tenses": tenses, "persons": persons, "tables": tables}
}
