package api

import (
	"math"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

// Оценка чтения с фонетическим слоем и строгостью (stamina/english/textutil.py).

func llLetters(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

func llSoundexCode(c byte) byte {
	switch c {
	case 'b', 'f', 'p', 'v':
		return '1'
	case 'c', 'g', 'j', 'k', 'q', 's', 'x', 'z':
		return '2'
	case 'd', 't':
		return '3'
	case 'l':
		return '4'
	case 'm', 'n':
		return '5'
	case 'r':
		return '6'
	}
	return 0
}

func llSoundex(word string) string {
	w := llLetters(word)
	if w == "" {
		return ""
	}
	out := []byte{w[0] - 'a' + 'A'}
	var prev byte
	for i := 1; i < len(w); i++ {
		code := llSoundexCode(w[i])
		if code != 0 {
			if code != prev && len(out) < 4 {
				out = append(out, code)
			}
			prev = code
		} else if w[i] != 'h' && w[i] != 'w' {
			prev = 0
		}
	}
	for len(out) < 4 {
		out = append(out, '0')
	}
	return string(out)
}

var llPhoneGroups = [][2]string{
	{"ew", "U"}, {"oo", "U"}, {"ou", "U"}, {"ow", "O"},
	{"ay", "E"}, {"ai", "E"}, {"ea", "E"}, {"ee", "E"},
	{"ie", "E"}, {"oa", "O"}, {"oi", "O"}, {"oy", "O"},
	{"tch", "C"}, {"ch", "C"}, {"sh", "X"}, {"ph", "F"},
	{"th", "0"}, {"wh", "W"}, {"ck", "K"}, {"qu", "KW"}, {"x", "KS"},
}

func llIn(set string, c byte) bool { return strings.IndexByte(set, c) >= 0 }

func llPhoneKey(text string) string {
	s := llLetters(text)
	for _, g := range llPhoneGroups {
		s = strings.ReplaceAll(s, g[0], g[1])
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		soft := i+1 < len(s) && llIn("eiy", s[i+1])
		var p byte
		switch c {
		case 'a', 'e', 'i', 'o', 'u':
			if len(out) > 0 && llIn("AEIOU", out[len(out)-1]) {
				continue
			}
			p = c - 'a' + 'A'
		case 'y':
			p = 'I'
			if i == 0 || llIn("aeiou", s[i-1]) {
				p = 'J'
			}
		case 'c':
			p = 'K'
			if soft {
				p = 'S'
			}
		case 'g':
			p = 'G'
			if soft {
				p = 'J'
			}
		case 'b', 'p':
			p = 'B'
		case 'd', 't':
			p = 'T'
		case 'k', 'q':
			p = 'K'
		case 's', 'z':
			p = 'S'
		case 'h':
			continue
		default:
			p = c
			if c >= 'a' && c <= 'z' {
				p = c - 'a' + 'A'
			}
		}
		out = append(out, p)
	}
	if len(out) > 1 && out[len(out)-1] == 'E' {
		out = out[:len(out)-1]
	}
	clean := out[:0]
	for _, p := range out {
		if len(clean) == 0 || clean[len(clean)-1] != p {
			clean = append(clean, p)
		}
	}
	return string(clean)
}

func llPhoneSim(a, b string) float64 { return speech.Similarity(llPhoneKey(a), llPhoneKey(b)) }

func llSubsequence(needle, hay string) bool {
	i := 0
	for j := 0; j < len(hay) && i < len(needle); j++ {
		if hay[j] == needle[i] {
			i++
		}
	}
	return i == len(needle)
}

func llPick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

func llMatch(e, g string, forms map[string]bool, level string) bool {
	if e == g || forms[e] && forms[g] {
		return true
	}
	if level == "strict" {
		return false
	}
	soft := level == "soft"
	if forms[e] {
		if len(e) >= 3 && llPhoneSim(e, g) >= llPick(soft, 0.52, 0.60) {
			return true
		}
		if len(e) >= 3 && g != "" && strings.HasPrefix(e, g) {
			return true
		}
		return soft && len(e) >= 2 && speech.Similarity(e, g) >= 0.66
	}
	if len(e) <= 2 || len(g) <= 2 {
		return false
	}
	if speech.Similarity(e, g) >= llPick(soft, 0.70, 0.80) {
		return true
	}
	if llSoundex(e) == llSoundex(g) {
		return true
	}
	return llPhoneSim(e, g) >= llPick(soft, 0.62, 0.72)
}

func llScorePassage(expected, heard, target, level string) int {
	exp, got := speech.Tokens(expected), speech.Tokens(heard)
	n, m := len(exp), len(got)
	if n == 0 {
		return 0
	}
	if level != "soft" && level != "strict" {
		level = "normal"
	}
	target = strings.ToLower(target)
	forms := map[string]bool{}
	if target != "" {
		forms = speech.WordForms(target)
	}
	match := make([][]bool, n)
	for i := range exp {
		match[i] = make([]bool, m)
		for j := range got {
			match[i][j] = llMatch(exp[i], got[j], forms, level)
		}
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			dp[i][j] = max(dp[i-1][j], dp[i][j-1], dp[i-1][j-1]+b2i(match[i-1][j-1]))
		}
	}
	ok := 0
	hasTarget, targetOK, exact := false, false, false
	for _, e := range exp {
		hasTarget = hasTarget || forms[e]
	}
	for i, j := n, m; i > 0 && j > 0; {
		if match[i-1][j-1] && dp[i][j] == dp[i-1][j-1]+1 {
			ok++
			if forms[exp[i-1]] {
				targetOK = true
				exact = exact || forms[got[j-1]]
			}
			i, j = i-1, j-1
		} else if dp[i-1][j] >= dp[i][j-1] {
			i--
		} else {
			j--
		}
	}
	score := int(math.RoundToEven(100 * float64(ok) / float64(n)))
	if tp := llPhoneKey(target); hasTarget && !targetOK && len(tp) >= 2 {
		targetOK = llSubsequence(tp, llPhoneKey(heard))
	}
	if hasTarget {
		if !targetOK {
			score = min(score, 59)
		} else if !exact {
			score = min(score, map[string]int{"normal": 88, "soft": 92, "strict": 80}[level])
		}
	}
	if level != "strict" {
		normal := level == "normal"
		whole := llPhoneSim(expected, heard)
		floor := llPick(normal, 84, 88)
		if hasTarget {
			if targetOK && whole >= llPick(normal, 0.70, 0.62) {
				score = max(score, floor)
			}
		} else if whole >= llPick(normal, 0.86, 0.78) {
			score = max(score, floor)
		}
	}
	return score
}
