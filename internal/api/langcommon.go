package api

import (
	"hash/crc32"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
)

// lang — язык из {code} и его словарь.
func (c *ctx) lang() (*content.Language, *content.Vocab, error) {
	code := c.param("code")
	l := content.Lang(code)
	if l == nil {
		return nil, nil, herr(404, "unknown learning language")
	}
	return l, content.Dict(code), nil
}

func wordID(slug string) int { return int(crc32.ChecksumIEEE([]byte(slug)) & 0x7FFFFFFF) }

func findWord(v *content.Vocab, needle string) *content.Word {
	slug := strings.TrimSpace(needle)
	if w := v.Word(slug); w != nil {
		return w
	}
	if f := v.Search(slug); len(f) > 0 {
		return f[0]
	}
	low := speech.FoldKey(slug)
	for _, w := range v.Words {
		if speech.FoldKey(w.Slug) == low {
			return w
		}
	}
	return nil
}

func (c *ctx) wordJSON(w *content.Word, known, worked map[string]bool) M {
	ru, en := w.Tr["ru"], w.Tr["en"]
	gloss := ru
	if c.uiLang() == "en" && len(en) > 0 || len(ru) == 0 {
		gloss = en
	}
	ex := []M{}
	for _, e := range w.Ex {
		ex = append(ex, M{"en": e[0], "text": e[0], "ru": e[1], "translation": e[1], "context": e[0], "context_ru": e[1]})
	}
	first := [2]string{}
	if len(w.Ex) > 0 {
		first = w.Ex[0]
	}
	sets := []string{}
	if w.Band != "" {
		sets = append(sets, w.Band)
	}
	return M{
		"id": wordID(w.Slug), "slug": w.Slug, "word": w.Lemma,
		"translation": strings.Join(gloss, "; "), "ru": strings.Join(ru, "; "),
		"example": first[0], "example_ru": first[1],
		"ipa": w.IPA, "respelling": w.Resp, "pos": w.Pos, "rank": w.Rank,
		"cefr": w.CEFR, "difficulty": w.CEFR, "definition": "", "notes": []any{}, "guide": "",
		"known": known[w.Slug], "worked": worked[wordKey(w.Slug)], "wh_state": "",
		"sentences": ex, "sets": sets,
	}
}

func marksJSON(ms []speech.Mark) [][]any {
	out := [][]any{}
	for _, m := range ms {
		out = append(out, []any{m.Word, m.OK})
	}
	return out
}
