package gate

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

var zips = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return z }}

// packer сжимает ответы API и запоминает код ответа. Потоки (ответ нейросети по словам) не трогает.
type packer struct {
	http.ResponseWriter
	want bool
	code int
	zip  *gzip.Writer
}

func newPacker(w http.ResponseWriter, r *http.Request) *packer {
	return &packer{ResponseWriter: w, want: wantsGzip(r) && r.Method != http.MethodHead}
}

func (p *packer) WriteHeader(code int) {
	if p.code != 0 {
		return
	}
	if code >= 200 {
		p.code = code
	}
	h := p.Header()
	kind := h.Get("Content-Type")
	size, err := strconv.Atoi(h.Get("Content-Length"))
	if code == http.StatusOK && packable(kind) && !strings.Contains(kind, "event-stream") && err == nil && size > 1024 &&
		h.Get("Content-Encoding") == "" {
		h.Add("Vary", "Accept-Encoding")
		if p.want {
			h.Del("Content-Length")
			h.Del("Etag")
			h.Set("Content-Encoding", "gzip")
			p.zip = zips.Get().(*gzip.Writer)
			p.zip.Reset(p.ResponseWriter)
		}
	}
	p.ResponseWriter.WriteHeader(code)
}

func (p *packer) Write(b []byte) (int, error) {
	if p.code == 0 {
		p.WriteHeader(http.StatusOK)
	}
	if p.zip != nil {
		return p.zip.Write(b)
	}
	return p.ResponseWriter.Write(b)
}

func (p *packer) Unwrap() http.ResponseWriter { return p.ResponseWriter }

func (p *packer) Close() {
	if p.zip != nil {
		_ = p.zip.Close()
		zips.Put(p.zip)
		p.zip = nil
	}
}
