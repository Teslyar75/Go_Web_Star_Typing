package api

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/booktrim"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// «Убрать лишнее»: предисловия, оглавление, примечания — всё, что в книге не от автора.
// Находит бортовой ИИ пилота, без него — признаки. ИИ отвечает только номерами абзацев.

const trimWait = 100 * time.Second // после этого новых вопросов ИИ не задаём

func init() {
	on("POST", "/api/texts/trim-plan", txTrimPlan)
	on("POST", "/api/texts/trim", txTrim)
}

// orionOneShot — служебный вопрос ИИ пилота: без истории и записи в чат. Порядок как в беседе:
// заселённый агент или выбранный режим, затем запасные. → ответ и кто ответил.
func (c *ctx) orionOneShot(prompt string, byo M) (string, string, error) {
	limit := 20
	if n := integer(envOr("ORION_CHAT_RATE_PER_MIN", "20")); n > 0 {
		limit = n
	}
	if !orionRateOK("chat:p"+itoa64(c.pid()), limit, time.Minute) {
		return "", "", errString("rate_limited")
	}
	if err := c.orionEnsureAgent(); err != nil {
		return "", "", err
	}
	key, mode := c.r.Header.Get("X-Orion-Key"), c.orionCurrentMode()
	first, mainID := error(errString("no_agent")), ""
	switch {
	case mode == "hosted" && orionHostedOK():
		reply, err := orionCallProvider(envOr("ORION_LLM_PROVIDER", "openai"), envOr("ORION_LLM_BASE_URL", ""), envOr("ORION_LLM_MODEL", ""), envOr("ORION_LLM_API_KEY", ""), nil, prompt, nil, false, false)
		if err == nil && reply != "" {
			return reply, "Орион", nil
		}
		first = orErr(err)
	case mode == "byo" && str(byo["base_url"]) != "" && str(byo["model"]) != "" && key != "":
		reply, err := orionCallProvider(orEmpty(byo["provider"], "openai"), str(byo["base_url"]), str(byo["model"]), key, nil, prompt, nil, false, true)
		if err == nil && reply != "" {
			return reply, "Орион", nil
		}
		first = orErr(err)
	default:
		pref, _ := c.orionPref()
		mainID = str(pref["active_agent"])
		if a, _ := c.row(`SELECT * FROM orion_agents WHERE pilot_id=? AND agent_id=?`, c.pid(), mainID); a != nil && truthy(a["enabled"]) {
			reply, err := c.orionAskAgent(a, prompt, key, nil, nil)
			if err == nil && reply != "" {
				return reply, orEmpty(a["name"], mainID), nil
			}
			first = orErr(err)
		}
	}
	var keys map[string]string
	_ = json.Unmarshal([]byte(c.r.Header.Get("X-Orion-Spare-Keys")), &keys)
	rows, _ := c.rows(`SELECT * FROM orion_agents WHERE pilot_id=? ORDER BY id`, c.pid())
	tried := 0
	for _, a := range rows {
		id := str(a["agent_id"])
		if id == mainID || !truthy(a["enabled"]) || str(a["kind"]) != "opencode" && keys[id] == "" {
			continue
		}
		if tried++; tried > 4 {
			break
		}
		if reply, err := c.orionAskAgent(a, prompt, keys[id], nil, nil); err == nil && reply != "" {
			return reply, orEmpty(a["name"], id), nil
		}
	}
	return "", "", first
}

func orErr(err error) error {
	if err == nil {
		return errString("empty")
	}
	return err
}

// trimBook — книга с полки по text_id: пилот должен иметь к ней доступ.
func (c *ctx) trimBook(id any, write bool) (*store.TextDoc, string, error) {
	p, err := c.me()
	if err != nil {
		return nil, "", err
	}
	tid, err := txTextID(id)
	if err != nil {
		return nil, "", err
	}
	may := c.a.DB.CanRead
	if write {
		may = c.a.DB.CanWrite
	}
	ok, err := may(c, p.ID, tid)
	if errors.Is(err, store.ErrNotFound) || err == nil && !ok {
		return nil, "", herr(404, "text not found")
	}
	if err != nil {
		return nil, "", err
	}
	doc, err := c.a.DB.TextByID(c, tid)
	if err != nil {
		return nil, "", err
	}
	body, err := c.a.DB.RebuildOriginal(c, tid)
	return doc, body, err
}

func txTrimPlan(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	m, err := txJSON(c, 1)
	if err != nil {
		return nil, err
	}
	text, err := txStr(m, "text", "")
	if err != nil {
		return nil, err
	}
	title, err := txStr(m, "title", "")
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(text) > c.a.MaxChars || utf8.RuneCountInString(title) > 300 {
		return nil, herr(422, "invalid text")
	}
	if m["text_id"] != nil {
		doc, body, err := c.trimBook(m["text_id"], false)
		if err != nil {
			return nil, err
		}
		if text = body; title == "" {
			title = doc.Title
		}
	}
	if err := txAssertLen(c, text); err != nil {
		return nil, err
	}
	who, reason, until := "", "", time.Now().Add(trimWait)
	ask := func(prompt string) string {
		if reason != "" || time.Now().After(until) {
			return ""
		}
		byo, _ := m["byo"].(map[string]any)
		reply, name, err := c.orionOneShot(prompt, byo)
		if err != nil {
			reason = err.Error()
			return ""
		}
		who = name
		return reply
	}
	if ai, ok := m["ai"].(bool); ok && !ai {
		ask = nil
	}
	p := booktrim.Find(text, ask, title)
	if p.By != "ai" {
		who = ""
	}
	return M{"items": p.Items, "by": p.By, "blocks": p.Blocks, "words": p.Words, "agent": who, "reason": reason}, nil
}

func txTrim(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	m, err := txJSON(c, 2)
	if err != nil {
		return nil, err
	}
	var ranges [][2]int
	rows, _ := m["ranges"].([]any)
	for _, v := range rows {
		x, _ := v.([]any)
		if len(x) != 2 {
			return nil, herr(422, "invalid ranges")
		}
		ranges = append(ranges, [2]int{integer(x[0]), integer(x[1])})
	}
	if len(ranges) == 0 || len(ranges) > 5000 {
		return nil, herr(422, "invalid ranges")
	}
	if m["text_id"] == nil {
		text, err := txStr(m, "text", "")
		if err != nil {
			return nil, err
		}
		if err := txAssertLen(c, text); err != nil {
			return nil, err
		}
		return M{"text": booktrim.Cut(text, ranges)}, nil
	}
	title, err := txStr(m, "title", "")
	if err != nil {
		return nil, err
	}
	doc, body, err := c.trimBook(m["text_id"], true)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(doc.Source, "bilingu") || strings.Contains(doc.Lang, "-") {
		return nil, herr(400, "bilingual texts are not editable")
	}
	text := booktrim.Cut(body, ranges)
	if strings.TrimSpace(text) == "" {
		return nil, herr(400, "nothing left")
	}
	if title == "" {
		title = doc.Title
	}
	fresh, err := c.a.DB.ImportMono(c, title, doc.Lang, "trimmed:"+itoa64(doc.ID), text, p.ID)
	if err != nil {
		return nil, err
	}
	// место чтения: то же предложение в новой книге
	if row, err := c.row(`SELECT s.body, r.mode FROM pilot_texts r JOIN sentences s ON s.text_id=r.text_id AND s.idx=r.sentence_id
		WHERE r.pilot_id=? AND r.text_id=? AND r.sentence_id>0`, p.ID, doc.ID); err == nil && row != nil {
		if at, err := c.row(`SELECT idx FROM sentences WHERE text_id=? AND body=? ORDER BY idx LIMIT 1`, fresh.ID, row["body"]); err == nil && at != nil {
			if _, err := c.a.DB.UpsertPosition(c, p.ID, fresh.ID, integer(at["idx"]), str(row["mode"])); err != nil {
				return nil, err
			}
		}
	}
	return M{"text_id": fresh.ID, "title": fresh.Title}, nil
}
