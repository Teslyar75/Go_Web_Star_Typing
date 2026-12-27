package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envOn(k string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func dataDir() string { return envOr("DATA_DIR", "data") }

func ttsDir() string {
	if v := strings.TrimSpace(os.Getenv("TTS_CACHE_DIR")); v != "" {
		return v
	}
	return filepath.Join(dataDir(), "tts")
}

func writeBytes(c *ctx, code int, mimeType string, data []byte, hdr map[string]string) {
	if mimeType != "" {
		c.w.Header().Set("Content-Type", mimeType)
	}
	for k, v := range hdr {
		c.w.Header().Set(k, v)
	}
	c.w.WriteHeader(code)
	_, _ = c.w.Write(data)
}

func (c *ctx) blob(q string, args ...any) ([]byte, error) {
	var b []byte
	err := c.db().QueryRowContext(c, q, args...).Scan(&b)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return b, err
}

type formFile struct {
	name string
	data []byte
}

type formPack struct {
	fields map[string][]string
	files  map[string][]formFile
}

func (f *formPack) field(k string) string {
	if xs := f.fields[k]; len(xs) > 0 {
		return xs[0]
	}
	return ""
}

func readForm(c *ctx, maxBytes int64) (*formPack, error) {
	defer c.r.Body.Close()
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	if c.r.ContentLength > maxBytes+1<<20 {
		return nil, herr(413, "too large")
	}
	c.r.Body = http.MaxBytesReader(c.w, c.r.Body, maxBytes+1<<20)
	ct, _, _ := mime.ParseMediaType(c.r.Header.Get("Content-Type"))
	out := &formPack{fields: map[string][]string{}, files: map[string][]formFile{}}
	if ct == "application/x-www-form-urlencoded" {
		if err := c.r.ParseForm(); err != nil {
			return nil, herr(400, "invalid form")
		}
		for k, vs := range c.r.Form {
			out.fields[k] = vs
		}
		return out, nil
	}
	if ct != "multipart/form-data" {
		return nil, herr(422, "file required")
	}
	mr, err := c.r.MultipartReader()
	if err != nil {
		return nil, herr(422, "file required")
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, herr(400, "invalid multipart form")
		}
		_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		key := params["name"]
		fname, isFile := params["filename"]
		data, err := io.ReadAll(io.LimitReader(p, maxBytes+1))
		_ = p.Close()
		if err != nil {
			return nil, herr(400, "invalid multipart form")
		}
		if int64(len(data)) > maxBytes {
			return nil, herr(413, "too large")
		}
		if isFile {
			out.files[key] = append(out.files[key], formFile{name: fname, data: data})
		} else {
			out.fields[key] = append(out.fields[key], string(data))
		}
	}
	return out, nil
}

func httpGet(url string, headers map[string]string, timeout time.Duration, limit int64) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "StarTypingWeb/0.9 (educational)")
	}
	cli := &http.Client{Timeout: timeout}
	res, err := cli.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	if limit <= 0 {
		limit = 8 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return res.StatusCode, nil, err
	}
	if int64(len(data)) > limit {
		return res.StatusCode, nil, errString("too large")
	}
	return res.StatusCode, data, nil
}

func httpJSON(method, url string, headers map[string]string, body any, timeout time.Duration) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			rdr = strings.NewReader(string(b))
		case string:
			rdr = strings.NewReader(b)
		default:
			raw, err := json.Marshal(b)
			if err != nil {
				return 0, nil, err
			}
			rdr = strings.NewReader(string(raw))
		}
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	cli := &http.Client{Timeout: timeout}
	res, err := cli.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	return res.StatusCode, data, err
}

func safeURL(raw string) bool {
	u, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil || u.URL == nil {
		return false
	}
	if u.URL.Scheme != "https" && u.URL.Scheme != "http" {
		return false
	}
	return s5HostPublic(u.URL.Hostname())
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func alnumKeep(s string, extra string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(extra, r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return collapseSpace(b.String())
}

func orEmpty(v any, def string) string {
	s := str(v)
	if s == "" {
		return def
	}
	return s
}

type errString string

func (e errString) Error() string { return string(e) }
