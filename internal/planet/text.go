// Package planet — игра «Оживи планету»: экзаменационный лист уровня, комикс и проверка ответов.
// Правила проверки перенесены с образца на Python (stamina/planet_exam.py) и сверяются с ним тестом.
package planet

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

var (
	wordRe   = regexp.MustCompile(`[a-z]+|\p{Nd}+`)
	ligature = strings.NewReplacer("ß", "ss", "œ", "oe", "’", "'")
	umlaut   = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue")
	ruKeys   = layout()
)

// layout: русская раскладка поверх латинской, «вшп» — это «dig».
func layout() map[rune]rune {
	m, to := map[rune]rune{}, []rune("qwertyuiop[]asdfghjkl;'zxcvbnm,.")
	for i, r := range []rune("йцукенгшщзхъфывапролджэячсмитьбю") {
		m[r] = to[i]
	}
	return m
}

// PlainWords — слова без регистра, знаков препинания и знаков над буквами.
func PlainWords(text string) []string {
	s := ligature.Replace(strings.ToLower(text))
	s = strings.Map(func(r rune) rune {
		if k, ok := ruKeys[r]; ok {
			return k
		}
		return r
	}, s)
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s))
	return wordRe.FindAllString(s, -1)
}

var numbers = map[string]string{
	"en": "zero one two three four five six seven eight nine ten eleven twelve",
	"de": "null eins zwei drei vier funf sechs sieben acht neun zehn elf zwolf",
	"fr": "zero - deux trois quatre cinq six sept huit neuf dix onze douze",
	"es": "cero - dos tres cuatro cinco seis siete ocho nueve diez once doce",
	"it": "zero - due tre quattro cinque sei sette otto nove dieci undici dodici",
}

// «Один» вслух; в обычной фразе это артикль.
var one = map[string]string{"fr": "un", "es": "uno", "it": "uno"}

var digitOf = func() map[string]map[string]string {
	out := map[string]map[string]string{}
	for lang, row := range numbers {
		out[lang] = map[string]string{}
		for i, w := range strings.Fields(row) {
			if w != "-" {
				out[lang][w] = strconv.Itoa(i)
			}
		}
	}
	return out
}()

var short = [][2]string{{"i m ", "i am "}, {"what s ", "what is "}, {"he s ", "he is "}, {"she s ", "she is "}, {"it s ", "it is "}, {"that s ", "that is "},
	{"name s ", "name is "}, {"don t ", "do not "}, {"doesn t ", "does not "}, {"isn t ", "is not "}, {"i ve ", "i have "}, {"i d ", "i would "}}

func wordsOf(text, lang string) []string {
	line := " " + strings.Join(PlainWords(text), " ") + " "
	if lang == "en" {
		for _, p := range short {
			line = strings.ReplaceAll(line, " "+p[0], " "+p[1])
		}
	}
	out := strings.Fields(line)
	for i, w := range out {
		if d, ok := digitOf[lang][w]; ok {
			out[i] = d
		}
	}
	return out
}

// Same — точный ответ: регистр, знаки над буквами, пробелы и числа словами не мешают.
func Same(answers []string, typed, lang string) bool {
	got := strings.Join(wordsOf(typed, lang), "")
	return got != "" && slices.ContainsFunc(answers, func(a string) bool {
		return got == strings.Join(wordsOf(a, lang), "") || got == strings.Join(wordsOf(umlaut.Replace(a), lang), "")
	})
}

// Digits — номер, названный по цифрам.
func Digits(text, lang string) string {
	var out strings.Builder
	for _, w := range PlainWords(text) {
		d, ok := digitOf[lang][w]
		switch {
		case ok:
		case one[lang] == w:
			d = "1"
		case lang == "fr" && w == "de", lang == "en" && (w == "to" || w == "too"): // в номере это услышанные «deux» и «two»
			d = "2"
		case lang == "en" && w == "for":
			d = "4"
		case isDigits(w):
			d = w
		}
		out.WriteString(d)
	}
	return out.String()
}

func isDigits(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.Is(unicode.Nd, r) })
}

// Spelled — имя по буквам: буквы отдельно, а не словом.
func Spelled(name, typed string) bool {
	got := PlainWords(typed)
	return !slices.ContainsFunc(got, func(w string) bool { return len(w) != 1 }) && strings.Join(got, "") == strings.ToLower(name)
}

func set(row string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(row) {
		m[w] = true
	}
	return m
}

// Служебные слова: распознаватель их глотает, смысл без них цел. Всё остальное должно прозвучать.
var (
	minor = map[string]map[string]bool{
		"en": set("the and for are does has have with from some any can would will very this that there your"),
		"de": set("der die das den dem des ein eine einen einem einer und ist sind mit von vom aus auf fur zum zur bei beim ins sehr bitte dann mein meine meinen meinem meiner"),
		"fr": set("les des une est sont avec pour dans sur aux mon mes son ses vous que qui cette puis tres"),
		"es": set("los las una del con para por que hay esta este estan sus mis muy"),
		"it": set("gli una del della dell dei delle con per che alla alle allo nel nella sul sulla sono dal dalla mio mia miei molto"),
	}
	person = map[string]map[string]bool{"en": set("i he she we they"), "de": set("ich er sie wir du"), "fr": set("je j il elle nous on")}
	negate = map[string]map[string]bool{"en": set("not no cannot"), "de": set("nicht nein kein keine keinen"), "fr": set("pas non"), "es": set("no"), "it": set("non no")}
)

func hasAny(of map[string]bool, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return of[w] })
}

// heard — прозвучали ли все значимые слова, то же лицо и то же отрицание.
func heard(want, got []string, lang string) bool {
	if hasAny(negate[lang], want) != hasAny(negate[lang], got) {
		return false
	}
	for _, w := range want {
		if person[lang][w] && !slices.Contains(got, w) {
			return false
		}
	}
	line := strings.Join(got, "")
	for _, w := range want {
		if !isDigits(w) && (len(w) < 3 || minor[lang][w]) {
			continue
		}
		glued := len(w) >= 5 && strings.Contains(line, w) && !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) })
		if !glued && !slices.ContainsFunc(got, func(g string) bool { return w == g || ratio(w, g) >= .75 }) {
			return false
		}
	}
	return true
}

// Quality — насколько услышанное близко к образцу, %. 0 — потеряно значимое слово.
func Quality(answers []string, said, lang string) int {
	if Same(answers, said, lang) {
		return 100
	}
	best, got := 0, wordsOf(said, lang)
	for _, a := range answers {
		want := wordsOf(a, lang)
		if d := len(want) - len(got); d > 2 || d < -2 {
			continue
		}
		if heard(want, got, lang) {
			best = max(best, speech.ScoreHeard(strings.Join(want, " "), strings.Join(got, " "), ""))
		}
	}
	return best
}

// ratio — difflib.SequenceMatcher.ratio: доля общих кусков.
func ratio(a, b string) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	return 2 * float64(common(a, b)) / float64(len(a)+len(b))
}

// common — длина совпавших кусков: самый длинный, затем то же слева и справа от него.
func common(a, b string) int {
	bi, bj, size := 0, 0, 0
	prev := make([]int, len(b)+1)
	for i := 0; i < len(a); i++ {
		cur := make([]int, len(b)+1)
		for j := 0; j < len(b); j++ {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
				if cur[j+1] > size {
					size, bi, bj = cur[j+1], i-cur[j+1]+1, j-cur[j+1]+1
				}
			}
		}
		prev = cur
	}
	if size == 0 {
		return 0
	}
	return size + common(a[:bi], b[:bj]) + common(a[bi+size:], b[bj+size:])
}

// closest — образец, на который ответ похож больше всего.
func closest(answers []string, typed, lang string) string {
	got, best, top := strings.Join(wordsOf(typed, lang), " "), "", -1.0
	for _, a := range answers {
		if r := ratio(strings.Join(wordsOf(a, lang), " "), got); r > top {
			best, top = a, r
		}
	}
	return best
}

func hasToken(token, text string) bool {
	if len(token) >= 6 && !strings.ContainsFunc(token, func(r rune) bool { return r < 'a' || r > 'z' }) {
		return strings.Contains(text, " "+token) // professeur — и professeure
	}
	return regexp.MustCompile(`(?:^|\s)(?:` + token + `)(?:\s|$)`).MatchString(text)
}

// Covered — есть ли в тексте то, что просит пункт: «;» или, «+» и, «2:» — не меньше двух из списка.
func Covered(want, typed string) bool {
	text := " " + strings.Join(PlainWords(typed), " ") + " "
	if len(want) > 1 && want[1] == ':' && want[0] >= '0' && want[0] <= '9' {
		n := 0
		for _, w := range strings.Fields(want[2:]) {
			if hasToken(w, text) {
				n++
			}
		}
		return n >= int(want[0]-'0')
	}
	return slices.ContainsFunc(strings.Split(want, ";"), func(alt string) bool {
		return !slices.ContainsFunc(strings.Split(alt, "+"), func(t string) bool {
			if t == "?" {
				return !strings.Contains(typed, "?")
			}
			return !hasToken(t, text)
		})
	})
}
