package speech

import (
	"regexp"
	"strings"
)

// Сверка услышанного с образцом по звучанию — score_sentence десктопа с обычной строгостью и без изучаемого слова.
// ScoreSentence сравнивает только буквы; здесь ещё soundex и грубый звуковой ключ.

var (
	notLatin = regexp.MustCompile(`[^a-z]`)
	groups   = [][2]string{{"ew", "U"}, {"oo", "U"}, {"ou", "U"}, {"ow", "O"}, {"ay", "E"}, {"ai", "E"}, {"ea", "E"}, {"ee", "E"}, {"ie", "E"}, {"oa", "O"}, {"oi", "O"}, {"oy", "O"},
		{"tch", "C"}, {"ch", "C"}, {"sh", "X"}, {"ph", "F"}, {"th", "0"}, {"wh", "W"}, {"ck", "K"}, {"qu", "KW"}, {"x", "KS"}}
	soundexCode = map[byte]byte{'b': '1', 'f': '1', 'p': '1', 'v': '1', 'c': '2', 'g': '2', 'j': '2', 'k': '2', 'q': '2', 's': '2', 'x': '2', 'z': '2', 'd': '3', 't': '3', 'l': '4', 'm': '5', 'n': '5', 'r': '6'}
	plainKey    = map[byte]string{'b': "B", 'p': "B", 'f': "F", 'v': "V", 'd': "T", 't': "T", 'k': "K", 'q': "K", 's': "S", 'z': "S", 'h': ""}
)

func soundex(word string) string {
	w := notLatin.ReplaceAllString(strings.ToLower(word), "")
	if w == "" {
		return ""
	}
	out, prev := []byte{}, byte(0)
	for i := 1; i < len(w); i++ {
		if code := soundexCode[w[i]]; code != 0 {
			if code != prev && len(out) < 3 {
				out = append(out, code)
			}
			prev = code
		} else if w[i] != 'h' && w[i] != 'w' {
			prev = 0
		}
	}
	return (strings.ToUpper(w[:1]) + string(out) + "000")[:4]
}

func phoneKey(text string) string {
	s := notLatin.ReplaceAllString(strings.ToLower(text), "")
	for _, g := range groups {
		s = strings.ReplaceAll(s, g[0], g[1])
	}
	in := func(i int, of string) bool { return i >= 0 && i < len(s) && strings.IndexByte(of, s[i]) >= 0 }
	out := []string{}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case in(i, "aeiou"):
			if len(out) == 0 || !strings.Contains("AEIOU", out[len(out)-1]) {
				out = append(out, strings.ToUpper(s[i:i+1]))
			}
		case c == 'y':
			if i == 0 || in(i-1, "aeiou") {
				out = append(out, "J")
			} else {
				out = append(out, "I")
			}
		case c == 'c':
			if in(i+1, "eiy") {
				out = append(out, "S")
			} else {
				out = append(out, "K")
			}
		case c == 'g':
			if in(i+1, "eiy") {
				out = append(out, "J")
			} else {
				out = append(out, "G")
			}
		default:
			k, ok := plainKey[c]
			if !ok {
				k = strings.ToUpper(s[i : i+1])
			}
			if k != "" {
				out = append(out, k)
			}
		}
	}
	if len(out) > 1 && out[len(out)-1] == "E" { // немое e на конце
		out = out[:len(out)-1]
	}
	clean := ""
	for _, p := range out {
		if !strings.HasSuffix(clean, p) {
			clean += p
		}
	}
	return clean
}

// alike — засчитано ли слово; forms — формы изучаемого слова: к нему мягче, это опора задания.
func alike(e, g string, forms map[string]bool) bool {
	if e == g || forms[e] && forms[g] {
		return true
	}
	if forms[e] {
		return len(e) >= 3 && (Similarity(phoneKey(e), phoneKey(g)) >= .6 || g != "" && strings.HasPrefix(e, g))
	}
	if len(e) <= 2 || len(g) <= 2 { // короткие служебные слова — только точно
		return false
	}
	return Similarity(e, g) >= .8 || soundex(e) == soundex(g) || Similarity(phoneKey(e), phoneKey(g)) >= .72
}

func subsequence(needle, hay string) bool {
	i := 0
	for j := 0; j < len(hay) && i < len(needle); j++ {
		if hay[j] == needle[i] {
			i++
		}
	}
	return i == len(needle)
}

// ScoreHeard — доля слов образца, прозвучавших по порядку, %. target — слово, без которого смысл потерян; пусто — такого нет.
func ScoreHeard(expected, heard, target string) int {
	exp, got := Tokens(expected), Tokens(heard)
	n, m := len(exp), len(got)
	if n == 0 {
		return 0
	}
	forms := map[string]bool{}
	if target = strings.ToLower(target); target != "" {
		forms = WordForms(target)
	}
	dp := make([][]int, n+1)
	dp[0] = make([]int, m+1)
	for i, e := range exp {
		dp[i+1] = make([]int, m+1)
		for j, g := range got {
			hit := 0
			if alike(e, g, forms) {
				hit = 1
			}
			dp[i+1][j+1] = max(dp[i][j+1], dp[i+1][j], dp[i][j]+hit)
		}
	}
	score, has, exact, near := pct(dp[n][m], n), false, false, false
	for _, e := range exp {
		has = has || forms[e]
	}
	for i, j := n, m; i > 0 && j > 0; {
		e, g := exp[i-1], got[j-1]
		if alike(e, g, forms) && dp[i][j] == dp[i-1][j-1]+1 {
			if forms[e] {
				exact = exact || forms[g]
				near = near || !forms[g]
			}
			i, j = i-1, j-1
		} else if dp[i-1][j] >= dp[i][j-1] {
			i--
		} else {
			j--
		}
	}
	whole := Similarity(phoneKey(expected), phoneKey(heard))
	if !has {
		if whole >= .86 { // фраза прозвучала целиком, слова разошлись лишь на слух
			score = max(score, 84)
		}
		return score
	}
	ok := exact || near
	if key := phoneKey(target); !ok && len(key) >= 2 { // слово могло слиться с соседними
		ok = subsequence(key, phoneKey(heard))
	}
	if !ok {
		return min(score, 59)
	}
	if !exact {
		score = min(score, 88)
	}
	if whole >= .7 {
		score = max(score, 84)
	}
	return score
}
