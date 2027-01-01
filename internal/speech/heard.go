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

func alike(e, g string) bool {
	if e == g {
		return true
	}
	if len(e) <= 2 || len(g) <= 2 { // короткие служебные слова — только точно
		return false
	}
	return Similarity(e, g) >= .8 || soundex(e) == soundex(g) || Similarity(phoneKey(e), phoneKey(g)) >= .72
}

// ScoreHeard — доля слов образца, прозвучавших по порядку, %.
func ScoreHeard(expected, heard string) int {
	exp, got := Tokens(expected), Tokens(heard)
	if len(exp) == 0 {
		return 0
	}
	prev := make([]int, len(got)+1)
	for _, e := range exp {
		cur := make([]int, len(got)+1)
		for j, g := range got {
			hit := 0
			if alike(e, g) {
				hit = 1
			}
			cur[j+1] = max(prev[j+1], cur[j], prev[j]+hit)
		}
		prev = cur
	}
	score := pct(prev[len(got)], len(exp))
	if Similarity(phoneKey(expected), phoneKey(heard)) >= .86 { // фраза прозвучала целиком, слова разошлись лишь на слух
		score = max(score, 84)
	}
	return score
}
