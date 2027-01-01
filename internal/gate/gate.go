// Package gate — вход для всех посетителей: сайт, API, пределы и заголовки безопасности.
package gate

import (
	"context"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/mylingo"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/workers"
)

type Pool interface {
	Pick(key uint64) *workers.Worker
	Alive() (up, all int)
}

type Quota interface {
	Fits(ctx context.Context, pilot, size int64) (bool, error)
}

// Native — чистый Go API (strangler fig). Match=true → запрос не уходит в Python.
type Native interface {
	Match(r *http.Request) bool
	ServeHTTP(http.ResponseWriter, *http.Request)
}

type Gate struct {
	Pool     Pool
	Quota    Quota
	Secret   []byte
	Public   bool
	MaxBody  int64
	NoLimits bool
	Native   Native          // перенесённые эндпоинты; nil — всё в Python
	NoPython bool            // без процессов Python: неперенесённое → 501
	Module   http.Handler    // сборка MyLingoStar под /mobile-module/
	Problems func() []string // что не так с сервером: база, копии, диск
	// Страницы наших приложений для телефона: из браузера они входят на этот сервер.
	AppOrigins []string
	Models     string // папка с моделями речи для микрофона

	site   *site
	people *buckets // запросы вошедшего пилота
	guests *buckets // запросы с одного адреса: в классе за одним адресом много людей
	entry  *buckets // вход и регистрация
	heavy  *buckets // озвучка, книги, досев словаря
	turns  queues

	checkMu sync.Mutex
	checked time.Time
	sick    bool
}

func New(g *Gate, dist fs.FS) *Gate {
	g.site = newSite(dist)
	g.site.models = g.Models
	g.people, g.guests = newBuckets(20, 200), newBuckets(60, 600)
	g.entry, g.heavy = newBuckets(2, 40), newBuckets(3, 40)
	g.turns.m = map[int64]*queue{}
	return g
}

func under(p string, prefixes ...string) bool {
	for _, x := range prefixes {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

// Счётчики попыток входа Python держит в памяти процесса, а билет с компьютера действует один раз:
// такие запросы всегда идут в первый процесс. Там же досеивается словарь.
func first(r *http.Request) bool {
	p := r.URL.Path
	return r.Method != http.MethodGet && under(p, "/api/pilots", "/api/v1", "/api/integration/desktop-ticket", "/api/english/seed")
}

func isEntry(r *http.Request) bool {
	return r.Method == http.MethodPost && under(r.URL.Path, "/api/pilots/login", "/api/pilots/login-desktop",
		"/api/pilots/register", "/api/pilots/guest", "/api/v1/auth", "/api/integration/desktop-ticket")
}

func isHeavy(r *http.Request) bool {
	return under(r.URL.Path, "/api/tts", "/api/english/seed", "/api/texts/pdf", "/api/texts/upload", "/api/texts/extract",
		"/api/import") || r.Method == http.MethodPost && under(r.URL.Path, "/api/catalog")
}

// Долгие запросы: ждут чужой сервис (нейросеть, перевод, почту, радио) или разбирают файл.
// У них отдельные места, и очередь записей пилота они не занимают.
func isLong(p string) bool {
	return under(p, "/api/orion", "/api/english/asr", "/api/catalog", "/api/texts", "/api/import", "/api/lab", "/api/tts",
		"/api/lounge/terminal", "/api/planet/tell", "/api/planet/appeal", "/api/planet/sector/appeal", "/api/quotes", "/api/slideshow", "/api/reader", "/api/radio", "/api/portal/mt-sync", "/api/v1/github",
		"/api/v1/auth/email", "/api/v1/auth/forgot", "/api/v1/auth/google")
}

// Сюда складывают своё: книги, документы, фото, сообщения.
func stores(r *http.Request) bool {
	return (r.Method == http.MethodPost || r.Method == http.MethodPut) &&
		under(r.URL.Path, "/api/texts", "/api/import", "/api/docs", "/api/slides", "/api/comm", "/api/library", "/api/catalog")
}

// anonymous: без входа в интернете пишут только сами двери. У безымянных посетителей в базе одна
// общая строка на всех, а слова для словаря они могли бы добавлять от чужого лица.
func anonymous(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions || isEntry(r) ||
		under(r.URL.Path, "/api/pilots", "/api/slideshow/unsplash/track")
}

// Наружу не отдаём: описание API и обновление сервера кнопкой.
func hidden(p string) bool { return under(p, "/openapi.json", "/docs", "/redoc", "/api/updates") }

func ipOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String() // у одного человека вся сеть /64
	}
	return host
}

func fail(w http.ResponseWriter, code int, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(`{"detail":` + detail + `}`))
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "5")
	fail(w, http.StatusTooManyRequests, `{"code":"too_many","retry_after":5}`)
}

// foreign: запрос на изменение пришёл с чужого сайта. Приложения Origin не шлют.
func (g *Gate) foreign(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return false
	}
	if c, err := r.Cookie("st_token"); err != nil || c.Value == "" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil {
		return true
	}
	if ip := net.ParseIP(u.Hostname()); !g.Public && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return false // на своём компьютере приложения живут на соседних портах
	}
	return !strings.EqualFold(u.Host, r.Host)
}

// fromApp: запрос со страницы наших приложений. Браузер читает ответ, только если сервер назвал её своей;
// cookie им не нужны — вход идёт заголовком Authorization.
func (g *Gate) fromApp(w http.ResponseWriter, r *http.Request) (preflight bool) {
	h := w.Header()
	h.Add("Vary", "Origin")
	o := r.Header.Get("Origin")
	if o == "" || !slices.Contains(g.AppOrigins, o) {
		return false
	}
	h.Set("Access-Control-Allow-Origin", o)
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") == "" {
		return false
	}
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-UI-Lang")
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}

func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if r.TLS != nil {
		h.Set("Strict-Transport-Security", "max-age=15552000")
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/healthz" {
		g.health(w)
		return
	}
	if g.Public && hidden(p) {
		http.NotFound(w, r)
		return
	}
	if g.Module != nil && mylingo.Owns(p) {
		g.Module.ServeHTTP(w, r)
		return
	}
	if !under(p, "/api", "/openapi.json", "/docs", "/redoc") {
		g.site.ServeHTTP(w, r)
		return
	}
	if p != strings.TrimSuffix(r.URL.Path, "/") { // «/api//x» и «/api/a/../b» обошли бы правила ниже
		http.NotFound(w, r)
		return
	}
	if g.fromApp(w, r) {
		return
	}
	g.api(w, r)
}

func (g *Gate) api(w http.ResponseWriter, r *http.Request) {
	now, ip := time.Now(), ipOf(r)
	pilot := pilotOf(r, g.Secret, now)
	who, common := ip, g.guests
	key := fnv.New64a()
	if pilot != 0 {
		who, common = "p"+itoa(pilot), g.people
	}
	_, _ = key.Write([]byte(who))
	if !g.NoLimits && (!common.allow(who, now) || isEntry(r) && !g.entry.allow(ip, now) || isHeavy(r) && !g.heavy.allow(who, now)) {
		tooMany(w)
		return
	}
	if g.foreign(r) {
		fail(w, http.StatusForbidden, `"cross-site request"`)
		return
	}
	if g.Public && pilot == 0 && !anonymous(r) {
		fail(w, http.StatusUnauthorized, `"login required"`)
		return
	}
	if r.ContentLength > g.MaxBody {
		fail(w, http.StatusRequestEntityTooLarge, `"request too large"`)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, g.MaxBody)
	if pilot != 0 && stores(r) {
		ok, err := g.Quota.Fits(r.Context(), pilot, max(r.ContentLength, 0))
		if err != nil {
			slog.Error("квота не посчитана", "err", err) // счётчик не должен мешать работе
		} else if !ok {
			fail(w, http.StatusRequestEntityTooLarge, quotaText(r))
			return
		}
	}
	long, writes := isLong(r.URL.Path), r.Method != http.MethodGet && r.Method != http.MethodHead
	if pilot != 0 && writes && !long {
		leave, ok := g.turns.enter(r.Context(), pilot, 20*time.Second)
		if !ok {
			tooMany(w)
			return
		}
		defer leave()
	}
	if g.Native != nil && g.Native.Match(r) {
		out := newPacker(w, r)
		g.Native.ServeHTTP(out, r)
		out.Close()
		return
	}
	n := key.Sum64()
	if first(r) {
		n = 0
	}
	if g.NoPython || g.Pool == nil {
		fail(w, http.StatusNotImplemented, `{"code":"not_migrated","message":"endpoint still needs Python backend"}`)
		return
	}
	worker := g.Pool.Pick(n)
	if worker == nil {
		w.Header().Set("Retry-After", "5")
		fail(w, http.StatusServiceUnavailable, `"server starting"`)
		return
	}
	slots := worker.Reads
	if long {
		slots = worker.Outside
	} else if writes {
		slots = worker.Writes
	}
	wait := time.NewTimer(20 * time.Second)
	defer wait.Stop()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-r.Context().Done():
		return
	case <-wait.C:
		tooMany(w)
		return
	}
	out := newPacker(w, r)
	worker.Proxy.ServeHTTP(out, r)
	out.Close()
	if took := time.Since(now); out.code >= 500 || took > 5*time.Second && !long {
		slog.Warn("запрос", "code", out.code, "ms", took.Milliseconds(), "method", r.Method, "path", r.URL.Path, "worker", worker.ID)
	}
}

// health — для внешнего наблюдателя: 200 или 503. Подробности только в журнале сервера.
func (g *Gate) health(w http.ResponseWriter) {
	g.checkMu.Lock()
	if time.Since(g.checked) > 10*time.Second { // чаще незачем: адрес открыт всем
		bad := g.Problems()
		if g.Pool != nil && !g.NoPython {
			if up, all := g.Pool.Alive(); up < all {
				bad = append(bad, "работают не все процессы")
			}
		}
		if g.sick = len(bad) > 0; g.sick {
			slog.Warn("проверка здоровья", "problems", bad)
		}
		g.checked = time.Now()
	}
	sick := g.sick
	g.checkMu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if sick {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("problem\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}
