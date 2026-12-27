package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// M — JSON-объект ответа или тела запроса.
type M = map[string]any

type route struct {
	method string
	parts  []string
	fn     func(*ctx) (any, error)
}

var routes []route

// on регистрирует маршрут Stage 2+; api.Handles узнаёт его автоматически.
func on(method, pattern string, fn func(*ctx) (any, error)) {
	routes = append(routes, route{method, strings.Split(strings.Trim(pattern, "/"), "/"), fn})
}

// findRoute выбирает совпавший маршрут с наибольшим числом литералов.
func findRoute(method, p string) (*route, map[string]string) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	var best *route
	bestScore := -1
	for i := range routes {
		rt := &routes[i]
		if rt.method != method || len(rt.parts) != len(parts) {
			continue
		}
		score := 0
		ok := true
		for j, seg := range rt.parts {
			if strings.HasPrefix(seg, "{") {
				if parts[j] == "" {
					ok = false
					break
				}
				continue
			}
			if seg != parts[j] {
				ok = false
				break
			}
			score++
		}
		if ok && score > bestScore {
			best, bestScore = rt, score
		}
	}
	if best == nil {
		return nil, nil
	}
	params := map[string]string{}
	for j, seg := range best.parts {
		if strings.HasPrefix(seg, "{") {
			params[seg[1:len(seg)-1]] = parts[j]
		}
	}
	return best, params
}

type httpErr struct {
	code   int
	detail any
}

func (e *httpErr) Error() string { return strconv.Itoa(e.code) }

func herr(code int, detail any) error { return &httpErr{code, detail} }

// ctx — контекст одного запроса к маршруту.
type ctx struct {
	context.Context
	a      *API
	w      http.ResponseWriter
	r      *http.Request
	params map[string]string
	pilot  *store.Pilot
	loaded bool
}

func (a *API) serveRoute(w http.ResponseWriter, r *http.Request, rt *route, params map[string]string) {
	c := &ctx{Context: r.Context(), a: a, w: w, r: r, params: params}
	out, err := rt.fn(c)
	if err != nil {
		var he *httpErr
		if errors.As(err, &he) {
			fail(w, he.code, he.detail)
			return
		}
		slog.Error("api", "path", r.URL.Path, "err", err)
		fail(w, http.StatusInternalServerError, "internal error")
		return
	}
	if out == handled {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type handledT struct{}

// handled — обработчик сам записал ответ.
var handled = handledT{}

func (c *ctx) db() *sql.DB { return c.a.DB.SQL }

func (c *ctx) opt() *store.Pilot {
	if !c.loaded {
		c.pilot, _ = c.a.optionalPilot(c.r)
		c.loaded = true
	}
	return c.pilot
}

func (c *ctx) me() (*store.Pilot, error) {
	p := c.opt()
	if p == nil {
		return nil, herr(http.StatusUnauthorized, "login required")
	}
	return p, nil
}

func (c *ctx) pid() int64 {
	if p := c.opt(); p != nil {
		return p.ID
	}
	return 0
}

func (c *ctx) param(k string) string { return c.params[k] }

func (c *ctx) paramInt(k string) (int64, error) {
	n, err := strconv.ParseInt(c.params[k], 10, 64)
	if err != nil {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

func (c *ctx) q(k string) string { return c.r.URL.Query().Get(k) }

func (c *ctx) qs(k, def string) string {
	if v, ok := c.r.URL.Query()[k]; ok && len(v) > 0 {
		return v[0]
	}
	return def
}

func (c *ctx) qi(k string, def int) int {
	v := c.q(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// qr — целое из query с границами как у FastAPI Query(ge, le).
func (c *ctx) qr(k string, def, lo, hi int) (int, error) {
	v := c.q(k)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, herr(422, "invalid "+k)
	}
	return n, nil
}

func (c *ctx) qb(k string) bool {
	switch strings.ToLower(c.q(k)) {
	case "1", "true", "yes", "on", "t", "y":
		return true
	}
	return false
}

// body читает JSON-объект; пустое тело — пустой объект.
func (c *ctx) body() (M, error) {
	defer c.r.Body.Close()
	var m M
	err := json.NewDecoder(c.r.Body).Decode(&m)
	if err == io.EOF {
		return M{}, nil
	}
	if err != nil {
		return nil, herr(422, "invalid json")
	}
	if m == nil {
		m = M{}
	}
	return m, nil
}

func (c *ctx) bind(dst any) error {
	defer c.r.Body.Close()
	if err := json.NewDecoder(c.r.Body).Decode(dst); err != nil {
		return herr(422, "invalid json")
	}
	return nil
}

func (c *ctx) exec(q string, args ...any) error {
	_, err := c.db().ExecContext(c, q, args...)
	return err
}

func (c *ctx) insert(q string, args ...any) (int64, error) {
	res, err := c.db().ExecContext(c, q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// rows возвращает строки как карты по именам колонок.
func (c *ctx) rows(q string, args ...any) ([]M, error) {
	rs, err := c.db().QueryContext(c, q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil {
		return nil, err
	}
	out := []M{}
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(M, len(cols))
		for i, k := range cols {
			switch v := vals[i].(type) {
			case []byte:
				m[k] = string(v)
			case time.Time:
				m[k] = store.Stamp(v)
			default:
				m[k] = v
			}
		}
		out = append(out, m)
	}
	return out, rs.Err()
}

func (c *ctx) row(q string, args ...any) (M, error) {
	rs, err := c.rows(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (c *ctx) strs(q string, args ...any) ([]string, error) {
	rs, err := c.db().QueryContext(c, q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := []string{}
	for rs.Next() {
		var s sql.NullString
		if err := rs.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s.String)
	}
	return out, rs.Err()
}

func (c *ctx) count(q string, args ...any) (int, error) {
	var n sql.NullFloat64
	err := c.db().QueryRowContext(c, q, args...).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return int(n.Float64), err
}

func (c *ctx) client() string { return clientOf(c.r) }

func clientOf(r *http.Request) string {
	if strings.HasPrefix(r.UserAgent(), "StarTyping-") {
		return "desktop"
	}
	if strings.Contains(r.Referer(), "/mobile-module/") {
		return "mobile"
	}
	if r.Header.Get("Authorization") != "" && !strings.Contains(r.Header.Get("Cookie"), "st_token=") {
		return "mobile"
	}
	return "web"
}

func (c *ctx) uiLang() string {
	v := c.r.Header.Get("X-UI-Lang")
	if v == "" {
		if ck, err := c.r.Cookie("st_ui_lang"); err == nil {
			v = ck.Value
		}
	}
	v = cut(strings.ToLower(strings.TrimSpace(v)), 2)
	switch v {
	case "ru", "uk", "en", "de", "es", "fr", "it":
		return v
	}
	return ""
}

// log пишет занятие в журнал пилота.
func (c *ctx) log(e store.StudyEvent) (bool, error) {
	if e.Client == "" {
		e.Client = c.client()
	}
	return c.a.DB.AddStudy(c, c.pid(), e)
}

// --- динамические значения JSON ---

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case bool:
		if x {
			return 1
		}
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

func integer(v any) int { return int(num(v)) }

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case M:
		return len(x) > 0
	}
	return num(v) != 0
}

func obj(v any) M {
	if m, ok := v.(M); ok && m != nil {
		return m
	}
	return M{}
}

func arr(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case []M:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return []any{}
}

func strList(v any) []string {
	out := []string{}
	for _, x := range arr(v) {
		out = append(out, str(x))
	}
	return out
}

func getS(m M, k, def string) string {
	if v, ok := m[k]; ok && v != nil {
		return str(v)
	}
	return def
}

func getI(m M, k string, def int) int {
	if v, ok := m[k]; ok && v != nil {
		return integer(v)
	}
	return def
}

func getF(m M, k string, def float64) float64 {
	if v, ok := m[k]; ok && v != nil {
		return num(v)
	}
	return def
}

func getB(m M, k string, def bool) bool {
	if v, ok := m[k]; ok && v != nil {
		return truthy(v)
	}
	return def
}

func toJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func parseObj(s string) M {
	var m M
	if json.Unmarshal([]byte(s), &m) != nil || m == nil {
		return M{}
	}
	return m
}

func parseAny(s string, def any) any {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return def
	}
	return v
}

func clone(m M) M {
	out := make(M, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func rlen(s string) int { return len([]rune(s)) }

func roundN(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.RoundToEven(v*p) / p
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func today() string { return time.Now().Format("2006-01-02") }

func nowStamp() string { return store.Stamp(time.Now()) }

func unixNow() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func isoTime(v any) any {
	s := str(v)
	if s == "" {
		return nil
	}
	t := store.ParseStamp(s)
	if t.IsZero() {
		return s
	}
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02T15:04:05")
	}
	return t.Format("2006-01-02T15:04:05.000000")
}

func page[T any](xs []T, off, lim int) []T {
	off = clamp(off, 0, len(xs))
	end := min(len(xs), off+max(0, lim))
	return xs[off:end]
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
