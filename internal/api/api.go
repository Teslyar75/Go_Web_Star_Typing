// Package api — чистый Go API Star Typing.
// Неперенесённые адреса остаются у gate и уходят в Python или отвечают 501.
package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/authjwt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// API — обработчик перенесённых эндпоинтов.
type API struct {
	DB        *store.DB
	Secret    []byte
	Public    bool   // DOMAIN задан — интернет
	Desktop   string // DESKTOP_DATA_DIR для login-desktop / ticket; пусто — 503
	MaxChars  int
	DevPilots string // DEV_PILOTS: пилоты с открытыми уровнями

	pinMu   sync.Mutex
	pinFail map[string]pinState
}

type pinState struct {
	n     int
	until time.Time
}

func New(db *store.DB, secret []byte, public bool) *API {
	return &API{
		DB: db, Secret: secret, Public: public, MaxChars: 500_000, DevPilots: os.Getenv("DEV_PILOTS"),
		pinFail: map[string]pinState{},
	}
}

// Handles — этот путь обслуживает чистый Go (strangler fig).
func Handles(method, p string) bool {
	p = path.Clean("/" + p)
	if rt, _ := findRoute(method, p); rt != nil {
		return true
	}
	switch {
	case under(p, "/api/pilots"):
		return true
	case under(p, "/api/sessions"):
		return true
	case under(p, "/api/library"):
		return true
	case under(p, "/api/texts"):
		// Тяжёлые PDF/upload пока могут жить в Python; ядро — create/get/prepared/segments/prepare-text.
		if method == http.MethodPost && (p == "/api/texts/pdf" || strings.HasPrefix(p, "/api/texts/pdf/") ||
			p == "/api/texts/upload" || p == "/api/texts/extract" || p == "/api/texts/glue-fix" || p == "/api/texts/bilingual") {
			return false
		}
		return true
	case p == "/api/integration/desktop-ticket" && method == http.MethodPost:
		return true
	case p == "/api/health":
		return true
	}
	return false
}

func under(p string, prefixes ...string) bool {
	for _, x := range prefixes {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := path.Clean("/" + r.URL.Path)
	if rt, params := findRoute(r.Method, p); rt != nil {
		a.serveRoute(w, r, rt, params)
		return
	}
	switch {
	case p == "/api/health":
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case under(p, "/api/pilots"):
		a.servePilots(w, r, p)
	case under(p, "/api/sessions"):
		a.serveSessions(w, r, p)
	case under(p, "/api/library"):
		a.serveLibrary(w, r, p)
	case under(p, "/api/texts"):
		a.serveTexts(w, r, p)
	case p == "/api/integration/desktop-ticket":
		a.desktopTicket(w, r)
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, detail any) {
	writeJSON(w, code, map[string]any{"detail": detail})
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

func setCookie(w http.ResponseWriter, token string, secure bool) {
	c := &http.Cookie{
		Name: authjwt.Cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int((authjwt.TTLHours * time.Hour).Seconds()),
	}
	if secure {
		c.Secure = true
	}
	http.SetCookie(w, c)
}

func clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: authjwt.Cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

func (a *API) optionalPilot(r *http.Request) (*store.Pilot, error) {
	if c, err := r.Cookie(authjwt.Cookie); err == nil && c.Value != "" {
		if p := a.resolve(r, c.Value); p != nil {
			return p, nil
		}
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if strings.EqualFold(scheme, "bearer") && strings.TrimSpace(token) != "" {
		return a.resolve(r, strings.TrimSpace(token)), nil
	}
	return nil, nil
}

func (a *API) resolve(r *http.Request, token string) *store.Pilot {
	now := time.Now()
	claims, ok := authjwt.Parse(token, a.Secret, now)
	if !ok {
		return nil
	}
	p, err := a.DB.PilotByID(r.Context(), claims.PilotID)
	if err != nil || claims.Epoch != p.AuthEpoch {
		return nil
	}
	if claims.SID != "" && !a.DB.SessionAlive(r.Context(), claims.SID, now) {
		return nil
	}
	return p
}

func (a *API) requirePilot(w http.ResponseWriter, r *http.Request) *store.Pilot {
	p, err := a.optionalPilot(r)
	if err != nil || p == nil {
		fail(w, http.StatusUnauthorized, "login required")
		return nil
	}
	return p
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i >= 0 {
		return host[:i]
	}
	return host
}
