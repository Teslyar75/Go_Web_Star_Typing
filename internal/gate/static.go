package gate

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
)

func init() { // в Windows типы берутся из реестра и бывают неверными
	for ext, t := range map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
		".json": "application/json", ".svg": "image/svg+xml", ".wasm": "application/wasm", ".html": "text/html; charset=utf-8",
		".webmanifest": "application/manifest+json", ".woff2": "font/woff2", ".webp": "image/webp", ".ico": "image/x-icon",
		".ttf": "font/ttf", ".glb": "model/gltf-binary", ".mp3": "audio/mpeg"} {
		_ = mime.AddExtensionType(ext, t)
	}
}

func packable(kind string) bool {
	return strings.HasPrefix(kind, "text/") || strings.Contains(kind, "json") || strings.Contains(kind, "javascript") ||
		strings.Contains(kind, "svg") || strings.Contains(kind, "wasm") || kind == "font/ttf"
}

func wantsGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

type site struct {
	files  fs.FS
	server http.Handler
	models string // папка с моделями речи: /models/<имя>.tar.gz
	mu     sync.Mutex
	packed map[string][]byte // имя → сжатое; собранный сайт на ходу не меняется
}

func newSite(files fs.FS) *site {
	return &site{files: files, server: http.FileServerFS(files), packed: map[string][]byte{}}
}

func isFile(files fs.FS, name string) bool {
	st, err := fs.Stat(files, name)
	return err == nil && !st.IsDir()
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	switch {
	case name == "":
		name = "index.html"
	case isFile(s.files, name):
	case isFile(s.files, path.Join(name, "index.html")): // «Мобильный модуль» — отдельное приложение в своей папке
		if !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, "/"+name+"/", http.StatusMovedPermanently)
			return
		}
		name = path.Join(name, "index.html")
	case strings.HasPrefix(name, "models/"):
		// Страница сайта вместо модели выглядит для браузера как модель, и микрофон зависает.
		if f := path.Base(name); s.models != "" && name == "models/"+f && strings.HasSuffix(f, ".tar.gz") && isFile(os.DirFS(s.models), f) {
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			http.ServeFileFS(w, r, os.DirFS(s.models), f)
			return
		}
		http.NotFound(w, r)
		return
	case strings.HasPrefix(name, "assets/"):
		http.NotFound(w, r) // старый файл после обновления: страница вместо скрипта только запутает
		return
	default:
		name = "index.html" // адреса внутри приложения
	}
	cache := "public, max-age=3600"
	if strings.HasPrefix(name, "assets/") {
		cache = "public, max-age=31536000, immutable"
	} else if strings.HasSuffix(name, ".html") || name == "sw.js" || name == "manifest.webmanifest" {
		cache = "no-cache, no-store, must-revalidate"
	}
	w.Header().Set("Cache-Control", cache)
	kind := mime.TypeByExtension(path.Ext(name))
	if packable(kind) {
		w.Header().Add("Vary", "Accept-Encoding")
		if wantsGzip(r) && r.Header.Get("Range") == "" {
			if b, err := s.pack(name); err == nil {
				w.Header().Set("Content-Type", kind)
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Length", strconv.Itoa(len(b)))
				if r.Method == http.MethodGet {
					_, _ = w.Write(b)
				}
				return
			}
		}
	}
	http.ServeFileFS(w, r, s.files, name)
}

func (s *site) pack(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.packed[name]; ok {
		if b == nil {
			return nil, errors.New("не сжимаем")
		}
		return b, nil
	}
	raw, err := fs.ReadFile(s.files, name)
	if err != nil {
		return nil, err
	}
	if len(raw) < 1024 || len(raw) > 16<<20 {
		s.packed[name] = nil
		return nil, errors.New("не сжимаем")
	}
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	_, _ = z.Write(raw)
	if err := z.Close(); err != nil {
		return nil, err
	}
	s.packed[name] = out.Bytes()
	return s.packed[name], nil
}
