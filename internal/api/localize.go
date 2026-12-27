package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	locPath   = regexp.MustCompile(`^/api/(?:english(?:/|$)|languages/(\w\w)(?:/|$)|typing-cards/(\w\w)$)`)
	locCode   = regexp.MustCompile(`^[a-z]{2}$`)
	locFields = []string{"translation", "ru", "example_ru", "context_ru", "meaning_ru", "base_ru"}
	locMu     sync.Mutex
	locQuiet  time.Time
	locFails  int
	locOut    = map[string]bool{}
)

const locPage = 60

type locJob struct{ src, text string }

func init() {
	on("POST", "/api/localize", func(c *ctx) (any, error) {
		if _, err := c.me(); err != nil {
			return nil, err
		}
		var b struct {
			Study *string  `json:"study"`
			Dst   string   `json:"dst"`
			Texts []string `json:"texts"`
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		study := "en"
		if b.Study != nil {
			study = *b.Study
		}
		if !locCode.MatchString(study) || !locCode.MatchString(b.Dst) || b.Texts == nil || len(b.Texts) > locPage {
			return nil, herr(422, "invalid localize request")
		}
		dst := b.Dst
		if !strings.Contains(" ru uk en de es fr it ", " "+dst+" ") {
			dst = ""
		}
		return M{"tr": c.localizeTexts(b.Texts, study, dst)}, nil
	})
}

func locSource(t string) string {
	for _, r := range t {
		if r >= 'А' && r <= 'я' || r == 'Ё' || r == 'ё' {
			return "ru"
		}
	}
	return "en"
}

func locDigest(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func locOffline() bool {
	switch strings.ToLower(os.Getenv("TRANSLATE_OFFLINE")) {
	case "1", "true", "yes":
		return true
	}
	locMu.Lock()
	defer locMu.Unlock()
	return time.Now().Before(locQuiet)
}

func locSeen(dst, t string) bool {
	locMu.Lock()
	defer locMu.Unlock()
	return locOut[dst+"\x00"+t]
}

func locRemember(dst, t string) {
	locMu.Lock()
	defer locMu.Unlock()
	if len(locOut) > 100_000 {
		clear(locOut)
	}
	locOut[dst+"\x00"+t] = true
}

func (c *ctx) locCached(jobs []locJob, dst string) map[locJob]string {
	out := map[locJob]string{}
	by := map[string]locJob{}
	var digests []any
	seen := map[string]bool{}
	for _, j := range jobs {
		d := locDigest(j.text)
		by[d+j.src] = j
		if !seen[d] {
			seen[d] = true
			digests = append(digests, d)
		}
	}
	for i := 0; i < len(digests); i += 400 {
		part := digests[i:min(len(digests), i+400)]
		rows, err := c.rows(`SELECT digest, src_lang, text FROM translations WHERE dst_lang=? AND digest IN (`+placeholders(len(part))+`)`, append([]any{dst}, part...)...)
		if err != nil {
			return out
		}
		for _, r := range rows {
			j, ok := by[str(r["digest"])+str(r["src_lang"])]
			t := str(r["text"])
			if ok && t != "" && !strings.HasPrefix(t, "["+dst+"] ") {
				out[j] = t
			}
		}
	}
	return out
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

var locGoogle = func(cx context.Context, text, src, dst string) (string, error) {
	u := "https://translate.googleapis.com/translate_a/single?client=gtx&dt=t&sl=" + src + "&tl=" + dst + "&q=" + url.QueryEscape(text)
	req, err := http.NewRequestWithContext(cx, "GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errors.New(resp.Status)
	}
	var data []any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data); err != nil || len(data) == 0 {
		return "", errors.New("bad translate response")
	}
	var b strings.Builder
	for _, p := range arr(data[0]) {
		if ps := arr(p); len(ps) > 0 {
			b.WriteString(str(ps[0]))
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", errors.New("empty google")
	}
	return out, nil
}

func locLines(cx context.Context, lines []string, src, dst string) ([]string, error) {
	res, err := locGoogle(cx, strings.Join(lines, "\n"), src, dst)
	if err != nil {
		return nil, err
	}
	got := strings.Split(res, "\n")
	ok := len(got) == len(lines)
	for i := range got {
		got[i] = strings.TrimSpace(got[i])
		ok = ok && got[i] != ""
	}
	if ok {
		return got, nil
	}
	if len(lines) == 1 {
		return []string{strings.Join(got, " ")}, nil
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		t, err := locGoogle(cx, l, src, dst)
		if err != nil {
			return nil, err
		}
		out[i] = strings.ReplaceAll(t, "\n", " ")
	}
	return out, nil
}

func (c *ctx) locFetch(jobs []locJob, dst string) map[locJob]string {
	out := map[locJob]string{}
	cx, cancel := context.WithTimeout(c, 4*time.Second)
	defer cancel()
	var srcs []string
	groups := map[string][]locJob{}
	for _, j := range jobs {
		if groups[j.src] == nil {
			srcs = append(srcs, j.src)
		}
		groups[j.src] = append(groups[j.src], j)
	}
outer:
	for _, src := range srcs {
		g := groups[src]
		for len(g) > 0 {
			if locOffline() || cx.Err() != nil {
				break outer
			}
			n, size := 0, 0
			for n < len(g) && n < 40 && (n == 0 || size+rlen(g[n].text) <= 1500) {
				size += rlen(g[n].text)
				n++
			}
			lines := make([]string, n)
			for i := range lines {
				lines[i] = strings.Join(strings.FieldsFunc(g[i].text, unicode.IsSpace), " ")
			}
			got, err := locLines(cx, lines, src, dst)
			locMu.Lock()
			if err != nil {
				locFails++
				locQuiet = time.Now().Add(min(60*time.Second, 2*time.Second<<min(locFails-1, 5)))
				locMu.Unlock()
				break outer
			}
			locFails = 0
			locMu.Unlock()
			for i, t := range got {
				j := g[i]
				out[j] = t
				_ = c.exec(`INSERT OR IGNORE INTO translations(digest, src_lang, dst_lang, text, created_at) VALUES(?,?,?,?,?)`, locDigest(j.text), j.src, dst, t, nowStamp())
			}
			g = g[n:]
		}
	}
	return out
}

func (c *ctx) localizeTexts(texts []string, study, dst string) map[string]string {
	out := map[string]string{}
	seen := map[string]bool{}
	var jobs []locJob
	for _, t := range texts {
		t = cut(strings.TrimSpace(t), 900)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		src := locSource(t)
		if dst == "" || dst == study || src == dst || locSeen(dst, t) {
			out[t] = t
			continue
		}
		jobs = append(jobs, locJob{src, t})
	}
	have := c.locCached(jobs, dst)
	var miss []locJob
	for _, j := range jobs {
		if _, ok := have[j]; !ok && len(miss) < locPage {
			miss = append(miss, j)
		}
	}
	if len(miss) > 0 && !locOffline() {
		for j, t := range c.locFetch(miss, dst) {
			have[j] = t
		}
	}
	for j, t := range have {
		locRemember(dst, t)
		out[j.text] = t
	}
	return out
}

type locSlot struct {
	node  M
	field string
	job   locJob
}

func locSlots(node any, study, dst string, out *[]locSlot) {
	switch n := node.(type) {
	case []any:
		for _, x := range n {
			locSlots(x, study, dst, out)
		}
	case M:
		own := str(n["my_tr"])
		for _, f := range locFields {
			v, ok := n[f].(string)
			if !ok || strings.TrimSpace(v) == "" || own != "" && v == own {
				continue
			}
			if src := locSource(v); src != dst {
				*out = append(*out, locSlot{n, f, locJob{src, cut(strings.TrimSpace(v), 900)}})
			}
		}
		if w, ok := n["word"].(string); ok && w != "" && n["translation"] == "" && truthy(n["slug"]) && own == "" {
			*out = append(*out, locSlot{n, "translation", locJob{study, w}})
		}
		for _, v := range n {
			locSlots(v, study, dst, out)
		}
	}
}

func (c *ctx) localize(data any, study, dst string) bool {
	if dst == "" || dst == study {
		return false
	}
	var slots []locSlot
	locSlots(data, study, dst, &slots)
	if len(slots) == 0 {
		return false
	}
	var jobs []locJob
	seen := map[locJob]bool{}
	for _, s := range slots {
		if !seen[s.job] {
			seen[s.job] = true
			jobs = append(jobs, s.job)
		}
	}
	have := c.locCached(jobs, dst)
	var miss []locJob
	gone := map[locJob]bool{}
	for _, j := range jobs {
		if _, ok := have[j]; !ok {
			miss = append(miss, j)
			gone[j] = true
		}
	}
	if len(miss) > locPage {
		miss = nil
		for _, s := range slots {
			if _, ex := s.node["en"]; gone[s.job] && !ex && len(miss) < locPage {
				miss = append(miss, s.job)
				delete(gone, s.job)
			}
		}
	}
	if len(miss) > 0 && !locOffline() {
		for j, t := range c.locFetch(miss, dst) {
			have[j] = t
		}
	}
	changed := false
	for _, s := range slots {
		if t, ok := have[s.job]; ok {
			s.node[s.field] = t
			locRemember(dst, t)
			if _, ok := s.node["tr_lang"]; ok {
				s.node["tr_lang"] = dst
			}
			changed = true
		}
	}
	return changed
}

// localizeOut переводит учебные поля ответа на язык интерфейса.
func (c *ctx) localizeOut(out any) any {
	dst := c.uiLang()
	if dst == "" {
		return out
	}
	m := locPath.FindStringSubmatch(c.r.URL.Path)
	if m == nil {
		return out
	}
	study := orS(m[1], m[2], "en")
	tasks := strings.Contains(c.r.URL.Path, "/practice/")
	if !tasks && study == dst {
		return out
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out
	}
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return out
	}
	parts := []any{data}
	if tasks {
		if t, ok := obj(data)["tasks"].([]any); ok {
			parts = t
		}
	}
	changed := false
	for _, p := range parts {
		st := study
		if tasks {
			st = orS(obj(p)["lang"], study)
		}
		changed = c.localize(p, st, dst) || changed
	}
	if changed {
		return data
	}
	return out
}
