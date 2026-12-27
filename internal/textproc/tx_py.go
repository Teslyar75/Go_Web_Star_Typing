package textproc

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Помощники для совпадения со строковыми операциями Python.

func txSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

func txStrip(s string) string { return strings.TrimFunc(s, txSpace) }

func txFields(s string) []string { return strings.FieldsFunc(s, txSpace) }

func txLen(s string) int { return utf8.RuneCountInString(s) }

func txLower(s string) string {
	if strings.ContainsAny(s, "İΣ") {
		return cases.Lower(language.Und).String(s)
	}
	return strings.ToLower(s)
}

// txWord — [^\W_] в Python.
func txWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// txDigit — str.isdigit().
func txDigit(r rune) bool {
	if unicode.IsDigit(r) {
		return true
	}
	switch {
	case r == 0xb2, r == 0xb3, r == 0xb9, r >= 0x2070 && r <= 0x2079 && r != 0x2071 && r != 0x2072 && r != 0x2073,
		r >= 0x2080 && r <= 0x2089, r >= 0x2460 && r <= 0x2468, r >= 0x2474 && r <= 0x247c,
		r >= 0x2488 && r <= 0x2490, r == 0x24ea, r >= 0x24f5 && r <= 0x24fd, r == 0x24ff,
		r >= 0x2776 && r <= 0x277e, r >= 0x2780 && r <= 0x2788, r >= 0x278a && r <= 0x2792,
		r >= 0x1369 && r <= 0x1371, r == 0x19da:
		return true
	}
	return false
}

func txFirst(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func txLast(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func txSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}
