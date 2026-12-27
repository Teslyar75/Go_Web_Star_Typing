package api

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

type enSeed struct {
	Word, Tr, Ex, Slug string
	Rank               int
	Meta               string
}

var (
	enSeedOnce sync.Once
	enSeedRows []enSeed
	enSeedMu   sync.Mutex
	enSeeded   sync.Map // *store.DB -> bool
)

func seedRows() []enSeed {
	enSeedOnce.Do(func() {
		var raw [][]json.RawMessage
		if err := content.Load("en_seed", &raw); err != nil {
			panic(err)
		}
		for _, r := range raw {
			var s enSeed
			_ = json.Unmarshal(r[0], &s.Word)
			_ = json.Unmarshal(r[1], &s.Tr)
			_ = json.Unmarshal(r[2], &s.Ex)
			_ = json.Unmarshal(r[3], &s.Slug)
			_ = json.Unmarshal(r[4], &s.Rank)
			s.Meta = string(r[5])
			enSeedRows = append(enSeedRows, s)
		}
	})
	return enSeedRows
}

// seedVocab досевает английский словарь в vocab_words.
func (c *ctx) seedVocab(limit, batch int) (M, error) {
	enSeedMu.Lock()
	defer enSeedMu.Unlock()
	limit = clamp(limit, 1, 20580)
	batch = clamp(batch, 1, 2000)
	rows := seedRows()
	total, err := c.count(`SELECT COUNT(*) FROM vocab_words`)
	if err != nil {
		return nil, err
	}
	zeros, err := c.rows(`SELECT id, word, meta, translation FROM vocab_words WHERE rank=0 AND slug NOT LIKE 'dev:%' ORDER BY id LIMIT ?`, batch)
	if err != nil {
		return nil, err
	}
	tx, err := c.db().BeginTx(c, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	added, updated := 0, 0
	if len(zeros) > 0 {
		by := make(map[string]enSeed, len(rows))
		for _, r := range rows {
			by[strings.ToLower(r.Word)] = r
		}
		for _, z := range zeros {
			src, ok := by[strings.ToLower(str(z["word"]))]
			if !ok || src.Rank <= 0 {
				continue
			}
			meta, tr := str(z["meta"]), str(z["translation"])
			if meta == "" || meta == "{}" {
				meta = src.Meta
			}
			if strings.TrimSpace(tr) == "" {
				tr = src.Tr
			}
			if _, err := tx.ExecContext(c, `UPDATE vocab_words SET rank=?, slug=?, meta=?, translation=? WHERE id=?`, src.Rank, src.Slug, meta, tr, z["id"]); err != nil {
				return nil, err
			}
			updated++
		}
	}
	if total < len(rows) {
		st, err := tx.PrepareContext(c, `INSERT OR IGNORE INTO vocab_words(word, translation, example, slug, rank, meta) VALUES(?,?,?,?,?,?)`)
		if err != nil {
			return nil, err
		}
		defer st.Close()
		for _, r := range page(rows, total, batch) {
			res, err := st.ExecContext(c, r.Word, r.Tr, r.Ex, r.Slug, r.Rank, r.Meta)
			if err != nil {
				return nil, err
			}
			n, _ := res.RowsAffected()
			added += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	total += added
	left, err := c.count(`SELECT COUNT(*) FROM vocab_words WHERE rank=0 AND slug NOT LIKE 'dev:%'`)
	return M{"added": added, "updated": updated, "total": total, "done": total >= len(rows) && left == 0,
		"target": max(limit, 20000), "zero_rank": left}, err
}

// ensureVocab один раз на базу заполняет словарь целиком.
func (c *ctx) ensureVocab() error {
	if _, ok := enSeeded.Load(c.a.DB); ok {
		return nil
	}
	for i := 0; i < 40; i++ {
		res, err := c.seedVocab(20000, 2000)
		if err != nil {
			return err
		}
		if truthy(res["done"]) || integer(res["added"])+integer(res["updated"]) == 0 {
			break
		}
	}
	enSeeded.Store(c.a.DB, true)
	return nil
}

const enWordCols = `id, word, translation, example, slug, rank, meta`

func (c *ctx) enWord(id int64) (M, error) {
	return c.row(`SELECT `+enWordCols+` FROM vocab_words WHERE id=?`, id)
}

func (c *ctx) enCard(wordID int64) (M, error) {
	card, err := c.row(`SELECT * FROM card_progress WHERE pilot_id=? AND word_id=?`, c.pid(), wordID)
	if err != nil || card != nil {
		return card, err
	}
	err = c.exec(`INSERT OR IGNORE INTO card_progress(pilot_id, word_id, ease, interval, reps, due, bin, english_xp, known, my_tr, mark, returned_at, wh_state, wh_runs, wh_goal, wh_stars, wh_avg, wh_q, wh_run)
		VALUES(?,?,2.5,0,0,?,'inbox',0,0,'','',0,'',0,2,0,0,'','')`, c.pid(), wordID, today())
	if err != nil {
		return nil, err
	}
	return c.row(`SELECT * FROM card_progress WHERE pilot_id=? AND word_id=?`, c.pid(), wordID)
}

// enFindCard — карточка пилота или nil.
func (c *ctx) enFindCard(wordID int64) (M, error) {
	return c.row(`SELECT * FROM card_progress WHERE pilot_id=? AND word_id=?`, c.pid(), wordID)
}

var enCardCols = []string{"ease", "interval", "reps", "due", "bin", "english_xp", "known", "my_tr", "mark", "returned_at", "wh_state", "wh_runs", "wh_goal", "wh_stars", "wh_avg", "wh_q", "wh_run"}

func (c *ctx) saveCard(card M) error {
	sets := make([]string, len(enCardCols))
	args := make([]any, 0, len(enCardCols)+2)
	for i, k := range enCardCols {
		sets[i] = k + "=?"
		v := card[k]
		if k == "due" {
			v = cut(str(v), 10)
		}
		if b, ok := v.(bool); ok {
			v = b2i(b)
		}
		args = append(args, v)
	}
	args = append(args, card["id"], c.pid())
	return c.exec(`UPDATE card_progress SET `+strings.Join(sets, ", ")+` WHERE id=? AND pilot_id=?`, args...)
}

func cardSort(card M) sortRow {
	return sortRow{truthy(card["known"]), str(card["mark"]), int64(num(card["returned_at"]))}
}

func placeCard(card M, mark string) {
	s := cardSort(card).place(mark)
	card["known"], card["mark"], card["returned_at"] = b2i(s.Known), s.Mark, s.ReturnedAt
}

func orS(vals ...any) string {
	for _, v := range vals {
		if s := str(v); s != "" {
			return s
		}
	}
	return ""
}

// enWordOut — WordOut эталона.
func enWordOut(w, card M) M {
	m := parseObj(str(w["meta"]))
	tr := ""
	if strings.TrimSpace(str(card["my_tr"])) != "" {
		tr = str(card["my_tr"])
	}
	goal := 2
	if card != nil {
		goal = orInt(card["wh_goal"], 2)
	}
	return M{
		"id": integer(w["id"]), "word": str(w["word"]),
		"translation": orS(tr, w["translation"], m["ru"]),
		"example":     str(w["example"]),
		"slug":        orS(w["slug"], m["slug"], strings.ToLower(str(w["word"]))),
		"rank":        orInt(w["rank"], integer(m["rank"])),
		"pos":         str(m["pos"]), "difficulty": str(m["difficulty"]), "definition": str(m["definition"]),
		"ipa": str(m["ipa"]), "respelling": str(m["respelling"]), "guide": str(m["guide"]),
		"notes": strList(m["notes"]), "example_ru": str(m["example_ru"]),
		"sentences": arr(m["sentences"]), "sets": strList(m["sets"]),
		"my_tr": str(card["my_tr"]), "known": truthy(card["known"]), "mark": str(card["mark"]),
		"wh_state": str(card["wh_state"]), "wh_runs": integer(card["wh_runs"]), "wh_goal": goal,
		"wh_stars": integer(card["wh_stars"]), "wh_avg": num(card["wh_avg"]),
		"q_filled": 0, "q_goal": 20, "q_hint": "", "n_sents": 0, "left_today": 4,
		"q_by": M{}, "q_done_keys": []string{}, "difficulty_n": 0, "worked": false,
	}
}

const enDefaults = `{"tts_rate":1.0,"auto_speak":false,"asr":true,"self_score":true,"current_set":"top-1000","daily_goal":30,"new_per_day":20,"mission_len":10,"reverse_cards":false,"xp_to_rank":true,"warehouse_passes":2,"quality_goal":20,"quality_daily_cap":4}`

func (c *ctx) enSettings() (M, error) {
	out := parseObj(enDefaults)
	r, err := c.row(`SELECT data FROM english_settings WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	for k, v := range parseObj(str(r["data"])) {
		out[k] = v
	}
	return out, nil
}

func (c *ctx) saveEnSettings(s M) error {
	return c.exec(`INSERT INTO english_settings(pilot_id, data) VALUES(?,?) ON CONFLICT(pilot_id) DO UPDATE SET data=excluded.data`, c.pid(), toJSON(s))
}

func enSM2(ease float64, interval, reps, grade int) (float64, int, int) {
	q := grade
	if v, ok := map[int]int{1: 1, 2: 3, 3: 4, 4: 5}[grade]; ok {
		q = v
	}
	if q < 3 {
		return math.Max(1.3, ease-0.2), 0, 0
	}
	switch reps {
	case 0:
		interval = 1
	case 1:
		interval = 6
	default:
		interval = max(1, int(math.RoundToEven(float64(interval)*ease)))
	}
	d := float64(5 - q)
	return math.Max(1.3, ease+(0.1-d*(0.08+d*0.02))), interval, reps + 1
}

// addSpeech пишет попытку речи и событие журнала.
func (c *ctx) addSpeech(wordID int64, mode string, score int, ok bool, task *int64, checked bool) (int64, error) {
	id, err := c.insert(`INSERT INTO english_speech_attempts(pilot_id, word_id, mode, score, ok, created_at) VALUES(?,?,?,?,?,?)`,
		c.pid(), wordID, mode, score, b2i(ok), nowStamp())
	if err != nil {
		return 0, err
	}
	ref := ""
	if wordID != 0 {
		ref = wordKey(wordID)
	}
	_, err = c.log(store.StudyEvent{Section: orS(mode, "speaking"), Lang: "en", Ref: ref, Score: store.Int(score), OK: store.Bool(ok), TaskID: task, Checked: checked})
	return id, err
}

func (c *ctx) addReview(wordID int64, grade int) error {
	if err := c.exec(`INSERT INTO english_review_log(pilot_id, word_id, grade, created_at) VALUES(?,?,?,?)`, c.pid(), wordID, grade, nowStamp()); err != nil {
		return err
	}
	_, err := c.log(store.StudyEvent{Section: "review", Lang: "en", Ref: wordKey(wordID), OK: store.Bool(grade >= 3)})
	return err
}

// isDev — режим разработчика (DEV_PILOTS или подтверждённый GitHub).
func (c *ctx) isDev() bool {
	p := c.opt()
	if p == nil {
		return false
	}
	list := c.a.DevPilots
	if list == "" {
		list = os.Getenv("DEV_PILOTS")
	}
	for _, n := range strings.Split(list, ",") {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if n == str(p.ID) || !c.a.Public && n == strings.ToLower(strings.TrimSpace(p.Callsign)) {
			return true
		}
	}
	r, _ := c.row(`SELECT github_login, github_ok, github_checked FROM pilots WHERE id=?`, p.ID)
	return str(r["github_login"]) != "" && truthy(r["github_ok"]) && time.Now().Unix()-int64(num(r["github_checked"])) < 7*86400
}

func (c *ctx) addPilotXP(n int) error {
	if c.pid() == 0 || n == 0 {
		return nil
	}
	return c.exec(`UPDATE pilots SET xp=COALESCE(xp,0)+? WHERE id=?`, n, c.pid())
}
