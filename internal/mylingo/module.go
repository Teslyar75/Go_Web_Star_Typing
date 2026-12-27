// Package mylingo — точка входа мобильного модуля MyLingoStar в ядро Star Typing.
//
// Модуль (эталон https://github.com/Teslyar75/New_MyLingoStar, Go-цель
// https://github.com/Teslyar75/GO_New_MyLingoStar-) открывается в отсеке «Иностранные языки»
// по адресу /mobile-module/ и ходит в тот же /api с тем же JWT. Здесь лежат адрес модуля,
// протокол связи с программой, список нужных ему маршрутов и общая логика «Пути» и тренажёров.
package mylingo

import (
	"encoding/json"
	"errors"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/site"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	MountPath       = "/mobile-module/"
	ProtocolVersion = 1
	ModuleSource    = "mylingo-module"
	HostSource      = "star-typing-host"
)

// Locate находит веб-сборку модуля: явная папка, frontend/dist или frontend/public.
func Locate(explicit, webDir string) fs.FS {
	for _, d := range []string{explicit, filepath.Join(webDir, "frontend", "dist", "mobile-module"), filepath.Join(webDir, "frontend", "public", "mobile-module")} {
		if d == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(d, "index.html")); err == nil && !st.IsDir() {
			return os.DirFS(d)
		}
	}
	return site.Module()
}

// Owns — адрес относится к сборке модуля.
func Owns(p string) bool {
	return p == strings.TrimSuffix(MountPath, "/") || strings.HasPrefix(p, MountPath)
}

// Handler раздаёт сборку модуля под MountPath.
func Handler(files fs.FS) http.Handler {
	srv := http.StripPrefix(strings.TrimSuffix(MountPath, "/"), http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == strings.TrimSuffix(MountPath, "/") {
			http.Redirect(w, r, MountPath, http.StatusMovedPermanently)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), strings.TrimSuffix(MountPath, "/"))
		name = strings.TrimPrefix(name, "/")
		if name == "" || strings.HasSuffix(name, ".html") {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		if name == "index.html" {
			r = r.Clone(r.Context())
			r.URL.Path, r.URL.RawPath = MountPath, ""
		}
		srv.ServeHTTP(w, r)
	})
}

// Message — сообщение протокола v1 между модулем и программой.
type Message struct {
	Source string
	Type   string
	Data   map[string]any
}

func ParseMessage(raw []byte) (Message, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return Message{}, err
	}
	src, _ := m["source"].(string)
	typ, _ := m["type"].(string)
	if (src != ModuleSource && src != HostSource) || Num(m["v"]) != ProtocolVersion || typ == "" {
		return Message{}, errors.New("mylingo: foreign message")
	}
	delete(m, "source")
	delete(m, "type")
	delete(m, "v")
	return Message{src, typ, m}, nil
}

func HostMessage(typ string, data map[string]any) []byte {
	m := clone(data)
	m["source"], m["v"], m["type"] = HostSource, ProtocolVersion, typ
	b, _ := json.Marshal(m)
	return b
}

// ClientOf — откуда пришёл запрос: desktop, mobile или web.
func ClientOf(r *http.Request) string {
	if strings.HasPrefix(r.UserAgent(), "StarTyping-") {
		return "desktop"
	}
	if strings.Contains(r.Referer(), MountPath) {
		return "mobile"
	}
	if r.Header.Get("Authorization") != "" && !strings.Contains(r.Header.Get("Cookie"), "st_token=") {
		return "mobile"
	}
	return "web"
}

// Route — запрос, который делает клиент MyLingoStar.
type Route struct{ Method, Path string }

// Routes — учебные маршруты клиента MyLingoStar (src/api/client.ts).
var Routes = []Route{
	{"GET", "/api/health"},
	{"POST", "/api/pilots/login"}, {"POST", "/api/pilots/register"}, {"GET", "/api/pilots/me"},
	{"POST", "/api/pilots/logout"}, {"GET", "/api/pilots/roster"},
	{"POST", "/api/integration/desktop-ticket"}, {"GET", "/api/integration/path"}, {"POST", "/api/integration/path"},
	{"GET", "/api/languages"}, {"GET", "/api/ui-languages"}, {"GET", "/api/i18n/ru"},
	{"GET", "/api/languages/de"}, {"GET", "/api/languages/de/sets"}, {"GET", "/api/languages/de/sets/x"},
	{"GET", "/api/languages/de/cefr/levels"}, {"GET", "/api/languages/de/cefr/A1"}, {"GET", "/api/languages/de/lookup"},
	{"POST", "/api/languages/de/known"}, {"POST", "/api/languages/de/mark"},
	{"GET", "/api/languages/de/grammar/lessons"}, {"GET", "/api/languages/de/grammar/lessons/x"}, {"POST", "/api/languages/de/grammar/check"},
	{"GET", "/api/english/sets"}, {"GET", "/api/english/set/top-1000"}, {"GET", "/api/english/lookup"},
	{"GET", "/api/english/words/1"}, {"POST", "/api/english/known"}, {"POST", "/api/english/mark"},
	{"GET", "/api/english/progress"}, {"GET", "/api/english/word-of-day"}, {"GET", "/api/english/log"},
	{"GET", "/api/english/warehouse/cards"}, {"POST", "/api/english/warehouse/move"},
	{"POST", "/api/english/warehouse/quality"}, {"POST", "/api/english/warehouse/quality/goal"},
	{"GET", "/api/english/asr/status"}, {"POST", "/api/english/asr"},
	{"GET", "/api/english/cefr/levels"}, {"GET", "/api/english/cefr/A1"},
	{"GET", "/api/english/grammar/index"}, {"GET", "/api/english/grammar/lessons/x"}, {"POST", "/api/english/grammar/check"},
	{"GET", "/api/english/verbs"}, {"GET", "/api/english/verbs/go"}, {"GET", "/api/english/verbs/go/conjugation"},
	{"GET", "/api/english/verbs/marks"}, {"POST", "/api/english/verbs/mark"}, {"GET", "/api/english/verbs/scores"}, {"POST", "/api/english/verbs/score"},
	{"GET", "/api/english/phrasal-verbs"}, {"GET", "/api/english/phrasal-verbs/go"}, {"GET", "/api/english/phrasal-verbs/known"},
	{"POST", "/api/english/phrasal-verbs/known"}, {"POST", "/api/english/phrasal-verbs/reps"}, {"POST", "/api/english/phrasal-verbs/rep-target"},
	{"GET", "/api/english/word-formation"}, {"POST", "/api/english/word-formation/known"},
	{"POST", "/api/english/word-formation/rep"}, {"POST", "/api/english/word-formation/target"},
	{"GET", "/api/english/practice/pack"}, {"GET", "/api/english/practice/tasks"}, {"POST", "/api/english/practice/tasks"},
	{"GET", "/api/english/practice/tasks/1"}, {"PUT", "/api/english/practice/tasks/1"}, {"DELETE", "/api/english/practice/tasks/1"},
	{"POST", "/api/english/practice/tasks/1/attempt"}, {"GET", "/api/english/practice/tasks/1/events"}, {"GET", "/api/english/practice/tasks/1/exercise"},
	{"GET", "/api/journal/days"}, {"GET", "/api/portal/stats"},
	{"GET", "/api/library"}, {"DELETE", "/api/library/1"}, {"PUT", "/api/library/1/position"},
	{"GET", "/api/texts/1/content"}, {"POST", "/api/texts/upload"},
	{"POST", "/api/localize"}, {"GET", "/api/courses/partners"},
	{"GET", "/api/quotes/daily"}, {"GET", "/api/quotes/translate"},
	{"GET", "/api/tts/voices"}, {"GET", "/api/tts"},
	{"GET", "/api/catalog/gutenberg/search"}, {"GET", "/api/catalog/gutenberg/popular"},
	{"GET", "/api/catalog/gutenberg/cefr"}, {"POST", "/api/catalog/gutenberg/import"},
	{"GET", "/api/catalog/gutenberg/bilingual"}, {"POST", "/api/catalog/gutenberg/bilingual/import"},
	{"GET", "/api/teacher/groups"}, {"POST", "/api/teacher/groups"},
	{"PATCH", "/api/teacher/groups/1"}, {"DELETE", "/api/teacher/groups/1"},
	{"GET", "/api/teacher/students"}, {"GET", "/api/teacher/groups/1/students"},
	{"POST", "/api/teacher/groups/1/members"}, {"DELETE", "/api/teacher/groups/1/members/2"},
	{"GET", "/api/teacher/groups/1/table"}, {"POST", "/api/teacher/groups/1/code"},
	{"GET", "/api/teacher/batches/x/report"}, {"GET", "/api/teacher/tasks/1"},
	{"POST", "/api/teacher/tasks/1/review"}, {"POST", "/api/teacher/groups/1/assign"},
	{"GET", "/api/teacher/mine"}, {"POST", "/api/teacher/join"},
	{"POST", "/api/teacher/groups/1/leave"}, {"GET", "/api/teacher/tasks"},
	{"GET", "/api/teacher/overview"}, {"GET", "/api/teacher/coverage"},
}

// Missing — маршруты модуля, которые сервер ещё не обслуживает сам.
func Missing(handles func(method, path string) bool) []Route {
	var out []Route
	for _, r := range Routes {
		if !handles(r.Method, r.Path) {
			out = append(out, r)
		}
	}
	return out
}
