package textproc

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PDFResult — текст выбранных страниц PDF.
type PDFResult struct {
	Text                    string
	TotalPages, First, Last int
	Scanned                 bool
	Removed                 map[string]int
}

const (
	pdfScannedChars = 25
	pdfPageBreak    = "\x00page"
	pdfSentEnd      = ".!?…:;»\"”)"
)

var (
	pdfLig = map[rune]string{
		'\ufb00': "ff", '\ufb01': "fi", '\ufb02': "fl", '\ufb03': "ffi", '\ufb04': "ffl",
		'\ufb05': "st", '\ufb06': "st", '\u00ad': "", '\u200b': "", '\ufeff': "",
		'\u00a0': " ", '\u2009': " ", '\u202f': " ",
	}
	pdfPageNum = regexp.MustCompile(`(?i)^[` + txWS + `]*(?:[-–—][` + txWS + `]*)?(?:(?:стр\.?|с\.|page|p\.|seite|сторінка)[` + txWS + `]*)?\p{Nd}{1,4}` +
		`(?:[` + txWS + `]*(?:/|of|из|von|з)[` + txWS + `]*\p{Nd}{1,4})?(?:[` + txWS + `]*[-–—])?[` + txWS + `]*$`)
	pdfSpaces = regexp.MustCompile(` {2,}`)
)

func pdfFixChars(s string) string {
	s = strings.ReplaceAll(txNewlines(s), "\t", " ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if rep, ok := pdfLig[r]; ok {
			b.WriteString(rep)
			continue
		}
		if r < 0x20 && r != '\n' || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func pdfNorm(line string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return -1
		}
		return r
	}, txLower(line))
	return strings.Join(txFields(s), " ")
}

func pdfLines(pages []string) [][]string {
	out := make([][]string, len(pages))
	for i, p := range pages {
		out[i] = strings.Split(pdfFixChars(p), "\n")
	}
	return out
}

func pdfStripHeaders(pages, context [][]string) ([][]string, int, int) {
	nums, heads := 0, 0
	cleaned := make([][]string, len(pages))
	for i, lines := range pages {
		keep := []string{}
		for j, ln := range lines {
			if (j < 3 || j >= len(lines)-3) && pdfPageNum.MatchString(ln) {
				nums++
				continue
			}
			keep = append(keep, ln)
		}
		cleaned[i] = keep
	}
	sample := append([][]string(nil), cleaned...)
	for _, pg := range context {
		var keep []string
		for _, x := range pg {
			if !pdfPageNum.MatchString(x) {
				keep = append(keep, x)
			}
		}
		sample = append(sample, keep)
	}
	if len(sample) < 3 {
		return cleaned, nums, heads
	}
	cnt := map[string]int{}
	for _, lines := range sample {
		edge := map[string]bool{}
		for j, x := range lines {
			if (j < 2 || j >= len(lines)-2) && txStrip(x) != "" {
				edge[pdfNorm(x)] = true
			}
		}
		for k := range edge {
			cnt[k]++
		}
	}
	limit := max(2, float64(len(sample))*0.4)
	rep := map[string]bool{}
	for k, v := range cnt {
		if float64(v) >= limit && txLen(k) < 120 {
			rep[k] = true
		}
	}
	if len(rep) == 0 {
		return cleaned, nums, heads
	}
	out := make([][]string, len(cleaned))
	for i, lines := range cleaned {
		keep := []string{}
		for j, ln := range lines {
			if (j < 2 || j >= len(lines)-2) && rep[pdfNorm(ln)] {
				heads++
				continue
			}
			keep = append(keep, ln)
		}
		out[i] = keep
	}
	return out, nums, heads
}

func pdfEnds(s, set string) bool { return s != "" && strings.ContainsRune(set, txLast(s)) }

func pdfLetter(r rune) bool { return txWord(r) && !unicode.IsDigit(r) }

// pdfHyphen ищет «слово-» в конце строки.
func pdfHyphen(cur string) (start int, word, mark string, ok bool) {
	last, n := utf8.DecodeLastRuneInString(cur)
	if last != '-' && last != '\u00ad' {
		return
	}
	end := len(cur) - n
	mark = cur[end:]
	if end > 0 && cur[end-1] == ' ' {
		end--
	}
	start = end
	for start > 0 {
		r, k := utf8.DecodeLastRuneInString(cur[:start])
		if !pdfLetter(r) {
			break
		}
		start -= k
	}
	if start == end {
		return 0, "", "", false
	}
	return start, cur[start:end], mark, true
}

func pdfParagraphs(lines []string) string {
	norm := make([]string, len(lines))
	var lengths []int
	for i, ln := range lines {
		norm[i] = pdfSpaces.ReplaceAllString(strings.TrimRightFunc(ln, txSpace), " ")
		if n := txLen(txStrip(norm[i])); n > 20 {
			lengths = append(lengths, n)
		}
	}
	width := 60.0
	if n := len(lengths); n > 0 {
		sort.Ints(lengths)
		width = float64(lengths[n/2])
		if n%2 == 0 {
			width = float64(lengths[n/2-1]+lengths[n/2]) / 2
		}
	}
	var paras []string
	var cur []byte
	flush := func() {
		paras = append(paras, string(cur))
		cur = cur[:0]
	}
	for _, raw := range norm {
		if raw == pdfPageBreak {
			continue
		}
		ln := txStrip(raw)
		if ln == "" {
			if len(cur) > 0 {
				flush()
			}
			continue
		}
		first := txFirst(ln)
		indent := raw[0] == ' '
		dialogue := strings.ContainsRune("—–-•", first) && (len(cur) == 0 || cur[len(cur)-1] != '-')
		if len(cur) > 0 && (indent || dialogue) {
			flush()
		}
		n := float64(txLen(ln))
		if len(cur) == 0 && n < width*0.7 && unicode.IsUpper(first) && !pdfEnds(ln, pdfSentEnd+",-") && len(txFields(ln)) <= 8 {
			paras = append(paras, ln)
			continue
		}
		if len(cur) == 0 {
			cur = append(cur, ln...)
		} else {
			joined := false
			if r, _ := utf8.DecodeLastRune(cur); (r == '-' || r == '\u00ad') && unicode.IsLower(first) {
				if st, word, mark, ok := pdfHyphen(string(cur)); ok {
					e := 0
					for e < len(ln) {
						r, k := utf8.DecodeRuneInString(ln[e:])
						if !pdfLetter(r) {
							break
						}
						e += k
					}
					if e > 0 {
						cur = append(cur[:st], txJoinHyphenated(word, ln[:e], mark)+ln[e:]...)
					} else {
						cur = append(cur[:st+len(word)], ln...)
					}
					joined = true
				}
			}
			if !joined {
				cur = append(append(cur, ' '), ln...)
			}
		}
		if pdfEnds(ln, pdfSentEnd) && n < width*0.75 {
			flush()
		}
	}
	if len(cur) > 0 {
		flush()
	}
	out := paras[:0]
	for _, p := range paras {
		if p = txStrip(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

func pdfClean(raw, context []string) (string, map[string]int) {
	pages, nums, heads := pdfStripHeaders(pdfLines(raw), pdfLines(context))
	var lines []string
	for _, pg := range pages {
		for len(pg) > 0 && txStrip(pg[0]) == "" {
			pg = pg[1:]
		}
		for len(pg) > 0 && txStrip(pg[len(pg)-1]) == "" {
			pg = pg[:len(pg)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, pdfPageBreak)
		}
		lines = append(lines, pg...)
	}
	return pdfParagraphs(lines), map[string]int{"page_numbers": nums, "headers": heads}
}

// LoadPDF извлекает и чистит текст страниц first..last (с 1; last=0 — до конца).
func LoadPDF(raw []byte, first, last int) (res PDFResult, err error) {
	defer func() {
		if recover() != nil {
			res, err = PDFResult{}, errPDF
		}
	}()
	d, err := pdfOpen(raw)
	if err != nil {
		return PDFResult{}, err
	}
	all := d.pages()
	if len(all) == 0 && d.crypt == nil && d.dict(d.dict(d.trailer["Root"])["Pages"]) == nil {
		d.rebuild()
		if d.trailer == nil {
			return PDFResult{}, errPDF
		}
		all = d.pages()
	}
	total := len(all)
	extract := func(a, b int) []string {
		if b == 0 {
			b = total
		} else {
			b = min(b, total)
		}
		a = max(1, min(a, max(b, 1)))
		var out []string
		size := 0
		for i := a - 1; i < b; i++ {
			s := d.pageText(all[i])
			size += len(s)
			if d.over || size > 64<<20 {
				d.over = true
				return out
			}
			out = append(out, s)
		}
		return out
	}
	pages := extract(first, last)
	if d.over {
		return PDFResult{}, errPDFLimit
	}
	chars := 0
	for _, p := range pages {
		chars += txLen(txStrip(p))
	}
	f := max(1, first)
	lst := f + len(pages) - 1
	res = PDFResult{TotalPages: total, First: f, Last: lst, Removed: map[string]int{}}
	if len(pages) == 0 || float64(chars)/float64(len(pages)) < pdfScannedChars {
		res.Scanned = true
		return res, nil
	}
	var context []string
	if len(pages) < 6 && total > len(pages) {
		a, b := max(1, f-3), min(total, lst+3)
		for i, p := range extract(a, b) {
			if n := a + i; n < f || n > lst {
				context = append(context, p)
			}
		}
		if d.over {
			return PDFResult{}, errPDFLimit
		}
	}
	res.Text, res.Removed = pdfClean(pages, context)
	return res, nil
}
