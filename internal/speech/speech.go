// Package speech — оценка произнесённых слов и фраз (english_score и lang_score эталона).
package speech

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type Mark struct {
	Word string
	OK   bool
}

var (
	numbers   = map[string][]string{}
	irregular = map[string][]string{}
)

func init() {
	for k, v := range numberSrc {
		numbers[k] = strings.Fields(v)
	}
	for _, g := range strings.Split(irregularSrc, ";") {
		ws := strings.Fields(g)
		if len(ws) > 0 {
			irregular[ws[0]] = append(irregular[ws[0]], ws...)
		}
	}
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func pct(ok, n int) int { return int(math.RoundToEven(100 * float64(ok) / float64(n))) }

func Tokens(text string) []string {
	t := strings.NewReplacer("’", "'", "‘", "'").Replace(strings.ToLower(text))
	t = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '\'' {
			return r
		}
		return ' '
	}, t)
	out := []string{}
	for _, w := range strings.Fields(t) {
		w = strings.Trim(w, "'")
		if w == "" {
			continue
		}
		if c, ok := contractions[w]; ok {
			out = append(out, strings.Fields(c)...)
		} else if strings.HasSuffix(w, "'s") {
			out = append(out, w[:len(w)-2])
		} else if n, err := strconv.Atoi(w); digits(w) && err == nil && n <= 20 {
			out = append(out, numbers["en"][n])
		} else {
			out = append(out, w)
		}
	}
	return out
}

func Lev(a, b string) int {
	if a == b {
		return 0
	}
	x, y := []rune(a), []rune(b)
	prev := make([]int, len(y)+1)
	cur := make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			d := 1
			if x[i-1] == y[j-1] {
				d = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+d)
		}
		prev, cur = cur, prev
	}
	return prev[len(y)]
}

func Similarity(a, b string) float64 {
	if a == "" && b == "" {
		return 1
	}
	n := max(len([]rune(a)), len([]rune(b)))
	return 1 - float64(Lev(a, b))/float64(n)
}

func WordForms(word string) map[string]bool {
	w := strings.ToLower(word)
	f := map[string]bool{w: true}
	for _, s := range []string{"s", "es", "ed", "d", "ing", "er", "ly"} {
		f[w+s] = true
	}
	r := []rune(w)
	n := len(r)
	if n > 2 && r[n-1] == 'y' {
		b := string(r[:n-1])
		f[b+"ies"], f[b+"ied"] = true, true
	}
	if n > 0 && r[n-1] == 'e' {
		f[string(r[:n-1])+"ing"] = true
	}
	vowel := func(c rune) bool { return strings.ContainsRune("aeiou", c) }
	if n >= 3 && !strings.ContainsRune("aeiouwxy", r[n-1]) && vowel(r[n-2]) && !vowel(r[n-3]) {
		b := w + string(r[n-1])
		f[b+"ed"], f[b+"ing"] = true, true
	}
	for _, s := range irregular[w] {
		f[s] = true
	}
	return f
}

func ScoreSentence(expected, heard, target string) (int, []Mark) {
	exp, got := Tokens(expected), Tokens(heard)
	n, m := len(exp), len(got)
	if n == 0 {
		return 0, []Mark{}
	}
	forms := map[string]bool{}
	if target != "" {
		forms = WordForms(target)
	}
	same := func(e, g string) bool {
		if forms[e] || len(e) <= 3 {
			return e == g || forms[e] && forms[g]
		}
		return Similarity(e, g) >= 0.8
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			g := 0
			if same(exp[i-1], got[j-1]) {
				g = 1
			}
			dp[i][j] = max(dp[i-1][j], dp[i][j-1], dp[i-1][j-1]+g)
		}
	}
	marks := make([]Mark, n)
	for i, e := range exp {
		marks[i].Word = e
	}
	ok := 0
	for i, j := n, m; i > 0 && j > 0; {
		if same(exp[i-1], got[j-1]) && dp[i][j] == dp[i-1][j-1]+1 {
			marks[i-1].OK = true
			ok++
			i, j = i-1, j-1
		} else if dp[i-1][j] >= dp[i][j-1] {
			i--
		} else {
			j--
		}
	}
	score := pct(ok, n)
	if target != "" {
		has, hit := false, false
		for _, mk := range marks {
			if forms[mk.Word] {
				has = true
				hit = hit || mk.OK
			}
		}
		if has && !hit {
			score = min(score, 59)
		}
	}
	return score, marks
}

func ScoreBest(expected string, alts []string, target string) (int, []Mark, string) {
	best, marks, heard := -1, []Mark{}, ""
	for _, a := range alts {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if s, mk := ScoreSentence(expected, a, target); s > best {
			best, marks, heard = s, mk, a
		}
	}
	return max(best, 0), marks, heard
}

func ScoreWord(target string, alts []string, soundsLike []string) int {
	forms := WordForms(target)
	for _, s := range soundsLike {
		forms[strings.ToLower(s)] = true
	}
	best := 0.0
	for _, a := range alts {
		ts := Tokens(a)
		if len(ts) == 0 {
			ts = []string{""}
		}
		for _, t := range ts {
			if forms[t] {
				return 100
			}
			best = math.Max(best, Similarity(t, strings.ToLower(target)))
		}
	}
	return int(math.RoundToEven(100 * best))
}

func Verdict(score int) (string, string) {
	switch {
	case score >= 85:
		return "ОТЛИЧНО", "green"
	case score >= 60:
		return "ХОРОШО", "amber"
	}
	return "ЕЩЁ РАЗ", "red"
}

func LangTokens(text, lang string) []string {
	t := strings.ToLower(norm.NFC.String(text))
	ws := strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	out := []string{}
	for _, w := range ws {
		if n, err := strconv.Atoi(w); digits(w) && err == nil && n <= 20 && numbers[lang] != nil {
			out = append(out, strings.Split(numbers[lang][n], "-")...)
		} else {
			out = append(out, w)
		}
	}
	return out
}

func strip(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, s)
}

// Fold убирает диакритику.
func Fold(w string) string {
	w = strings.NewReplacer("ß", "ss", "œ", "oe", "æ", "ae").Replace(w)
	return strip(norm.NFD.String(w))
}

// FoldKey — _fold из api_language_learning.
func FoldKey(v string) string {
	return strings.ReplaceAll(strip(norm.NFKD.String(strings.ToLower(strings.TrimSpace(v)))), "ß", "ss")
}

func langSame(a, b string) bool {
	a, b = Fold(a), Fold(b)
	return a == b || min(len([]rune(a)), len([]rune(b))) > 3 && Similarity(a, b) >= 0.8
}

func LangSentence(expected, heard, lang string) (int, []Mark) {
	exp, got := LangTokens(expected, lang), LangTokens(heard, lang)
	n, m := len(exp), len(got)
	if n == 0 {
		return 0, []Mark{}
	}
	best := make([][]int, n+1)
	step := make([][][2]int, n+1)
	for i := range best {
		best[i] = make([]int, m+1)
		step[i] = make([][2]int, m+1)
	}
	moves := [][3]int{{1, 0, 0}, {0, 1, 0}, {1, 1, 1}, {1, 2, 1}, {2, 1, 2}}
	for i := 0; i <= n; i++ {
		for j := 0; j <= m; j++ {
			for _, mv := range moves {
				di, dj, g := mv[0], mv[1], mv[2]
				if di > i || dj > j {
					continue
				}
				if g > 0 && !langSame(strings.Join(exp[i-di:i], ""), strings.Join(got[j-dj:j], "")) {
					continue
				}
				t := best[i-di][j-dj] + g
				if step[i][j] == [2]int{} || t > best[i][j] {
					best[i][j], step[i][j] = t, [2]int{di, dj}
				}
			}
		}
	}
	marks := make([]Mark, n)
	for i, e := range exp {
		marks[i].Word = e
	}
	ok := 0
	for i, j := n, m; i > 0 || j > 0; {
		s := step[i][j]
		if s[0] > 0 && s[1] > 0 {
			for k := i - s[0]; k < i; k++ {
				marks[k].OK = true
				ok++
			}
		}
		i, j = i-s[0], j-s[1]
	}
	return pct(ok, n), marks
}

func LangBest(expected string, alts []string, lang string) (int, []Mark, string) {
	best, marks, heard := 0, []Mark{}, ""
	for _, a := range alts {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if s, mk := LangSentence(expected, a, lang); heard == "" || s > best {
			best, marks, heard = s, mk, a
		}
	}
	return best, marks, heard
}

func LangWord(target string, alts []string, lang string) (int, string) {
	ws := LangTokens(target, lang)
	if len(ws) != 1 {
		s, _, h := LangBest(target, alts, lang)
		return s, h
	}
	want, best, heard := Fold(ws[0]), 0.0, ""
	for _, a := range alts {
		got := LangTokens(a, lang)
		for i := range got {
			got[i] = Fold(got[i])
		}
		for _, t := range append(got, strings.Join(got, "")) {
			sim := 0.0
			if t != "" {
				sim = Similarity(t, want)
			}
			if heard == "" || sim > best {
				best, heard = sim, a
			}
		}
	}
	return int(math.RoundToEven(100 * best)), heard
}
