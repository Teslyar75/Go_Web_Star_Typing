package api

import (
	"embed"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/authjwt"
)

//go:embed guidedata
var s9Guide embed.FS

func init() {
	on("GET", "/api/meta", s9Meta)
	on("GET", "/api/guide/content", s9GuideMeta)
	on("GET", "/api/guide/content/{category}", s9GuideCat)
	on("GET", "/api/guide/parity", s9GuideParity)
	on("GET", "/api/updates/status", s9UpdatesStatus)
	on("POST", "/api/updates/apply", s9UpdatesApply)
	on("POST", "/api/migrate/pilot", s9MigratePilot)
	on("POST", "/api/migrate/bundle", s9MigrateBundle)
	on("GET", "/api/portal", s9PortalGet)
	on("GET", "/api/portal/", s9PortalGet)
	on("POST", "/api/portal/creds", s9PortalCreds)
	on("POST", "/api/portal/sync", s9PortalSync)
	on("POST", "/api/portal/result", s9PortalResult)
}

func s9Meta(c *ctx) (any, error) {
	return M{"app": "Star Typing Web", "desktop_version": "unknown", "repo": "Go_Web_Star_Typing"}, nil
}

func guideLang(lang string) string {
	code := strings.ToLower(strings.Split(strings.ReplaceAll(orEmpty(lang, "ru"), "_", "-"), "-")[0])
	switch code {
	case "ru", "en", "uk", "de":
		return code
	}
	return "ru"
}

func guideRead(path string) (M, error) {
	raw, err := s9Guide.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m M
	if json.Unmarshal(raw, &m) != nil {
		return nil, errString("bad json")
	}
	return m, nil
}

func guideMetaOf(lang string) M {
	code := guideLang(lang)
	if m, err := guideRead("guidedata/" + code + "/meta.json"); err == nil {
		return m
	}
	full, _ := guideRead("guidedata/" + code + ".json")
	if full == nil {
		full, _ = guideRead("guidedata/ru.json")
	}
	intros, _ := full["intros"].(map[string]any)
	count := func(v any) int {
		if a, ok := v.([]any); ok {
			return len(a)
		}
		return 0
	}
	return M{"lang": code, "counts": M{
		"jokes": count(full["jokes"]), "facts": count(full["facts"]),
		"intros_joke": count(intros["joke"]), "intros_fact": count(intros["fact"]), "intros_any": count(intros["any"]),
		"system": count(full["system"]),
	}, "categories": []string{"jokes", "facts", "intros", "system"}, "source": "My_Stamina stamina/guide_content (desktop guide_idle)"}
}

func guideParity() M {
	out := M{}
	for _, lang := range []string{"ru", "en", "uk", "de"} {
		m := guideMetaOf(lang)
		if c, ok := m["counts"].(map[string]any); ok {
			out[lang] = c
		} else {
			out[lang] = m["counts"]
		}
	}
	return out
}

func s9GuideMeta(c *ctx) (any, error) {
	m := guideMetaOf(c.qs("lang", "ru"))
	m["langs"] = []string{"ru", "en", "uk", "de"}
	m["parity"] = guideParity()
	return m, nil
}

func s9GuideCat(c *ctx) (any, error) {
	cat := c.param("category")
	switch cat {
	case "jokes", "facts", "intros", "system":
	default:
		return nil, herr(404, "unknown category: "+cat)
	}
	code := guideLang(c.qs("lang", "ru"))
	if m, err := guideRead("guidedata/" + code + "/" + cat + ".json"); err == nil {
		return m, nil
	}
	full, err := guideRead("guidedata/" + code + ".json")
	if err != nil {
		return nil, herr(404, cat)
	}
	if cat == "intros" {
		return M{"lang": code, "intros": full["intros"]}, nil
	}
	if cat == "system" {
		return M{"lang": code, "items": full["system"]}, nil
	}
	return M{"lang": code, "items": full[cat]}, nil
}

func s9GuideParity(c *ctx) (any, error) {
	m := guideMetaOf("ru")
	return M{"desktop_ref": M{"repo": "Teslyar75/My_Stamina", "path": "stamina/guide_content/ru.json", "langs": []string{"ru"}, "counts": m["counts"]}, "web": guideParity()}, nil
}

func updatesBase() string {
	return strings.TrimRight(envOr("WEB_UPDATE_URL", "http://host.docker.internal:8766"), "/")
}

func updatesHeaders() map[string]string {
	if tok := os.Getenv("WEB_UPDATE_TOKEN"); tok != "" {
		return map[string]string{"X-Web-Update": tok}
	}
	return nil
}

func s9UpdatesStatus(c *ctx) (any, error) {
	code, data, err := httpJSON("GET", updatesBase()+"/status", updatesHeaders(), nil, 8*time.Second)
	if err != nil {
		return M{"ok": false, "available": false, "reason": "bridge_down"}, nil
	}
	if code >= 400 {
		return M{"ok": false, "available": false, "reason": "http_" + itoa(code)}, nil
	}
	var m M
	if json.Unmarshal(data, &m) != nil {
		return M{"ok": false, "available": false, "reason": "bridge_down"}, nil
	}
	m["available"] = truthy(m["can_apply"])
	return m, nil
}

func (c *ctx) isDeveloper() bool {
	p := c.opt()
	if p == nil {
		return false
	}
	names := map[string]bool{}
	for _, x := range strings.Split(c.a.DevPilots, ",") {
		x = strings.TrimSpace(strings.ToLower(x))
		if x != "" {
			names[x] = true
		}
	}
	if names[itoa64(p.ID)] {
		return true
	}
	if !c.a.Public && names[strings.ToLower(p.Callsign)] {
		return true
	}
	row, _ := c.row(`SELECT github_login, github_ok, github_checked FROM pilots WHERE id=?`, p.ID)
	if row == nil || str(row["github_login"]) == "" {
		return false
	}
	age := time.Now().Unix() - int64(integer(row["github_checked"]))
	return truthy(row["github_ok"]) && age < 7*24*3600
}

func s9UpdatesApply(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	_ = p
	if c.a.Public && !c.isDeveloper() {
		return nil, herr(403, "developer access required")
	}
	code, data, err := httpJSON("POST", updatesBase()+"/apply", updatesHeaders(), M{}, 600*time.Second)
	if err != nil {
		return nil, herr(502, "update_bridge_down")
	}
	if code >= 400 {
		return nil, herr(502, "update_http_"+itoa(code))
	}
	var m any
	if json.Unmarshal(data, &m) != nil {
		return M{"ok": true}, nil
	}
	return m, nil
}

func s9MigrateOne(c *ctx, body M) (M, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	cs := strings.TrimSpace(str(body["callsign"]))
	if cs == "" {
		return nil, herr(400, "callsign required")
	}
	if !strings.EqualFold(cs, me.Callsign) {
		return nil, herr(403, "can import only into the logged-in pilot")
	}
	display := orEmpty(body["display_name"], orEmpty(body["name"], cs))
	xp := integer(body["xp"])
	if xp > me.XP {
		me.XP = xp
	}
	if s := str(body["skin"]); s != "" {
		me.Skin = s
	}
	if s := str(body["accent"]); s != "" {
		me.Accent = s
	}
	me.DisplayName = display
	if pin := str(body["pin"]); pin != "" {
		if h, err := authjwt.HashPIN(pin); err == nil {
			me.PINHash = h
		}
	}
	if av := str(body["avatar_data"]); av != "" {
		me.AvatarData = av
	}
	if err := c.a.DB.UpdatePilot(c, me); err != nil {
		return nil, err
	}
	imported := 0
	if arr, ok := body["sessions"].([]any); ok {
		for i, x := range arr {
			if i >= 200 {
				break
			}
			s, _ := x.(map[string]any)
			if s == nil {
				continue
			}
			_, _ = c.insert(`INSERT INTO typing_sessions(pilot_id, text_id, mode, lang, chars, typed, errors, elapsed, cpm, acc, rhythm, best_streak, created_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				me.ID, s["text_id"], orEmpty(s["mode"], "cargo"), orEmpty(s["lang"], "en"),
				integer(s["chars"]), integer(s["typed"]), integer(s["errors"]), num(s["elapsed"]),
				num(s["cpm"]), num(s["acc"]), num(s["rhythm"]), integer(s["best_streak"]), nowStamp())
			imported++
		}
	}
	return M{"id": me.ID, "updated": true, "sessions_imported": imported, "xp": me.XP}, nil
}

func s9MigratePilot(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	return s9MigrateOne(c, b)
}

func s9MigrateBundle(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if arr, ok := b["pilots"].([]any); ok {
		out := []M{}
		for _, x := range arr {
			m, _ := x.(map[string]any)
			if m == nil || str(m["callsign"]) == "" {
				continue
			}
			one, err := s9MigrateOne(c, m)
			if err != nil {
				return nil, err
			}
			out = append(out, one)
		}
		return M{"imported": len(out), "pilots": out}, nil
	}
	return s9MigrateOne(c, b)
}

func (c *ctx) portalRow() (M, error) {
	pid := c.pid()
	row, err := c.row(`SELECT * FROM pilot_portal WHERE pilot_id=?`, pid)
	if err != nil {
		return nil, err
	}
	if row != nil {
		return row, nil
	}
	if _, err := c.insert(`INSERT INTO pilot_portal(pilot_id, mt_username, mt_apekey, mt_cache, portal_json, zen_acct_src) VALUES(?,'','','','','all')`, pid); err != nil {
		return nil, err
	}
	return c.row(`SELECT * FROM pilot_portal WHERE pilot_id=?`, pid)
}

// portalPack — ответ панели «Бортжурнала». Сводка та же, что в таблице под ней (portal_state).
func portalPack(c *ctx, row M) (M, error) {
	src := str(row["zen_acct_src"])
	if src != "all" && src != "st" && src != "mt" {
		src = "all"
	}
	stats, err := s2PortalStats(c, nil)
	if err != nil {
		return nil, err
	}
	cache := parseObj(str(row["mt_cache"]))
	pace := stats["average_pace"]
	sum, n := 0.0, 0
	for _, r := range arr(cache["results_raw"]) { // последние результаты по ApeKey точнее рекордов
		if w := num(obj(r)["wpm"]); w != 0 {
			sum += w
			n++
		}
	}
	if n > 0 {
		pace = s2RoundInt(sum / float64(n))
	}
	return M{
		"username": str(row["mt_username"]), "has_key": str(row["mt_apekey"]) != "", "src": src,
		"fetched_at": num(cache["fetched_at"]), "warning": orEmpty(cache["warning"], ""),
		"summary": stats[map[string]string{"all": "merged", "st": "ours", "mt": "mt"}[src]], "pace": pace,
	}, nil
}

// portalReply — строка пилота после изменений и статус синхронизации.
func portalReply(c *ctx, extra M) (any, error) {
	row, err := c.portalRow()
	if err != nil {
		return nil, err
	}
	out, err := portalPack(c, row)
	if err != nil {
		return nil, err
	}
	for k, v := range extra {
		out[k] = v
	}
	return out, nil
}

func s9PortalGet(c *ctx) (any, error) { return portalReply(c, nil) }

func s9PortalCreds(c *ctx) (any, error) {
	row, err := c.portalRow()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	user := cut(strings.TrimSpace(str(b["username"])), 64)
	key := str(row["mt_apekey"])
	if _, ok := b["apekey"]; ok && b["apekey"] != nil {
		key = cut(strings.TrimSpace(str(b["apekey"])), 128)
	}
	src := str(row["zen_acct_src"])
	if s := str(b["src"]); s == "all" || s == "st" || s == "mt" {
		src = s
	}
	if err := c.exec(`UPDATE pilot_portal SET mt_apekey=?, zen_acct_src=? WHERE pilot_id=?`, key, src, c.pid()); err != nil {
		return nil, err
	}
	if err := portalSetUser(c, user); err != nil {
		return nil, err
	}
	return portalReply(c, nil)
}

// portalSetUser — ник один на пилота: панель журнала, таблица и мостик видят его же.
// Профиль прежнего ника убираем.
func portalSetUser(c *ctx, name string) error {
	if _, err := c.portalRow(); err != nil {
		return err
	}
	if _, err := s2PortalState(c); err != nil {
		return err
	}
	if err := c.exec(`UPDATE pilot_portal SET mt_username=?, mt_cache='' WHERE pilot_id=? AND mt_username<>?`, name, c.pid(), name); err != nil {
		return err
	}
	return c.exec(`UPDATE portal_state SET mt_username=?, mt_profile='', fetched_at=0, last_attempt=0
		WHERE pilot_id=? AND mt_username<>?`, name, c.pid(), name)
}

// portalSaveProfile — скачанный профиль сразу и в таблицу, и в кэш панели.
// results=nil оставляет прежние результаты.
func portalSaveProfile(c *ctx, user string, profile any, now float64, results []any, warning string) error {
	row, err := c.portalRow()
	if err != nil {
		return err
	}
	if results == nil {
		results = arr(parseObj(str(row["mt_cache"]))["results_raw"])
	}
	if results == nil {
		results = []any{}
	}
	cache := M{"fetched_at": now, "username": user, "profile": profile, "results_raw": results,
		"summary": s2SummarizeMT(obj(profile)), "warning": warning}
	if err := c.exec(`UPDATE pilot_portal SET mt_cache=? WHERE pilot_id=? AND mt_username=?`, toJSON(cache), c.pid(), user); err != nil {
		return err
	}
	return c.exec(`UPDATE portal_state SET mt_profile=?, fetched_at=? WHERE pilot_id=? AND mt_username=?`, toJSON(profile), now, c.pid(), user)
}

// portalAdopt — ник и профиль, сохранённые панелью до объединения или перенесённые с десктопа.
func portalAdopt(c *ctx) error {
	row, err := c.row(`SELECT mt_username, mt_cache FROM pilot_portal WHERE pilot_id=?`, c.pid())
	if err != nil || row == nil {
		return err
	}
	name := strings.TrimSpace(str(row["mt_username"]))
	if name == "" {
		return nil
	}
	cache := parseObj(str(row["mt_cache"]))
	profile, fetched := "", 0.0
	if truthy(cache["profile"]) && strings.EqualFold(str(cache["username"]), name) {
		profile, fetched = toJSON(cache["profile"]), num(cache["fetched_at"])
	}
	return c.exec(`UPDATE portal_state SET mt_username=?, mt_profile=?, fetched_at=? WHERE pilot_id=? AND mt_username=''`,
		name, profile, fetched, c.pid())
}

// portalError — код ошибки Monkeytype словами, как в stamina/monkeytype.py.
func portalError(code string) string {
	switch code {
	case "rate_limit":
		return "Лимит запросов Monkeytype — попробуйте позже"
	case "not_found":
		return "Пилот Monkeytype не найден"
	case "offline":
		return "Нет связи с Monkeytype (офлайн?)"
	case "http_470":
		return "Неверный ApeKey"
	case "http_471":
		return "ApeKey отключён"
	case "http_472":
		return "Срок ApeKey истёк"
	}
	return "Monkeytype: ошибка " + strings.TrimPrefix(code, "http_")
}

func s9PortalSync(c *ctx) (any, error) {
	st, err := s2PortalState(c)
	if err != nil {
		return nil, err
	}
	row, err := c.portalRow()
	if err != nil {
		return nil, err
	}
	user, now := strings.TrimSpace(str(row["mt_username"])), unixNow()
	if user == "" {
		return nil, herr(400, "username required")
	}
	if until := num(st["backoff_until"]); now < until {
		return portalReply(c, M{"status": "backoff", "retry_in": int(until - now)})
	}
	if last := num(st["fetched_at"]); last > 0 && now-last < s2SyncInterval && !c.qb("force") {
		return portalReply(c, M{"status": "fresh"})
	}
	profile, ferr := s2FetchProfile(c, user)
	if ferr != nil {
		if ferr.Error() == "rate_limit" {
			if err := c.exec(`UPDATE portal_state SET backoff_until=? WHERE pilot_id=?`, now+s2SyncBackoff, c.pid()); err != nil {
				return nil, err
			}
		}
		return nil, herr(502, portalError(ferr.Error()))
	}
	var results []any
	warning := ""
	if key := str(row["mt_apekey"]); key != "" {
		data, rerr := s2MTGet(c, "/results?limit=10", key)
		if rerr != nil {
			warning = portalError(rerr.Error())
		} else if results = arr(data); results == nil {
			results = []any{}
		}
	}
	if err := portalSaveProfile(c, user, profile, now, results, warning); err != nil {
		return nil, err
	}
	return portalReply(c, M{"status": "ok"})
}

func s9PortalResult(c *ctx) (any, error) {
	row, err := c.portalRow()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	st := parseObj(str(row["portal_json"]))
	var results []any
	if arr, ok := st["results"].([]any); ok {
		results = arr
	}
	results = append(results, M{
		"ts": unixNow(), "wpm": num(b["wpm"]), "raw": num(b["raw"]), "acc": num(b["acc"]),
		"consistency": num(b["consistency"]), "time": num(b["time"]), "mode": orEmpty(b["mode"], "time"),
		"mode2": b["mode2"], "language": orEmpty(b["language"], "english"), "chars": b["chars"], "words": integer(b["words"]),
	})
	if len(results) > 5000 {
		results = results[len(results)-5000:]
	}
	st["results"] = results
	if err := c.exec(`UPDATE pilot_portal SET portal_json=? WHERE pilot_id=?`, toJSON(st), c.pid()); err != nil {
		return nil, err
	}
	return portalReply(c, nil)
}
