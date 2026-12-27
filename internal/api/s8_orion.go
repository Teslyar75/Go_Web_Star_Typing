package api

import (
	"crypto/hmac"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

func init() {
	on("GET", "/api/orion/asr/status", s8OrionASRStatus)
	on("POST", "/api/orion/asr", s8OrionASR)
	on("GET", "/api/orion/config", s8OrionConfig)
	on("PUT", "/api/orion/mode", s8OrionMode)
	on("POST", "/api/orion/chat", s8OrionChat)
	on("GET", "/api/orion/messages", s8OrionMessages)
	on("POST", "/api/orion/remember", s8OrionRemember)
	on("DELETE", "/api/orion/messages", s8OrionClear)
	on("GET", "/api/orion/archive", s8OrionArchive)
	on("GET", "/api/orion/tasks", s8OrionTasks)
	on("POST", "/api/orion/tasks", s8OrionTaskPlan)
	on("POST", "/api/orion/tasks/{tid}/step", s8OrionTaskStep)
	on("POST", "/api/orion/tasks/{tid}/finish", s8OrionTaskFinish)
	on("GET", "/api/orion/proposals", s8OrionProposals)
	on("POST", "/api/orion/proposals", s8OrionProposalCreate)
	on("GET", "/api/orion/admin/settings", s8OrionAdminGet)
	on("PUT", "/api/orion/admin/settings", s8OrionAdminPut)
	on("POST", "/api/orion/admin/role", s8OrionAdminRole)
	on("GET", "/api/orion/admin/audit", s8OrionAdminAudit)
	on("GET", "/api/orion/agents", s8OrionAgents)
	on("PUT", "/api/orion/auto-switch", s8OrionAutoSwitch)
	on("PUT", "/api/orion/agents/{agent_id}/spare", s8OrionSpare)
	on("POST", "/api/orion/agents", s8OrionAgentCreate)
	on("PUT", "/api/orion/agents/{agent_id}", s8OrionAgentUpdate)
	on("POST", "/api/orion/agents/{agent_id}/activate", s8OrionAgentActivate)
	on("DELETE", "/api/orion/agents/{agent_id}", s8OrionAgentDelete)
	on("GET", "/api/orion/health", s8OrionHealth)
}

var (
	orionRateMu sync.Mutex
	orionRate   = map[string][]time.Time{}
	orionModes  = map[string]bool{"guide": true, "byo": true, "hosted": true, "contributor": true}
)

func orionRateOK(key string, limit int, window time.Duration) bool {
	orionRateMu.Lock()
	defer orionRateMu.Unlock()
	now := time.Now()
	var keep []time.Time
	for _, t := range orionRate[key] {
		if now.Sub(t) <= window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max(1, limit) {
		orionRate[key] = keep
		return false
	}
	orionRate[key] = append(keep, now)
	return true
}

func (c *ctx) orionRoles() map[string]bool {
	out := map[string]bool{}
	if c.opt() == nil {
		return out
	}
	rows, _ := c.rows(`SELECT role FROM orion_roles WHERE pilot_id=?`, c.pid())
	for _, r := range rows {
		out[str(r["role"])] = true
	}
	return out
}

func (c *ctx) orionFlag(key string, envDefault bool) bool {
	if !envDefault {
		return false
	}
	row, _ := c.row(`SELECT value FROM orion_settings WHERE key=?`, key)
	if row == nil {
		return true
	}
	return truthy(row["value"])
}

func orionHostedOK() bool {
	return envOr("ORION_LLM_BASE_URL", "") != "" && envOr("ORION_LLM_MODEL", "") != "" && envOr("ORION_LLM_API_KEY", "") != ""
}

func (c *ctx) orionModeStatus() []M {
	roles := c.orionRoles()
	hostedOn := c.orionFlag("hosted_enabled", envOn("ORION_HOSTED_ENABLED"))
	contribOn := c.orionFlag("contrib_enabled", envOn("ORION_CONTRIB_ENABLED"))
	out := []M{{"id": "guide", "available": true, "reason": "", "capabilities": M{"text": true, "images": false}}}
	byoReason := ""
	if c.opt() == nil {
		byoReason = "login"
	}
	out = append(out, M{"id": "byo", "available": c.opt() != nil, "reason": byoReason, "capabilities": M{"text": true, "images": true}})
	hr := ""
	if !hostedOn || !orionHostedOK() {
		hr = "disabled"
	} else if !roles["supporter"] {
		hr = "supporter_only"
	}
	out = append(out, M{"id": "hosted", "available": hr == "", "reason": hr, "capabilities": M{"text": true, "images": envOn("ORION_LLM_VISION")}})
	cr := ""
	if !contribOn {
		cr = "disabled"
	} else if !roles["contributor"] {
		cr = "contributor_only"
	}
	out = append(out, M{"id": "contributor", "available": cr == "", "reason": cr, "capabilities": M{"text": true, "images": false, "proposals": true}})
	return out
}

func (c *ctx) orionCurrentMode() string {
	if c.opt() == nil {
		return "guide"
	}
	row, _ := c.row(`SELECT mode FROM orion_prefs WHERE pilot_id=?`, c.pid())
	if row != nil && orionModes[str(row["mode"])] {
		return str(row["mode"])
	}
	return "guide"
}

func orionGuideReply(text string) string {
	low := strings.ToLower(text)
	pairs := [][2]any{
		{[]string{"скорочт", "speed", "книг"}, "Скорочтение: ОБЗОР → «Книга» или «Тренажёр»; темп меняй стрелками ↑/↓."},
		{[]string{"англ", "english", "слов", "карт"}, "Английский: ОБЗОР → «Звёздные карты» — наборы слов страницами; повтор — «Повторение»."},
		{[]string{"радио", "radio"}, "Радиорубка: ОБЗОР → станции и избранное; громкость — колесо или ←/→."},
		{[]string{"отдых", "игр", "lounge"}, "Кают-компания: Snake, Tetris, Breakout — рекорды сохраняются."},
		{[]string{"настрой", "скин", "тем", "setting"}, "Настройки: ОБЗОР → «Скины», «Вариант интерфейса», «Звук»."},
		{[]string{"задач", "task", "прогресс"}, "Задачи Ориона: ОБЗОР → «Задачи» — шкалы от красного к зелёному по весу шагов."},
		{[]string{"ключ", "ии", "ai", "агент", "режим"}, "Сейчас отвечаю я, гид с заготовленными фразами. Чтобы заселить ИИ-агента, нажмите «ЗАСЕЛИТЬ ИИ-АГЕНТА» вверху чата: это бесплатно. Подробнее — «КАК ЭТО РАБОТАЕТ»."},
		{[]string{"печат", "мостик", "typing", "клав"}, "Мостик: печатай текст миссии; Esc — пауза, F5 — заново, «Тепловая карта» — ошибки по клавишам."},
	}
	for _, p := range pairs {
		for _, k := range p[0].([]string) {
			if strings.Contains(low, k) {
				return p[1].(string)
			}
		}
	}
	return "Я бортовой гид Star Typing. Спросите про печать, английский, радио, скорочтение или настройки."
}

func (c *ctx) orionPref() (M, error) {
	row, err := c.row(`SELECT * FROM orion_prefs WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	if row == nil {
		if err := c.exec(`INSERT INTO orion_prefs(pilot_id, mode, active_agent, auto_switch) VALUES(?,'guide','',1)`, c.pid()); err != nil {
			return nil, err
		}
		return c.row(`SELECT * FROM orion_prefs WHERE pilot_id=?`, c.pid())
	}
	return row, nil
}

func (c *ctx) orionEnsureAgent() error {
	row, err := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id='orion'`, c.pid())
	if err != nil {
		return err
	}
	if row == nil {
		if _, err := c.insert(`INSERT INTO orion_agents(pilot_id, agent_id, name, kind, access, enabled, provider, base_url, model, vision, manners, note, voice, fallback)
			VALUES(?,?,?,?,?,1,'openai','',?,0,'',?,'ship','')`,
			c.pid(), "orion", "Орион", "opencode", "commander", "freellmapi/gemini-3.5-flash-lite",
			"Бортовой разум: доклад отсека, порядок на корабле, новый функционал"); err != nil {
			return err
		}
		pref, err := c.orionPref()
		if err != nil {
			return err
		}
		if str(pref["active_agent"]) == "" {
			_ = c.exec(`UPDATE orion_prefs SET active_agent='orion' WHERE pilot_id=?`, c.pid())
		}
		return nil
	}
	if strings.TrimSpace(str(row["model"])) == "" {
		_ = c.exec(`UPDATE orion_agents SET model=? WHERE id=?`, "freellmapi/gemini-3.5-flash-lite", row["id"])
	}
	if str(row["kind"]) != "opencode" {
		_ = c.exec(`UPDATE orion_agents SET kind='opencode' WHERE id=?`, row["id"])
	}
	return nil
}

func (c *ctx) orionAgentOut(a M) M {
	return M{
		"id": a["id"], "agent_id": a["agent_id"], "name": a["name"], "kind": a["kind"], "access": c.orionAccess(str(a["access"])),
		"enabled": truthy(a["enabled"]), "provider": a["provider"], "base_url": a["base_url"], "model": a["model"],
		"vision": truthy(a["vision"]), "manners": a["manners"], "note": a["note"], "voice": orEmpty(a["voice"], "ship"),
		"needs_key": str(a["kind"]) == "openai_compat", "fallback": a["fallback"],
	}
}

func orionOpencodeURL() string {
	if u := envOr("ORION_OPENCODE_URL", ""); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "http://127.0.0.1:4096"
}

func (c *ctx) orionDev() bool {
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
	if !c.a.Public && names[strings.ToLower(p.Callsign)] {
		return true
	}
	return names[itoa64(p.ID)]
}

func itoa64(n int64) string { return itoa(int(n)) }

func (c *ctx) orionOpencodeAllowed() bool {
	if !c.a.Public {
		return true
	}
	return c.orionDev()
}

func orionOpencodeStatus() M {
	base := orionOpencodeURL()
	code, data, err := httpJSON("GET", base+"/health", nil, nil, 2*time.Second)
	if err != nil || code != 200 {
		return M{"available": false, "cli": "", "model": envOr("ORION_OPENCODE_MODEL", ""), "reason": "bridge_down", "url": base, "port": nil}
	}
	var m M
	_ = json.Unmarshal(data, &m)
	cli := str(m["cli"])
	return M{"available": cli != "", "cli": cli, "model": orEmpty(m["model"], envOr("ORION_OPENCODE_MODEL", "")), "reason": map[bool]string{true: "", false: "no_cli"}[cli != ""], "url": base, "port": m["port"]}
}

func s8OrionASRStatus(c *ctx) (any, error) {
	return M{"ok": false, "reason": "vosk not installed", "model": nil}, nil
}

func s8OrionASR(c *ctx) (any, error) {
	who := "anon"
	if p := c.opt(); p != nil {
		who = "p" + itoa64(p.ID)
	}
	if !orionRateOK("orion-asr:"+who, 60, time.Minute) {
		return nil, herr(429, "rate_limited")
	}
	return nil, herr(503, "vosk not installed")
}

func s8OrionConfig(c *ctx) (any, error) {
	oc := M{"available": false, "cli": "", "model": "", "reason": "opencode_owner_only", "url": "", "port": nil}
	pid := int64(0)
	if p := c.opt(); p != nil {
		pid = p.ID
	}
	if c.orionOpencodeAllowed() || pid == 0 && !c.a.Public {
		oc = orionOpencodeStatus()
	}
	roles := []string{}
	for r := range c.orionRoles() {
		roles = append(roles, r)
	}
	cs := ""
	if p := c.opt(); p != nil {
		cs = p.Callsign
	}
	return M{"mode": c.orionCurrentMode(), "modes": c.orionModeStatus(), "roles": roles, "logged_in": c.opt() != nil, "developer": c.isDeveloper(),
		"pilot": cs, "byo_storage": "client", "max_images": 3, "max_image_bytes": 2_000_000, "opencode": oc}, nil
}

func s8OrionMode(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	mode := str(b["mode"])
	var st M
	for _, m := range c.orionModeStatus() {
		if str(m["id"]) == mode {
			st = m
		}
	}
	if st == nil || !truthy(st["available"]) {
		reason := "locked"
		if st != nil {
			reason = orEmpty(st["reason"], "locked")
		}
		return nil, herr(403, reason)
	}
	if _, err := c.orionPref(); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE orion_prefs SET mode=? WHERE pilot_id=?`, mode, c.pid()); err != nil {
		return nil, err
	}
	return M{"mode": mode}, nil
}

func orionCallProvider(provider, base, model, key string, history []M, prompt string, images []string, vision, checkURL bool) (string, error) {
	base = strings.TrimRight(base, "/")
	if checkURL && !safeURL(base) && !strings.Contains(base, "127.0.0.1") && !strings.Contains(base, "localhost") {
		return "", errString("unsafe_url")
	}
	msgs := []M{{"role": "system", "content": orionSystem}}
	for _, h := range history {
		role := "assistant"
		if str(h["role"]) == "user" {
			role = "user"
		}
		msgs = append(msgs, M{"role": role, "content": h["text"]})
	}
	content := any(prompt)
	if vision && len(images) > 0 {
		parts := []M{{"type": "text", "text": prompt}}
		for _, img := range images {
			parts = append(parts, M{"type": "image_url", "image_url": M{"url": img}})
		}
		content = parts
	}
	msgs = append(msgs, M{"role": "user", "content": content})
	headers := map[string]string{"Authorization": "Bearer " + key}
	path := "/chat/completions"
	body := M{"model": model, "messages": msgs}
	if provider == "anthropic" {
		headers = map[string]string{"x-api-key": key, "anthropic-version": "2023-06-01"}
		path = "/v1/messages"
		body = M{"model": model, "max_tokens": 1024, "system": orionSystem, "messages": msgs[1:]}
	}
	code, data, err := httpJSON("POST", base+path, headers, body, 45*time.Second)
	if err != nil {
		return "", errString("provider_error")
	}
	if code >= 400 {
		return "", errString("http_" + itoa(code))
	}
	var m M
	if json.Unmarshal(data, &m) != nil {
		return "", errString("bad_reply")
	}
	if provider == "anthropic" {
		if arr, ok := m["content"].([]any); ok && len(arr) > 0 {
			if part, ok := arr[0].(map[string]any); ok {
				return strings.TrimSpace(str(part["text"])), nil
			}
		}
		return "", errString("empty")
	}
	if ch, ok := m["choices"].([]any); ok && len(ch) > 0 {
		if c0, ok := ch[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				return strings.TrimSpace(str(msg["content"])), nil
			}
		}
	}
	return "", errString("empty")
}

func (c *ctx) orionAskAgent(a M, prompt, key string, history []M, images []string) (string, error) {
	kind := str(a["kind"])
	if kind == "github_bridge" {
		return "", errString("github_bridge_later")
	}
	if kind == "opencode" {
		if !c.orionOpencodeAllowed() {
			return "", errString("opencode_owner_only")
		}
		profile := map[string]string{"commander": "orion-commander", "observer": "orion-recon", "crew": "orion-chat"}[c.orionAccess(str(a["access"]))]
		model := orEmpty(a["model"], envOr("ORION_OPENCODE_MODEL", "freellmapi/gemini-3.5-flash-lite"))
		code, data, err := httpJSON("POST", orionOpencodeURL()+"/chat", nil, M{"prompt": prompt, "model": model, "profile": profile}, 60*time.Second)
		if err != nil {
			return "", errString("opencode_fail")
		}
		var m M
		_ = json.Unmarshal(data, &m)
		if code >= 400 || str(m["error"]) != "" {
			return "", errString(orEmpty(m["error"], "opencode_http_"+itoa(code)))
		}
		reply := strings.TrimSpace(str(m["reply"]))
		if reply == "" {
			return "", errString("empty")
		}
		return reply, nil
	}
	if str(a["base_url"]) == "" || str(a["model"]) == "" || key == "" {
		return "", errString("agent_not_configured")
	}
	var first error
	limits := 0
	for _, model := range append([]string{str(a["model"])}, orionBackups(str(a["base_url"]), str(a["model"]))...) {
		reply, err := orionCallProvider(orEmpty(a["provider"], "openai"), str(a["base_url"]), model, key, history, prompt, images, truthy(a["vision"]), true)
		if err == nil && reply != "" {
			return reply, nil
		}
		if err == nil {
			err = errString("empty")
		}
		if first == nil {
			first = err
		}
		if limits++; err.Error() != "http_429" {
			limits = 0
		}
		if !orionRetry(err.Error()) || limits >= 2 { // два лимита подряд — лимит всего сервиса
			break
		}
	}
	return "", first
}

// orionAccess — права агента на сайте. Сайт общий: читать и менять его файлы может только агент
// разработчика, у остальных — беседа.
func (c *ctx) orionAccess(access string) string {
	if access == "" || !c.isDeveloper() {
		return "crew"
	}
	return access
}

// orionSystem — роль Ориона: её читает каждый онлайн-агент.
const orionSystem = "Ты — Орион, бортовой разум звездолёта Star Typing: член экипажа, а не ассистент в терминале. Характер задаёт пилот: в запросе приходит блок [МАНЕРЫ АГЕНТА] — следуй ему. Если блока нет: вежливый дворецкий с сухой иронией, обращение по позывному или «сэр», ответы короткие (2–5 предложений). Отвечай на языке пилота. Ты советуешь по печати, языкам, скорочтению и разделам: Мостик, Миссии, Свой текст, Бортжурнал, Языки, Скорочтение, Отдых, Радиорубка, Эфир, Орион, Настройки. Отметка [КОРАБЛЬ] показывает открытый раздел. Файлов сайта ты не видишь и менять его не можешь: для этого пилот скачивает программу на компьютер и разрешает агенту менять свою копию."

// orionManners — заготовка характера нового агента.
const orionManners = "Ты — %NAME%, член экипажа звездолёта Star Typing.\n\nХАРАКТЕР: вежливый дворецкий с сухой иронией.\nОБРАЩЕНИЕ: по позывному пилота или «сэр».\nЮМОР: немного, в серьёзных делах — без шуток.\n\nОТВЕТЫ: короткие, 2–5 предложений, как реплика в чате, а не отчёт.\nЯЗЫК: тот, на котором пишет пилот."

// orionBackup: модель не ответила — другая бесплатная модель того же сервиса.
var orionBackup = map[string][]string{
	"https://openrouter.ai/api/v1":                            {"openrouter/free"},
	"https://generativelanguage.googleapis.com/v1beta/openai": {"gemini-3.8-flash", "gemini-3.5-flash-lite", "gemini-3.1-flash-lite"},
	"https://api.groq.com/openai/v1":                          {"openai/gpt-oss-20b", "openai/gpt-oss-120b", "llama-3.3-70b-versatile"},
}

// orionBackups — чем заменить модель. Платную на другую молча не меняем.
func orionBackups(base, model string) []string {
	if model == "openrouter/free" {
		return []string{model} // каждый раз выбирает другую модель сам
	}
	rows := orionBackup[strings.TrimRight(base, "/")]
	if !slices.Contains(rows, model) && !strings.HasSuffix(model, ":free") {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(rows), func(m string) bool { return m == model })
}

// orionRetry — сбой модели, а не ключа, адреса или сети.
func orionRetry(code string) bool {
	return slices.Contains([]string{"empty", "provider_error", "http_404", "http_408", "http_429"}, code) || strings.HasPrefix(code, "http_5")
}

func s8OrionChat(c *ctx) (any, error) {
	who := "anon"
	if p := c.opt(); p != nil {
		who = "p" + itoa64(p.ID)
	}
	limit := 20
	if n := integer(envOr("ORION_CHAT_RATE_PER_MIN", "20")); n > 0 {
		limit = n
	}
	if !orionRateOK("chat:"+who, limit, time.Minute) {
		return nil, herr(429, "rate_limited")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	text := str(b["text"])
	var images []string
	if raw, ok := b["images"].([]any); ok {
		for _, x := range raw {
			d := str(x)
			if !strings.HasPrefix(d, "data:image/") || len(d) > 2_800_000 {
				return nil, herr(400, "bad_image")
			}
			images = append(images, d)
		}
	}
	mode := c.orionCurrentMode()
	stMap := map[string]M{}
	for _, m := range c.orionModeStatus() {
		stMap[str(m["id"])] = m
	}
	if st := stMap[mode]; st == nil || !truthy(st["available"]) {
		mode = "guide"
	}
	var history []M
	if c.opt() != nil {
		rows, err := c.rows(`SELECT role, text, kind FROM orion_messages WHERE pilot_id=? ORDER BY id DESC LIMIT 30`, c.pid())
		if err != nil {
			return nil, err
		}
		for i := len(rows) - 1; i >= 0; i-- {
			k := str(rows[i]["kind"])
			role := str(rows[i]["role"])
			if k == "joke" || k == "fact" || (role != "user" && role != "orion") {
				continue
			}
			history = append(history, M{"role": role, "text": rows[i]["text"]})
		}
		if len(history) > 10 {
			history = history[len(history)-10:]
		}
	}
	reply, used, reason := "", mode, ""
	agentTag, answered, switched, tried := "", "", "", []string{}
	var boarded, off M
	if c.opt() != nil {
		if err := c.orionEnsureAgent(); err != nil {
			return nil, err
		}
		aid := strings.TrimSpace(str(b["agent_id"]))
		if aid == "" && mode != "byo" && mode != "hosted" && mode != "contributor" {
			pref, _ := c.orionPref()
			aid = str(pref["active_agent"])
		}
		if aid != "" {
			row, _ := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
			if row != nil && truthy(row["enabled"]) {
				boarded = row
			} else {
				off = row
			}
		}
	}
	prompt := text
	key := c.r.Header.Get("X-Orion-Key")
	askErr := error(nil)
	if off != nil {
		askErr = errString("agent_off")
	} else if boarded != nil {
		reply, askErr = c.orionAskAgent(boarded, prompt, key, history, images)
		if askErr == nil {
			used, agentTag, answered = "byo", orEmpty(boarded["name"], str(boarded["agent_id"])), str(boarded["agent_id"])
		}
	} else if mode == "byo" {
		cfg, _ := b["byo"].(map[string]any)
		if cfg == nil || str(cfg["base_url"]) == "" || str(cfg["model"]) == "" || key == "" {
			askErr = errString("byo_not_configured")
		} else {
			reply, askErr = orionCallProvider(orEmpty(cfg["provider"], "openai"), str(cfg["base_url"]), str(cfg["model"]), key, history, prompt, images, truthy(cfg["vision"]), true)
		}
	} else if mode == "hosted" {
		reply, askErr = orionCallProvider(envOr("ORION_LLM_PROVIDER", "openai"), envOr("ORION_LLM_BASE_URL", ""), envOr("ORION_LLM_MODEL", ""), envOr("ORION_LLM_API_KEY", ""), history, prompt, images, envOn("ORION_LLM_VISION"), false)
	} else if mode == "contributor" {
		reply = "Режим «Участник разработки»: опиши изменение — я оформлю предложение (ветка/PR, мерж только мейнтейнер). Экран «Предложения» в Настройках Ориона."
	}
	if askErr != nil || (reply == "" && mode != "guide") {
		if askErr != nil {
			reason = askErr.Error()
		} else {
			reason = "empty"
		}
		used = "guide"
		reply = ""
		var spareKeys map[string]string
		_ = json.Unmarshal([]byte(c.r.Header.Get("X-Orion-Spare-Keys")), &spareKeys)
		main := boarded
		if main == nil {
			main = off
		}
		if c.opt() != nil {
			rows, _ := c.rows(`SELECT * FROM orion_agents WHERE pilot_id=? ORDER BY id`, c.pid())
			seen := map[string]bool{}
			if main != nil {
				seen[str(main["agent_id"])] = true
			}
			n := 0
			for _, a := range rows {
				if n >= 4 {
					break
				}
				id := str(a["agent_id"])
				if seen[id] || !truthy(a["enabled"]) {
					continue
				}
				k := spareKeys[id]
				r, err := c.orionAskAgent(a, prompt, k, history, images)
				if err == nil && r != "" {
					reply, used, agentTag, answered = r, "byo", orEmpty(a["name"], id), id
					if main != nil {
						switched = orEmpty(main["name"], str(main["agent_id"]))
					} else {
						switched = mode
					}
					break
				}
				tried = append(tried, orEmpty(a["name"], id))
				n++
			}
		}
	}
	if used == "guide" {
		reply = orionGuideReply(text)
	}
	if c.opt() != nil {
		_, _ = c.insert(`INSERT INTO orion_messages(pilot_id, role, mode, text, images, kind, clip_id, created_at) VALUES(?,?,?,?,?, '', '', ?)`,
			c.pid(), "user", used, text, len(images), nowStamp())
		_, _ = c.insert(`INSERT INTO orion_messages(pilot_id, role, mode, text, images, kind, clip_id, created_at) VALUES(?,?,?,?,0, '', '', ?)`,
			c.pid(), "orion", used, reply, nowStamp())
	}
	caps := stMap[used]
	if caps == nil {
		caps = stMap["guide"]
	}
	aid := answered
	if aid == "" && boarded != nil {
		aid = str(boarded["agent_id"])
	}
	return M{"reply": reply, "mode_used": used, "fallback": used != mode, "reason": reason, "agent": agentTag, "agent_id": aid,
		"switched_from": switched, "tried": tried, "capabilities": caps["capabilities"]}, nil
}

func orionMsgOut(r M) M {
	return M{"id": r["id"], "role": r["role"], "mode": r["mode"], "text": r["text"], "images": r["images"],
		"kind": r["kind"], "clip_id": r["clip_id"], "at": isoTime(r["created_at"])}
}

func s8OrionMessages(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	off, lim := max(0, c.qi("offset", 0)), clamp(c.qi("limit", 20), 1, 50)
	total, err := c.count(`SELECT COUNT(*) FROM orion_messages WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM orion_messages WHERE pilot_id=? ORDER BY id DESC LIMIT ? OFFSET ?`, c.pid(), lim, off)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		items = append(items, orionMsgOut(rows[i]))
	}
	return M{"total": total, "items": items}, nil
}

func s8OrionRemember(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	role := orEmpty(b["role"], "orion")
	if role != "orion" && role != "system" {
		return nil, herr(422, "bad role")
	}
	kind := strings.TrimSpace(str(b["kind"]))
	if kind != "" && kind != "joke" && kind != "fact" {
		return nil, herr(400, "bad_kind")
	}
	text := cut(collapseSpace(str(b["text"])), 4000)
	if text == "" {
		return nil, herr(400, "empty")
	}
	id, err := c.insert(`INSERT INTO orion_messages(pilot_id, role, mode, text, images, kind, clip_id, created_at) VALUES(?,?,?,?,0,?,?,?)`,
		c.pid(), role, cut(orEmpty(b["mode"], "guide"), 16), text, cut(kind, 24), cut(str(b["clip_id"]), 40), nowStamp())
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT * FROM orion_messages WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	return orionMsgOut(row), nil
}

func s8OrionClear(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	n, err := c.count(`SELECT COUNT(*) FROM orion_messages WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	if err := c.exec(`DELETE FROM orion_messages WHERE pilot_id=?`, c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true, "deleted": n}, nil
}

func s8OrionArchive(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(c.q("q")))
	lim := clamp(c.qi("limit", 20), 1, 400)
	rows, err := c.rows(`SELECT * FROM orion_messages WHERE pilot_id=? ORDER BY id DESC`, c.pid())
	if err != nil {
		return nil, err
	}
	items := []M{}
	for _, r := range rows {
		if q != "" && !strings.Contains(strings.ToLower(str(r["text"])), q) {
			continue
		}
		items = append(items, orionMsgOut(r))
		if len(items) >= lim {
			break
		}
	}
	return M{"q": c.q("q"), "items": items, "found": len(items)}, nil
}

func orionTaskView(t M) M {
	var steps []any
	_ = json.Unmarshal([]byte(orEmpty(t["steps_json"], "[]")), &steps)
	if steps == nil {
		steps = []any{}
	}
	total, done := 0.0, 0.0
	for _, s := range steps {
		m, _ := s.(map[string]any)
		w := num(m["weight"])
		if w <= 0 {
			w = 1
		}
		total += w
		if str(m["status"]) == "done" {
			done += w
		}
	}
	pct := 0.0
	if total > 0 {
		pct = roundN(100*done/total, 1)
	}
	if str(t["state"]) == "done" {
		pct = 100
	}
	stale := (str(t["state"]) == "planning" || str(t["state"]) == "working") && unixNow()-num(t["updated"]) > 120
	return M{"id": t["id"], "title": t["title"], "state": t["state"], "steps": steps, "percent": pct, "color": "#6fbf73", "stale": stale}
}

func s8OrionTasks(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM orion_tasks WHERE pilot_id=? ORDER BY id DESC`, c.pid())
	if err != nil {
		return nil, err
	}
	now := unixNow()
	items := []M{}
	for _, t := range rows {
		st := str(t["state"])
		if st == "planning" || st == "working" || now-num(t["updated"]) <= 900 {
			items = append(items, orionTaskView(t))
		}
		if len(items) >= 8 {
			break
		}
	}
	return M{"items": items}, nil
}

func (c *ctx) orionOwnTask() (M, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("tid")
	if err != nil {
		return nil, err
	}
	t, err := c.row(`SELECT * FROM orion_tasks WHERE id=? AND pilot_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, herr(404, "task")
	}
	return t, nil
}

func s8OrionTaskPlan(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	n, err := c.count(`SELECT COUNT(*) FROM orion_tasks WHERE pilot_id=? AND state IN ('planning','working')`, c.pid())
	if err != nil {
		return nil, err
	}
	if n >= 8 {
		return nil, herr(429, "too_many_tasks")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	var steps []M
	if raw, ok := b["steps"].([]any); ok {
		for _, s := range raw {
			m, _ := s.(map[string]any)
			w := num(m["weight"])
			if w < 0 {
				w = 0
			}
			if m["weight"] == nil {
				w = 1
			}
			steps = append(steps, M{"title": cut(str(m["title"]), 120), "weight": w, "status": "pending"})
		}
	}
	id, err := c.insert(`INSERT INTO orion_tasks(pilot_id, title, state, steps_json, updated) VALUES(?,?,'planning',?,?)`,
		c.pid(), cut(str(b["title"]), 200), toJSON(steps), unixNow())
	if err != nil {
		return nil, err
	}
	t, err := c.row(`SELECT * FROM orion_tasks WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	return orionTaskView(t), nil
}

func s8OrionTaskStep(c *ctx) (any, error) {
	t, err := c.orionOwnTask()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	var steps []M
	_ = json.Unmarshal([]byte(str(t["steps_json"])), &steps)
	idx := integer(b["index"])
	if idx < 0 || idx >= len(steps) {
		return nil, herr(400, "index")
	}
	steps[idx]["status"] = str(b["status"])
	state := str(t["state"])
	if state == "planning" {
		state = "working"
	}
	if err := c.exec(`UPDATE orion_tasks SET steps_json=?, state=?, updated=? WHERE id=? AND pilot_id=?`, toJSON(steps), state, unixNow(), t["id"], c.pid()); err != nil {
		return nil, err
	}
	t, _ = c.row(`SELECT * FROM orion_tasks WHERE id=?`, t["id"])
	return orionTaskView(t), nil
}

func s8OrionTaskFinish(c *ctx) (any, error) {
	t, err := c.orionOwnTask()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE orion_tasks SET state=?, updated=? WHERE id=? AND pilot_id=?`, str(b["state"]), unixNow(), t["id"], c.pid()); err != nil {
		return nil, err
	}
	t, _ = c.row(`SELECT * FROM orion_tasks WHERE id=?`, t["id"])
	return orionTaskView(t), nil
}

func orionProposalView(p M) M {
	var tests any
	_ = json.Unmarshal([]byte(orEmpty(p["tests_run"], "[]")), &tests)
	return M{"id": p["id"], "title": p["title"], "description": p["description"], "status": p["status"],
		"branch": p["branch"], "diff": p["diff"], "tests_run": tests, "task_id": p["task_id"]}
}

func s8OrionProposals(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM orion_proposals WHERE pilot_id=? ORDER BY id DESC LIMIT 20`, c.pid())
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(rows))
	for _, p := range rows {
		items = append(items, orionProposalView(p))
	}
	return M{"items": items}, nil
}

func s8OrionProposalCreate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	var st M
	for _, m := range c.orionModeStatus() {
		if str(m["id"]) == "contributor" {
			st = m
		}
	}
	if st == nil || !truthy(st["available"]) {
		return nil, herr(403, orEmpty(st["reason"], "locked"))
	}
	if !orionRateOK("contrib:"+itoa64(c.pid()), 10, time.Hour) {
		return nil, herr(429, "rate_limited")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	steps := []M{{"title": "песочница", "weight": 1, "status": "pending"}, {"title": "изменение", "weight": 4, "status": "pending"}, {"title": "тесты", "weight": 3, "status": "pending"}, {"title": "PR", "weight": 1, "status": "pending"}}
	tid, err := c.insert(`INSERT INTO orion_tasks(pilot_id, title, state, steps_json, updated) VALUES(?,?,'planning',?,?)`,
		c.pid(), cut("Предложение: "+str(b["title"]), 200), toJSON(steps), unixNow())
	if err != nil {
		return nil, err
	}
	id, err := c.insert(`INSERT INTO orion_proposals(pilot_id, title, description, status, branch, diff, tests_run, task_id, created_at) VALUES(?,?,?,'queued','','','[]',?,?)`,
		c.pid(), cut(str(b["title"]), 200), str(b["description"]), tid, nowStamp())
	if err != nil {
		return nil, err
	}
	_ = c.exec(`UPDATE orion_proposals SET branch=? WHERE id=?`, "orion/proposal-"+itoa64(id), id)
	_ = c.exec(`INSERT INTO orion_audit(actor, action, detail, created_at) VALUES(?,?,?,?)`, c.opt().Callsign, "proposal.create", "id="+itoa64(id), nowStamp())
	p, _ := c.row(`SELECT * FROM orion_proposals WHERE id=?`, id)
	return orionProposalView(p), nil
}

func (c *ctx) orionAdmin() error {
	tok := os.Getenv("ORION_ADMIN_TOKEN")
	got := c.r.Header.Get("X-Orion-Admin")
	if tok == "" || got == "" || !hmac.Equal([]byte(tok), []byte(got)) {
		return herr(403, "admin")
	}
	return nil
}

func s8OrionAdminGet(c *ctx) (any, error) {
	if err := c.orionAdmin(); err != nil {
		return nil, err
	}
	return M{"hosted_enabled": c.orionFlag("hosted_enabled", envOn("ORION_HOSTED_ENABLED")),
		"contrib_enabled":    c.orionFlag("contrib_enabled", envOn("ORION_CONTRIB_ENABLED")),
		"env_hosted_enabled": envOn("ORION_HOSTED_ENABLED"), "env_contrib_enabled": envOn("ORION_CONTRIB_ENABLED"),
		"hosted_configured": orionHostedOK()}, nil
}

func s8OrionAdminPut(c *ctx) (any, error) {
	if err := c.orionAdmin(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"hosted_enabled", "contrib_enabled"} {
		if _, ok := b[k]; ok && b[k] != nil {
			_ = c.exec(`INSERT INTO orion_settings(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, b2i(truthy(b[k])))
			_ = c.exec(`INSERT INTO orion_audit(actor, action, detail, created_at) VALUES('admin',?,?,?)`, "settings."+k, str(b[k]), nowStamp())
		}
	}
	return s8OrionAdminGet(c)
}

func s8OrionAdminRole(c *ctx) (any, error) {
	if err := c.orionAdmin(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	p, err := c.a.DB.PilotByCallsign(c, str(b["callsign"]))
	if err != nil || p == nil {
		return nil, herr(404, "pilot")
	}
	role := str(b["role"])
	if role != "supporter" && role != "contributor" {
		return nil, herr(422, "bad role")
	}
	grant := true
	if _, ok := b["grant"]; ok {
		grant = truthy(b["grant"])
	}
	if grant {
		row, _ := c.row(`SELECT id FROM orion_roles WHERE pilot_id=? AND role=?`, p.ID, role)
		if row == nil {
			_, _ = c.insert(`INSERT INTO orion_roles(pilot_id, role) VALUES(?,?)`, p.ID, role)
		}
	} else {
		_ = c.exec(`DELETE FROM orion_roles WHERE pilot_id=? AND role=?`, p.ID, role)
	}
	act := "role.revoke"
	if grant {
		act = "role.grant"
	}
	_ = c.exec(`INSERT INTO orion_audit(actor, action, detail, created_at) VALUES('admin',?,?,?)`, act, p.Callsign+":"+role, nowStamp())
	rows, _ := c.rows(`SELECT role FROM orion_roles WHERE pilot_id=?`, p.ID)
	roles := []string{}
	for _, r := range rows {
		roles = append(roles, str(r["role"]))
	}
	return M{"callsign": p.Callsign, "roles": roles}, nil
}

func s8OrionAdminAudit(c *ctx) (any, error) {
	if err := c.orionAdmin(); err != nil {
		return nil, err
	}
	lim := clamp(c.qi("limit", 50), 1, 200)
	rows, err := c.rows(`SELECT * FROM orion_audit ORDER BY id DESC LIMIT ?`, lim)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(rows))
	for _, r := range rows {
		items = append(items, M{"actor": r["actor"], "action": r["action"], "detail": r["detail"], "at": isoTime(r["created_at"])})
	}
	return M{"items": items}, nil
}

func s8OrionAgents(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	if err := c.orionEnsureAgent(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM orion_agents WHERE pilot_id=? ORDER BY id`, c.pid())
	if err != nil {
		return nil, err
	}
	pref, err := c.orionPref()
	if err != nil {
		return nil, err
	}
	active := orEmpty(pref["active_agent"], "orion")
	found := false
	for _, a := range rows {
		if str(a["agent_id"]) == active {
			found = true
		}
	}
	if !found {
		active = "orion"
		_ = c.exec(`UPDATE orion_prefs SET active_agent='orion' WHERE pilot_id=?`, c.pid())
	}
	items := make([]M, 0, len(rows))
	for _, a := range rows {
		items = append(items, c.orionAgentOut(a))
	}
	return M{"active": active, "auto_switch": truthy(pref["auto_switch"]), "items": items}, nil
}

func s8OrionAutoSwitch(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if _, err := c.orionPref(); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE orion_prefs SET auto_switch=? WHERE pilot_id=?`, b2i(truthy(b["on"])), c.pid()); err != nil {
		return nil, err
	}
	return M{"auto_switch": truthy(b["on"])}, nil
}

func s8OrionSpare(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	aid := c.param("agent_id")
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	spare := cut(str(b["spare"]), 40)
	row, err := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
	if err != nil {
		return nil, err
	}
	ok := spare == ""
	if spare != "" {
		other, _ := c.row(`SELECT id FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), spare)
		ok = other != nil
	}
	if row == nil || !ok {
		return nil, herr(404, "agent")
	}
	if spare == aid {
		return nil, herr(400, "same_agent")
	}
	if err := c.exec(`UPDATE orion_agents SET fallback=? WHERE id=?`, spare, row["id"]); err != nil {
		return nil, err
	}
	row["fallback"] = spare
	return c.orionAgentOut(row), nil
}

func orionCleanID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := cut(b.String(), 40)
	if out == "" {
		return "agent"
	}
	return out
}

func s8OrionAgentCreate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	aid := orionCleanID(orEmpty(b["agent_id"], orEmpty(b["name"], "agent")))
	rows, _ := c.rows(`SELECT agent_id FROM orion_agents WHERE pilot_id=?`, c.pid())
	taken := map[string]bool{}
	for _, r := range rows {
		taken[str(r["agent_id"])] = true
	}
	base, n := aid, 2
	for taken[aid] {
		aid = base + itoa(n)
		n++
	}
	provider := orEmpty(b["provider"], "openai")
	u, model := str(b["base_url"]), str(b["model"])
	if u == "" && provider == "openai" {
		u, model = "https://api.openai.com/v1", orEmpty(model, "gpt-4o-mini")
	}
	if u == "" && provider == "anthropic" {
		u, model = "https://api.anthropic.com", orEmpty(model, "claude-3-5-sonnet-latest")
	}
	manners := orEmpty(strings.TrimSpace(str(b["manners"])), strings.ReplaceAll(orionManners, "%NAME%", orEmpty(b["name"], aid)))
	id, err := c.insert(`INSERT INTO orion_agents(pilot_id, agent_id, name, kind, access, enabled, provider, base_url, model, vision, manners, note, voice, fallback)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,'')`,
		c.pid(), aid, cut(orEmpty(b["name"], aid), 40), orEmpty(b["kind"], "openai_compat"), c.orionAccess(str(b["access"])),
		b2i(getB(b, "enabled", true)), provider, u, model, b2i(truthy(b["vision"])), manners, cut(str(b["note"]), 200), orEmpty(b["voice"], "ship"))
	if err != nil {
		return nil, err
	}
	pref, _ := c.orionPref()
	if str(pref["active_agent"]) == "" {
		_ = c.exec(`UPDATE orion_prefs SET active_agent=? WHERE pilot_id=?`, aid, c.pid())
	}
	row, _ := c.row(`SELECT * FROM orion_agents WHERE id=?`, id)
	return c.orionAgentOut(row), nil
}

func s8OrionAgentUpdate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	aid := c.param("agent_id")
	row, err := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "agent")
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE orion_agents SET name=?, kind=?, access=?, enabled=?, provider=?, base_url=?, model=?, vision=?, manners=?, note=?, voice=? WHERE id=? AND pilot_id=?`,
		cut(orEmpty(b["name"], str(row["name"])), 40), orEmpty(b["kind"], str(row["kind"])), c.orionAccess(orEmpty(b["access"], str(row["access"]))),
		b2i(getB(b, "enabled", truthy(row["enabled"]))), orEmpty(b["provider"], str(row["provider"])),
		orEmpty(b["base_url"], str(row["base_url"])), orEmpty(b["model"], str(row["model"])), b2i(getB(b, "vision", truthy(row["vision"]))),
		orEmpty(b["manners"], str(row["manners"])), cut(orEmpty(b["note"], str(row["note"])), 200), orEmpty(b["voice"], orEmpty(row["voice"], "ship")),
		row["id"], c.pid()); err != nil {
		return nil, err
	}
	row, _ = c.row(`SELECT * FROM orion_agents WHERE id=?`, row["id"])
	return c.orionAgentOut(row), nil
}

func s8OrionAgentActivate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	aid := c.param("agent_id")
	row, err := c.row(`SELECT id FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "agent")
	}
	if _, err := c.orionPref(); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE orion_prefs SET active_agent=? WHERE pilot_id=?`, aid, c.pid()); err != nil {
		return nil, err
	}
	return M{"active": aid}, nil
}

func s8OrionAgentDelete(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	aid := c.param("agent_id")
	if aid == "orion" {
		return nil, herr(400, "cannot_delete_orion")
	}
	row, err := c.row(`SELECT id FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "agent")
	}
	if err := c.exec(`DELETE FROM orion_agents WHERE id=? AND pilot_id=?`, row["id"], c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}

func s8OrionHealth(c *ctx) (any, error) {
	if c.opt() == nil {
		return M{"available": false, "reason": "login", "state": "off", "kind": "", "agent_id": "", "cached": false}, nil
	}
	if err := c.orionEnsureAgent(); err != nil {
		return nil, err
	}
	aid := c.q("agent_id")
	if aid == "" {
		pref, _ := c.orionPref()
		aid = orEmpty(pref["active_agent"], "orion")
	}
	row, _ := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), aid)
	if row == nil {
		return M{"available": false, "reason": "agent", "state": "off", "kind": "", "agent_id": aid, "cached": false}, nil
	}
	kind := str(row["kind"])
	if kind == "opencode" {
		st := orionOpencodeStatus()
		st["state"] = map[bool]string{true: "ok", false: "off"}[truthy(st["available"])]
		st["kind"] = kind
		st["agent_id"] = aid
		st["cached"] = false
		return st, nil
	}
	base := strings.TrimRight(str(row["base_url"]), "/")
	key := c.r.Header.Get("X-Orion-Key")
	if base == "" || key == "" {
		return M{"available": false, "reason": "agent_not_configured", "state": "off", "kind": kind, "agent_id": aid, "cached": false}, nil
	}
	if !safeURL(base) && !strings.Contains(base, "127.0.0.1") && !strings.Contains(base, "localhost") {
		return M{"available": false, "reason": "unsafe_url", "state": "off", "kind": kind, "agent_id": aid, "cached": false}, nil
	}
	code, _, err := httpJSON("GET", base+"/models", map[string]string{"Authorization": "Bearer " + key}, nil, 8*time.Second)
	if err != nil {
		return M{"available": false, "reason": "provider_error", "state": "off", "kind": kind, "agent_id": aid, "cached": false}, nil
	}
	ok := code < 400 || code == 404 || code == 405
	reason := ""
	if !ok {
		reason = "http_" + itoa(code)
	}
	return M{"available": ok, "reason": reason, "state": map[bool]string{true: "ok", false: "off"}[ok], "kind": kind, "agent_id": aid, "cached": false}, nil
}
