package api

import (
	"mime"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/speech"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const enASROff = "vosk not installed"

func enASRLang(l string) bool {
	switch l {
	case "en", "de", "es", "fr", "it":
		return true
	}
	return false
}

func enASRStatus(c *ctx) (any, error) {
	lang := c.qs("lang", "en")
	if !enASRLang(lang) {
		return nil, herr(400, "unknown language")
	}
	// client: enASR оценит варианты, которые распознал сам браузер.
	return M{"ok": false, "reason": enASROff, "model": nil, "lang": lang, "client": true}, nil
}

// enASRInput принимает и multipart-форму, и JSON.
func (c *ctx) enASRInput() (M, error) {
	ct, _, _ := mime.ParseMediaType(c.r.Header.Get("Content-Type"))
	if ct != "multipart/form-data" && ct != "application/x-www-form-urlencoded" {
		return c.body()
	}
	var err error
	if ct == "multipart/form-data" {
		err = c.r.ParseMultipartForm(1 << 20)
		if c.r.MultipartForm != nil {
			defer c.r.MultipartForm.RemoveAll()
		}
	} else {
		err = c.r.ParseForm()
	}
	if err != nil {
		return nil, herr(422, "invalid form")
	}
	out := M{}
	for k, vs := range c.r.PostForm {
		if len(vs) == 0 {
			continue
		}
		switch k {
		case "alternatives":
			if len(vs) == 1 && strings.HasPrefix(strings.TrimSpace(vs[0]), "[") {
				out[k] = parseAny(vs[0], []any{vs[0]})
			} else {
				out[k] = arr(vs)
			}
		default:
			out[k] = vs[0]
		}
	}
	return out, nil
}

// enASR оценивает варианты распознавания от клиента; серверной модели нет.
func enASR(c *ctx) (any, error) {
	in, err := c.enASRInput()
	if err != nil {
		return nil, err
	}
	lang := getS(in, "lang", "en")
	if !enASRLang(lang) {
		return nil, herr(400, "unknown language")
	}
	raw, has := in["alternatives"]
	if !has || raw == nil {
		return nil, herr(503, enASROff)
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, herr(422, "invalid alternatives")
	}
	expected, ok := in["expected"].(string)
	if !ok {
		return nil, herr(422, "invalid expected")
	}
	expected = cut(expected, 2000)
	alts := []string{}
	seen := map[string]bool{}
	for _, v := range list {
		a := cut(strings.TrimSpace(str(v)), 2000)
		if k := strings.ToLower(a); a != "" && !seen[k] && len(alts) < 10 {
			seen[k] = true
			alts = append(alts, a)
		}
	}
	mode := getS(in, "mode", "sentence")
	var wid int64
	if v := in["word_id"]; v != nil && str(v) != "" {
		n, err := strconv.ParseInt(str(v), 10, 64)
		if err != nil {
			return nil, herr(422, "invalid word_id")
		}
		wid = n
	}
	var like []string
	if s, ok := in["sounds_like"].(string); ok {
		like = strings.Split(s, ",")
	} else {
		like = strList(in["sounds_like"])
	}
	var sounds []string
	for _, s := range like {
		if s = strings.TrimSpace(s); s != "" {
			sounds = append(sounds, s)
		}
	}
	want := strings.TrimSpace(expected)
	var score int
	var marks []speech.Mark
	var heard string
	switch {
	case lang != "en" && mode == "word":
		score, heard = speech.LangWord(expected, alts, lang)
		marks = []speech.Mark{{Word: want, OK: score >= 80}}
	case lang != "en":
		score, marks, heard = speech.LangBest(expected, alts, lang)
	case mode == "word":
		forms := speech.WordForms(want)
		if len(alts) > 0 {
			heard = alts[0]
		}
	find:
		for _, a := range alts {
			for _, t := range speech.Tokens(a) {
				if forms[t] {
					heard = a
					break find
				}
			}
		}
		score = speech.ScoreWord(want, alts, sounds)
		marks = []speech.Mark{{Word: want, OK: score >= 80}}
	default:
		score, marks, heard = speech.ScoreBest(expected, alts, strings.TrimSpace(str(in["target_word"])))
	}
	xp := enSpeechXP(score)
	// Текст прислал клиент, поэтому в журнале оценка не считается проверенной сервером.
	if lang == "en" {
		if _, _, err := c.enRecordSpeech(wid, "speaking", score, false); err != nil {
			return nil, err
		}
	} else if c.pid() != 0 {
		if err := c.addPilotXP(xp); err != nil {
			return nil, err
		}
		if _, err := c.log(store.StudyEvent{Section: "speaking", Lang: lang, Score: store.Int(score), OK: store.Bool(score >= 60)}); err != nil {
			return nil, err
		}
	}
	ms := make([]M, 0, len(marks))
	for _, m := range marks {
		ms = append(ms, M{"word": m.Word, "ok": m.OK})
	}
	var fail any
	if heard == "" {
		fail = "empty"
		if len(alts) == 0 {
			fail = "no-words"
		}
	}
	label, color := speech.Verdict(score)
	return M{
		"ok": true, "engine": "client", "lang": lang, "mode": mode, "passed": score >= 80, "need": 80,
		"transcript": heard, "alternatives": alts, "score": score, "marks": ms, "error": fail,
		"verdict": label, "color": color, "xp": xp,
	}, nil
}
