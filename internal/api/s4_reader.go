package api

import (
	"context"
	"strings"
	"sync"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const s4TrMax = 900

func init() {
	on("GET", "/api/reader/word-tr", s4WordTr)
	on("POST", "/api/reader/word-tr-batch", s4WordTrBatch)
	on("POST", "/api/reader/translate", s4QueueTranslate)
	on("GET", "/api/reader/translate/status", s4TranslateStatus)
	on("GET", "/api/reader/{text_id}/bilingual", s4Bilingual)
}

func s4WordTr(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	text := cut(strings.TrimSpace(c.q("q")), s4TrMax)
	src := orS(c.qs("src", "en"), "en")
	dst := orS(c.qs("dst", "ru"), "ru")
	if text == "" {
		return M{"tr": ""}, nil
	}
	if hit, ok := s4CacheGet(c, text, src, dst); ok {
		return M{"tr": hit}, nil
	}
	tr := qtTranslate(c, text, src, dst)
	if tr != "" {
		_ = s4CachePut(c, text, src, dst, tr)
	}
	return M{"tr": tr}, nil
}

func s4WordTrBatch(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	var body struct {
		Words []string `json:"words"`
		Src   string   `json:"src"`
		Dst   string   `json:"dst"`
	}
	if err := c.bind(&body); err != nil {
		return nil, err
	}
	src, dst := orS(body.Src, "en"), orS(body.Dst, "ru")
	out := map[string]string{}
	seen := map[string]bool{}
	stub := "[" + dst + "] "
	for _, raw := range body.Words {
		key := strings.ToLower(cut(strings.TrimSpace(raw), s4TrMax))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if len(seen) > 80 {
			break
		}
		if hit, ok := s4CacheGet(c, key, src, dst); ok {
			out[key] = hit
			continue
		}
		tr := qtTranslate(c, key, src, dst)
		if tr != "" && !strings.HasPrefix(tr, stub) {
			_ = s4CachePut(c, key, src, dst, tr)
			out[key] = tr
		}
	}
	return M{"tr": out}, nil
}

func s4Bilingual(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	textID, err := c.paramInt("text_id")
	if err != nil {
		return nil, err
	}
	ok, err := c.a.DB.CanRead(c, p.ID, textID)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, herr(404, "text not found")
		}
		return nil, err
	}
	if !ok {
		return nil, herr(404, "text not found")
	}
	offset := max(0, c.qi("offset", 0))
	limit := clamp(c.qi("limit", 100), 1, 800)
	segs, err := c.a.DB.ListSegments(c, textID, offset, limit)
	if err != nil {
		return nil, err
	}
	out := make([]M, 0, len(segs))
	for _, s := range segs {
		tr := s.Translation
		if tr == "" {
			tr = "…"
		}
		out = append(out, M{
			"idx": s.Idx, "para_idx": s.ParaIdx, "original": s.Original,
			"translation": tr, "status": s.Status, "sentence_id": s.Idx,
		})
	}
	return out, nil
}

func s4QueueTranslate(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	var body struct {
		TextID    int64  `json:"text_id"`
		SrcLang   string `json:"src_lang"`
		DstLang   string `json:"dst_lang"`
		Limit     int    `json:"limit"`
		AsyncMode *bool  `json:"async_mode"`
	}
	if err := c.bind(&body); err != nil {
		return nil, err
	}
	src, dst := orS(body.SrcLang, "en"), orS(body.DstLang, "ru")
	limit := body.Limit
	if limit <= 0 {
		limit = 50
	}
	asyncMode := true
	if body.AsyncMode != nil {
		asyncMode = *body.AsyncMode
	}
	doc, err := c.a.DB.TextByID(c, body.TextID)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, herr(404, "text not found")
		}
		return nil, err
	}
	ok, err := c.a.DB.CanRead(c, p.ID, body.TextID)
	if err != nil || !ok {
		return nil, herr(404, "text not found")
	}
	if !doc.IsPublic {
		w, err := c.a.DB.CanWrite(c, p.ID, body.TextID)
		if err != nil || !w {
			return nil, herr(404, "text not found")
		}
	}
	if asyncMode {
		info := s4TrEnqueue(c.a, body.TextID, src, dst, limit)
		return M{"mode": "async", "queued": info["queued"], "pending": info["pending"], "done": info["done"]}, nil
	}
	n, err := s4FillMissing(c, body.TextID, src, dst, limit)
	if err != nil {
		return nil, err
	}
	return M{"mode": "sync", "filled": n}, nil
}

func s4TranslateStatus(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	return s4TrStatus(), nil
}

func s4CacheGet(c *ctx, text, src, dst string) (string, bool) {
	hit, err := c.row(`SELECT text FROM translations WHERE digest=? AND src_lang=? AND dst_lang=?`, locDigest(text), src, dst)
	if err != nil || hit == nil {
		return "", false
	}
	return str(hit["text"]), true
}

func s4CachePut(c *ctx, source, src, dst, translated string) error {
	dig := locDigest(source)
	hit, err := c.row(`SELECT id FROM translations WHERE digest=? AND src_lang=? AND dst_lang=?`, dig, src, dst)
	if err != nil {
		return err
	}
	if hit != nil {
		return c.exec(`UPDATE translations SET text=? WHERE digest=? AND src_lang=? AND dst_lang=?`, translated, dig, src, dst)
	}
	return c.exec(`INSERT OR IGNORE INTO translations(digest, src_lang, dst_lang, text, created_at) VALUES(?,?,?,?,?)`,
		dig, src, dst, translated, nowStamp())
}

func s4FillMissing(c *ctx, textID int64, src, dst string, limit int) (int, error) {
	rows, err := c.rows(`SELECT id, original FROM segments WHERE text_id=? AND COALESCE(translation,'')='' ORDER BY idx LIMIT ?`, textID, limit)
	if err != nil {
		return 0, err
	}
	stub := "[" + dst + "] "
	n := 0
	for _, r := range rows {
		orig := str(r["original"])
		tr := ""
		if hit, ok := s4CacheGet(c, orig, src, dst); ok {
			tr = hit
		} else {
			tr = qtTranslate(c, orig, src, dst)
			if tr != "" && !strings.HasPrefix(tr, stub) {
				_ = s4CachePut(c, orig, src, dst, tr)
			}
		}
		status := "unaligned"
		if tr != "" && !strings.HasPrefix(tr, stub) {
			status = "aligned"
		}
		if err := c.exec(`UPDATE segments SET translation=?, status=? WHERE id=?`, tr, status, r["id"]); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

type s4TrTask struct {
	api            *API
	textID         int64
	src, dst       string
	limit          int
}

var (
	s4TrMu    sync.Mutex
	s4TrQ     = make(chan s4TrTask, 256)
	s4TrStats = map[string]int{"queued": 0, "done": 0, "last_filled": 0}
	s4TrPend  int
	s4TrOnce  sync.Once
)

func s4TrEnsure() {
	s4TrOnce.Do(func() {
		go func() {
			for task := range s4TrQ {
				n := 0
				func() {
					defer func() { _ = recover() }()
					c := &ctx{Context: context.Background(), a: task.api}
					var err error
					n, err = s4FillMissing(c, task.textID, task.src, task.dst, task.limit)
					_ = err
				}()
				s4TrMu.Lock()
				s4TrStats["done"]++
				s4TrStats["last_filled"] = n
				s4TrPend--
				s4TrMu.Unlock()
			}
		}()
	})
}

func s4TrEnqueue(a *API, textID int64, src, dst string, limit int) map[string]int {
	s4TrEnsure()
	s4TrMu.Lock()
	s4TrStats["queued"]++
	s4TrPend++
	out := map[string]int{"queued": s4TrStats["queued"], "pending": s4TrPend, "done": s4TrStats["done"]}
	s4TrMu.Unlock()
	select {
	case s4TrQ <- s4TrTask{a, textID, src, dst, limit}:
	default:
		s4TrMu.Lock()
		s4TrPend--
		s4TrMu.Unlock()
	}
	return out
}

func s4TrStatus() M {
	s4TrMu.Lock()
	defer s4TrMu.Unlock()
	return M{"queued": s4TrStats["queued"], "done": s4TrStats["done"], "last_filled": s4TrStats["last_filled"], "pending": s4TrPend}
}
