package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/imaging"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// «Эфир»: общий чат, комнаты по языкам и личные диалоги пилотов.
//
// Любой доступ к сообщению, картинке, переводу и поиску идёт через commRoom: чужой диалог
// отвечает 404, как будто его нет. Новое клиент узнаёт опросом /updates по журналу событий.

const (
	commText       = 2000
	commFiles      = 4
	commFileBytes  = 8 << 20
	commDayFiles   = 60
	commAllFiles   = 100 << 20
	commDayDialogs = 10
	commDayReports = 20
	commToHide     = 3
	commPage       = 50
	commCap        = 100 // дальше считать незачем: на кнопке «99+»
)

var (
	commRooms     = []string{"general", "en", "de", "es", "fr", "it", "help"}
	commReactions = []string{"👍", "❤️", "😂", "😮", "😢", "👏"}
	commDataURL   = regexp.MustCompile(`(?i)^data:(image/(?:png|jpeg|jpg|gif|webp));base64,([A-Za-z0-9+/=\s]+)$`)
	// управляющие знаки и смена направления письма: ими маскируют адреса и ломают чужую ленту
	commBad    = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f\u202a-\u202e\u2066-\u2069]")
	commBlanks = regexp.MustCompile(`\n{3,}`)
	commMu     sync.Mutex
	commDone   = map[*sql.DB]bool{}
)

func commErr(status int, code string, more ...any) error {
	d := M{"code": code}
	for i := 0; i+1 < len(more); i += 2 {
		d[more[i].(string)] = more[i+1]
	}
	return herr(status, d)
}

func commTS(v any) float64 {
	t := store.ParseStamp(str(v))
	if t.IsZero() {
		return 0
	}
	return float64(t.UnixNano()) / 1e9
}

func ago(d time.Duration) string { return store.Stamp(time.Now().Add(-d)) }

func commLegacy(raw string) []string {
	out := []string{}
	var list []any
	if json.Unmarshal([]byte(raw), &list) == nil {
		for _, x := range list {
			if u, ok := x.(string); ok && commDataURL.MatchString(u) {
				out = append(out, u)
			}
		}
	}
	return out
}

func commDecode(url string) ([]byte, error) {
	m := commDataURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return nil, imaging.ErrBad
	}
	b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(m[2]), ""))
	if err != nil {
		return nil, imaging.ErrBad
	}
	return b, nil
}

// commPrepare создаёт комнаты и один раз переносит прежнюю ленту в «Общий чат».
func (c *ctx) commPrepare() error {
	commMu.Lock()
	defer commMu.Unlock()
	if commDone[c.db()] {
		return nil
	}
	for _, q := range []string{`CREATE INDEX IF NOT EXISTS ix_comm_messages_room ON comm_messages(room_id, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_comm_client ON comm_messages(author_id, client_id) WHERE client_id <> ''`} {
		if err := c.exec(q); err != nil {
			return err
		}
	}
	for i, s := range commRooms {
		if err := c.exec(`INSERT OR IGNORE INTO comm_rooms(kind, slug, pos, creator_id, created_at) VALUES('room',?,?,0,?)`, s, i, nowStamp()); err != nil {
			return err
		}
	}
	old, err := c.rows(`SELECT id, author_id, text, images_json, created_at FROM comm_messages WHERE COALESCE(room_id,0)=0 ORDER BY id`)
	if err != nil {
		return err
	}
	if len(old) > 0 {
		reads, err := c.rows(`SELECT pilot_id, last_ts FROM comm_read`)
		if err != nil {
			return err
		}
		if err := s2Tx(c, func(tx *sql.Tx) error {
			var general int64
			if err := tx.QueryRowContext(c, `SELECT id FROM comm_rooms WHERE slug='general'`).Scan(&general); err != nil {
				return err
			}
			for _, m := range old {
				if _, err := tx.ExecContext(c, `UPDATE comm_messages SET room_id=?, fold=? WHERE id=?`, general, strings.ToLower(str(m["text"])), m["id"]); err != nil {
					return err
				}
				for _, u := range commLegacy(str(m["images_json"])) { // не вышло — картинка останется текстом, как была
					raw, err := commDecode(u)
					if err != nil {
						continue
					}
					img, th, w, h, err := imaging.Process(raw)
					if err != nil {
						continue
					}
					if _, err := tx.ExecContext(c, `INSERT INTO comm_files(room_id, pilot_id, message_id, w, h, size, created_at, image, thumb) VALUES(?,?,?,?,?,?,?,?,?)`,
						general, m["author_id"], m["id"], w, h, len(img)+len(th), nowStamp(), img, th); err != nil {
						return err
					}
					if _, err := tx.ExecContext(c, `UPDATE comm_messages SET images_json='[]' WHERE id=?`, m["id"]); err != nil {
						return err
					}
				}
			}
			for _, r := range reads {
				seen := int64(0)
				for _, m := range old {
					if commTS(m["created_at"]) <= num(r["last_ts"])+0.001 {
						seen = int64(integer(m["id"]))
					}
				}
				if _, err := tx.ExecContext(c, `INSERT OR IGNORE INTO comm_members(room_id, pilot_id, last_read_id, status, translate) VALUES(?,?,?,'ok',0)`,
					general, r["pilot_id"], seen); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	commDone[c.db()] = true
	return nil
}

// commCrew пускает только пилотов с входом.
func (c *ctx) commCrew() error {
	p, err := c.me()
	if err != nil {
		return err
	}
	if p.IsGuest {
		return herr(401, "login required")
	}
	return c.commPrepare()
}

func (c *ctx) commModerator() (bool, error) {
	if c.isDeveloper() {
		return true, nil
	}
	n, err := c.count(`SELECT COUNT(*) FROM comm_moderators WHERE pilot_id=?`, c.pid())
	return n > 0, err
}

// commMinor — детский профиль или согласие родителей: личных сообщений нет.
func (c *ctx) commMinor(pid int64) (bool, error) {
	n, err := c.count(`SELECT COUNT(*) FROM account_pilots l JOIN accounts a ON a.id=l.account_id WHERE l.pilot_id=? AND (a.age_consent='parent' OR l.role='child')`, pid)
	return n > 0, err
}

// commRoom — единственная дверь: комната общая или пилот участник диалога.
func (c *ctx) commRoom(id int64) (room, me M, err error) {
	if room, err = c.row(`SELECT * FROM comm_rooms WHERE id=?`, id); err != nil {
		return nil, nil, err
	}
	if me, err = c.row(`SELECT * FROM comm_members WHERE room_id=? AND pilot_id=?`, id, c.pid()); err != nil {
		return nil, nil, err
	}
	if room == nil || room["kind"] != "room" && me == nil {
		return nil, nil, commErr(404, "no_room")
	}
	return room, me, nil
}

func (c *ctx) commRoomParam() (int64, M, M, error) {
	if err := c.commCrew(); err != nil {
		return 0, nil, nil, err
	}
	id, err := c.paramInt("room_id")
	if err != nil {
		return 0, nil, nil, err
	}
	room, me, err := c.commRoom(id)
	return id, room, me, err
}

func (c *ctx) commMessage() (m, room M, err error) {
	if err := c.commCrew(); err != nil {
		return nil, nil, err
	}
	id, err := c.paramInt("mid")
	if err != nil {
		return nil, nil, err
	}
	if m, err = c.row(`SELECT * FROM comm_messages WHERE id=?`, id); err != nil {
		return nil, nil, err
	}
	if m == nil {
		return nil, nil, commErr(404, "no_message")
	}
	if room, _, err = c.commRoom(int64(integer(m["room_id"]))); err != nil {
		return nil, nil, commErr(404, "no_message")
	}
	return m, room, nil
}

func (c *ctx) commPartner(room int64) (M, error) {
	return c.row(`SELECT * FROM comm_members WHERE room_id=? AND pilot_id<>?`, room, c.pid())
}

func (c *ctx) commDMOpen(a, b int64) (bool, error) {
	n, err := c.count(`SELECT COUNT(*) FROM comm_blocks WHERE pilot_id=? AND blocked_id=? OR pilot_id=? AND blocked_id=?`, a, b, b, a)
	if err != nil || n > 0 {
		return false, err
	}
	for _, p := range []int64{a, b} {
		if m, err := c.commMinor(p); err != nil || m {
			return false, err
		}
	}
	return true, nil
}

func (c *ctx) commMayWrite(room, me M, files bool) error {
	mute, err := c.row(`SELECT until FROM comm_mutes WHERE pilot_id=?`, c.pid())
	if err != nil {
		return err
	}
	if mute != nil && commTS(mute["until"]) > unixNow() {
		return commErr(403, "muted", "until", commTS(mute["until"]))
	}
	if room["kind"] != "dm" {
		return nil
	}
	id := int64(integer(room["id"]))
	other, err := c.commPartner(id)
	if err != nil {
		return err
	}
	if other == nil {
		return commErr(403, "dm_closed")
	}
	if ok, err := c.commDMOpen(c.pid(), int64(integer(other["pilot_id"]))); err != nil {
		return err
	} else if !ok {
		return commErr(403, "dm_closed")
	}
	if me["status"] != "ok" {
		return commErr(403, "accept_first")
	}
	if other["status"] != "ok" {
		n, err := c.count(`SELECT COUNT(*) FROM comm_messages WHERE room_id=? AND author_id=?`, id, c.pid())
		if err != nil {
			return err
		}
		if files || n > 0 {
			return commErr(403, "wait_answer")
		}
	}
	return nil
}

func commEmit(cx context.Context, tx *sql.Tx, room, message int64, lang string) error {
	_, err := tx.ExecContext(cx, `INSERT INTO comm_events(room_id, message_id, lang, at) VALUES(?,?,?,?)`, room, message, lang, nowStamp())
	return err
}

func commLang(s string) string {
	if slices.Contains([]string{"ru", "uk", "en", "de", "es", "fr", "it"}, s) {
		return s
	}
	return ""
}

func commClean(s string) string {
	ls := strings.Split(commBad.ReplaceAllString(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), ""), "\n")
	for i := range ls {
		ls[i] = strings.TrimRight(ls[i], " \t\u00a0")
	}
	return strings.TrimSpace(commBlanks.ReplaceAllString(strings.Join(ls, "\n"), "\n\n"))
}

func (c *ctx) commTranslatable(room int64) (bool, error) {
	n, err := c.count(`SELECT CASE WHEN (SELECT kind FROM comm_rooms WHERE id=?1)='dm' THEN
		(SELECT COUNT(*)=2 AND SUM(translate)=2 FROM comm_members WHERE room_id=?1) ELSE 1 END`, room)
	return n > 0, err
}

// ─── что видит клиент ───

func ints(rows []M, k string) []any {
	var out []any
	seen := map[int]bool{}
	for _, r := range rows {
		if n := integer(r[k]); n != 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func (c *ctx) commIn(q string, ids []any, args ...any) ([]M, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return c.rows(strings.Replace(q, "(??)", "("+placeholders(len(ids))+")", 1), append(args, ids...)...)
}

func (c *ctx) commBlocked() (map[int]bool, error) {
	rows, err := c.rows(`SELECT blocked_id FROM comm_blocks WHERE pilot_id=?`, c.pid())
	out := map[int]bool{}
	for _, r := range rows {
		out[integer(r["blocked_id"])] = true
	}
	return out, err
}

func (c *ctx) commOuts(rows []M, lang string) ([]M, error) {
	out := []M{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := ints(rows, "id")
	blocked, err := c.commBlocked()
	if err != nil {
		return nil, err
	}
	files := map[int][]M{}
	fs, err := c.commIn(`SELECT id, message_id, w, h FROM comm_files WHERE message_id IN (??) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		k := integer(f["message_id"])
		files[k] = append(files[k], M{"id": f["id"], "w": f["w"], "h": f["h"]})
	}
	reacts := map[int]map[string]M{}
	rs, err := c.commIn(`SELECT * FROM comm_reactions WHERE message_id IN (??)`, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		k, e := integer(r["message_id"]), str(r["emoji"])
		if reacts[k] == nil {
			reacts[k] = map[string]M{}
		}
		x := reacts[k][e]
		if x == nil {
			x = M{"e": e, "n": 0, "mine": false}
			reacts[k][e] = x
		}
		x["n"] = x["n"].(int) + 1
		x["mine"] = x["mine"].(bool) || int64(integer(r["pilot_id"])) == c.pid()
	}
	quoted := map[int]M{}
	qs, err := c.commIn(`SELECT * FROM comm_messages WHERE id IN (??)`, ints(rows, "reply_to"))
	if err != nil {
		return nil, err
	}
	for _, q := range qs {
		quoted[integer(q["id"])] = q
	}
	trs := map[int]M{}
	if lang != "" {
		ts, err := c.commIn(`SELECT * FROM comm_translations WHERE dst=? AND message_id IN (??)`, ids, lang)
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			trs[integer(t["message_id"])] = t
		}
	}
	can := map[int]bool{}
	for _, r := range ints(rows, "room_id") {
		if can[r.(int)], err = c.commTranslatable(int64(r.(int))); err != nil {
			return nil, err
		}
	}
	for _, m := range rows {
		id, room := integer(m["id"]), integer(m["room_id"])
		mine := int64(integer(m["author_id"])) == c.pid()
		gone, hidden := str(m["deleted_at"]) != "", str(m["hidden_at"]) != ""
		x := M{"id": id, "room": room, "author": m["author_id"], "callsign": m["callsign"], "accent": orEmpty(m["accent"], "cyan"),
			"mine": mine, "ts": commTS(m["created_at"]), "text": "", "files": []M{}, "images": []string{}, "edited": str(m["edited_at"]) != "",
			"deleted": gone, "hidden": hidden, "reply": nil, "reactions": []M{}, "lang": str(m["lang"]), "tr": nil, "client_id": ""}
		if mine {
			x["client_id"] = str(m["client_id"])
		}
		out = append(out, x)
		if gone || hidden && !mine {
			continue
		}
		x["text"], x["images"] = m["text"], commLegacy(str(m["images_json"]))
		if f := files[id]; f != nil {
			x["files"] = f
		}
		list := []M{}
		for _, e := range commReactions {
			if r := reacts[id][e]; r != nil {
				list = append(list, r)
			}
		}
		x["reactions"] = list
		if to := integer(m["reply_to"]); to != 0 {
			q := quoted[to]
			if q == nil || integer(q["room_id"]) != room || str(q["deleted_at"]) != "" || str(q["hidden_at"]) != "" || blocked[integer(q["author_id"])] {
				x["reply"] = M{"id": to, "callsign": "", "text": "", "gone": true}
			} else {
				x["reply"] = M{"id": to, "callsign": q["callsign"], "text": cut(str(q["text"]), 140), "gone": false}
			}
		}
		if t := trs[id]; t != nil && can[room] {
			x["tr"] = M{"state": t["state"], "text": t["text"]}
		}
	}
	return out, nil
}

func (c *ctx) commOne(id any) (any, error) {
	rows, err := c.rows(`SELECT * FROM comm_messages WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	out, err := c.commOuts(rows, "")
	if err != nil || len(out) == 0 {
		return nil, orElse(err, commErr(404, "no_message"))
	}
	return out[0], nil
}

func orElse(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// commSeen — условие «это сообщение комнаты пилот вообще должен видеть».
func (c *ctx) commSeen(room M) string {
	s := ` room_id=` + strconv.Itoa(integer(room["id"]))
	if room["kind"] == "room" {
		s += ` AND author_id NOT IN (SELECT blocked_id FROM comm_blocks WHERE pilot_id=` + strconv.FormatInt(c.pid(), 10) + `)`
	}
	return s
}

const commLive = ` AND deleted_at IS NULL AND hidden_at IS NULL`

func (c *ctx) commUnread(room M, last any) (int, error) {
	return c.count(`SELECT COUNT(*) FROM (SELECT 1 FROM comm_messages WHERE`+c.commSeen(room)+commLive+` AND id>? AND author_id<>? LIMIT ?)`,
		integer(last), c.pid(), commCap)
}

func (c *ctx) commLists() (M, error) {
	mine := map[int]M{}
	rows, err := c.rows(`SELECT * FROM comm_members WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		mine[integer(r["room_id"])] = r
	}
	all, err := c.rows(`SELECT * FROM comm_rooms WHERE kind='room' OR id IN (SELECT room_id FROM comm_members WHERE pilot_id=?) ORDER BY pos, id`, c.pid())
	if err != nil {
		return nil, err
	}
	blocked, err := c.commBlocked()
	if err != nil {
		return nil, err
	}
	rooms, dms := []M{}, []M{}
	total, dm := 0, 0
	for _, r := range all {
		id := integer(r["id"])
		me := mine[id]
		if r["kind"] == "room" { // непосещённая языковая комната о себе не напоминает
			n := 0
			if me != nil || r["slug"] == "general" {
				if n, err = c.commUnread(r, me["last_read_id"]); err != nil {
					return nil, err
				}
			}
			total += n
			rooms = append(rooms, M{"id": id, "slug": r["slug"], "unread": n})
			continue
		}
		other, err := c.row(`SELECT m.status, m.translate, p.id, p.callsign, p.accent FROM comm_members m JOIN pilots p ON p.id=m.pilot_id WHERE m.room_id=? AND m.pilot_id<>?`, id, c.pid())
		if err != nil {
			return nil, err
		}
		last, err := c.row(`SELECT * FROM comm_messages WHERE room_id=? ORDER BY id DESC LIMIT 1`, id)
		if err != nil {
			return nil, err
		}
		if other == nil || me["status"] == "declined" || last == nil && me["status"] == "pending" {
			continue
		}
		n, err := c.commUnread(r, me["last_read_id"])
		if err != nil {
			return nil, err
		}
		status := "sent"
		if me["status"] == "pending" {
			status = "request"
		} else if other["status"] == "ok" {
			status = "ok"
		}
		text, ts := "", 0.0
		if last != nil {
			ts = commTS(last["created_at"])
			if str(last["deleted_at"]) == "" && str(last["hidden_at"]) == "" {
				text = cut(str(last["text"]), 80)
			}
		}
		shut := blocked[integer(other["id"])]
		if !shut {
			dm += n
		}
		dms = append(dms, M{"id": id, "pilot": M{"id": other["id"], "callsign": other["callsign"], "accent": orEmpty(other["accent"], "cyan")},
			"status": status, "unread": n, "last": text, "last_ts": ts, "blocked": shut, "tr_mine": truthy(me["translate"]), "tr_other": truthy(other["translate"])})
	}
	sort.SliceStable(dms, func(i, j int) bool { return num(dms[i]["last_ts"]) > num(dms[j]["last_ts"]) })
	return M{"rooms": rooms, "dms": dms, "unread": min(total+dm, commCap), "dm": min(dm, commCap)}, nil
}

func (c *ctx) commCounts() (any, error) {
	l, err := c.commLists()
	if err != nil {
		return nil, err
	}
	return M{"unread": l["unread"], "dm": l["dm"]}, nil
}

func (c *ctx) commState() (any, error) {
	cur, err := c.count(`SELECT COALESCE(MAX(id),0) FROM comm_events`) // до чтения списков: лишнее событие лучше потерянного
	if err != nil {
		return nil, err
	}
	out, err := c.commLists()
	if err != nil {
		return nil, err
	}
	mod, err := c.commModerator()
	if err != nil {
		return nil, err
	}
	minor, err := c.commMinor(c.pid())
	if err != nil {
		return nil, err
	}
	blocked, err := c.rows(`SELECT p.id, p.callsign FROM comm_blocks b JOIN pilots p ON p.id=b.blocked_id WHERE b.pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	mute, err := c.row(`SELECT until FROM comm_mutes WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	until := 0.0
	if mute != nil && commTS(mute["until"]) > unixNow() {
		until = commTS(mute["until"])
	}
	out["cursor"], out["blocked"] = cur, blocked
	out["limits"] = M{"max_text": commText, "max_images": commFiles, "max_image_bytes": commFileBytes, "images": true, "reactions": commReactions}
	out["me"] = M{"id": c.pid(), "callsign": c.opt().Callsign, "moderator": mod, "admin": c.isDeveloper(), "dm": !minor, "muted_until": until}
	return out, nil
}

func s8CommUpdates(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	after, room, lang := c.qi("after", 0), c.qi("room", 0), commLang(c.q("lang"))
	r, err := c.row(`SELECT COALESCE(MIN(id),0) AS low, COALESCE(MAX(id),0) AS cur FROM comm_events`)
	if err != nil {
		return nil, err
	}
	low, cur := integer(r["low"]), integer(r["cur"])
	out := M{"cursor": cur}
	if after == cur {
		return out, nil
	}
	reset := func() (any, error) { // журнал обрезан или база другая: клиент перечитает всё
		l, err := c.commLists()
		if err != nil {
			return nil, err
		}
		l["cursor"], l["reset"] = cur, true
		return l, nil
	}
	if after > cur || after < low-1 {
		return reset()
	}
	var open M
	if room != 0 {
		if open, _, err = c.commRoom(int64(room)); err != nil {
			return nil, err
		}
	}
	seen, err := c.rows(`SELECT DISTINCT room_id, message_id, lang FROM comm_events WHERE id>? AND id<=? AND lang IN ('',?)
		AND (room_id IN (SELECT room_id FROM comm_members WHERE pilot_id=?) OR room_id IN (SELECT id FROM comm_rooms WHERE kind='room')) LIMIT 1000`,
		after, cur, lang, c.pid())
	if err != nil {
		return nil, err
	}
	if len(seen) >= 1000 {
		return reset()
	}
	lists := false
	var here []M
	for _, e := range seen {
		lists = lists || str(e["lang"]) == ""
		if integer(e["room_id"]) == room && integer(e["message_id"]) != 0 {
			here = append(here, e)
		}
	}
	if ids := ints(here, "message_id"); len(ids) > 0 {
		rows, err := c.commIn(`SELECT * FROM comm_messages WHERE`+c.commSeen(open)+` AND id IN (??) ORDER BY id`, ids)
		if err != nil {
			return nil, err
		}
		if out["messages"], err = c.commOuts(rows, lang); err != nil {
			return nil, err
		}
		have := map[int]bool{}
		for _, m := range rows {
			have[integer(m["id"])] = true
		}
		gone := []int{}
		for _, i := range ids {
			if !have[i.(int)] {
				gone = append(gone, i.(int))
			}
		}
		sort.Ints(gone)
		out["gone"] = gone
	}
	if lists {
		l, err := c.commLists()
		if err != nil {
			return nil, err
		}
		for k, v := range l {
			out[k] = v
		}
	}
	return out, nil
}

// ─── лента ───

func s8CommMessages(c *ctx) (any, error) {
	_, room, _, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	get := func(cond, order string, lim, arg int) ([]M, error) {
		return c.rows(`SELECT * FROM comm_messages WHERE`+c.commSeen(room)+cond+` ORDER BY id `+order+` LIMIT ?`, arg, lim)
	}
	var rows []M
	older, newer := false, false
	before, after, around := c.qi("before", 0), c.qi("after", 0), c.qi("around", 0)
	switch {
	case around != 0:
		a, err := get(` AND id<=?`, "DESC", commPage/2+1, around)
		if err != nil {
			return nil, err
		}
		b, err := get(` AND id>?`, "ASC", commPage/2+1, around)
		if err != nil {
			return nil, err
		}
		older, newer = len(a) > commPage/2, len(b) > commPage/2
		a = a[:min(len(a), commPage/2)]
		slices.Reverse(a)
		rows = append(a, b[:min(len(b), commPage/2)]...)
	case after != 0:
		if rows, err = get(` AND id>?`, "ASC", commPage+1, after); err != nil {
			return nil, err
		}
		older, newer = true, len(rows) > commPage
		rows = rows[:min(len(rows), commPage)]
	default:
		top := before
		if top == 0 {
			top = 1 << 60
		}
		if rows, err = get(` AND id<?`, "DESC", commPage+1, top); err != nil {
			return nil, err
		}
		older, newer = len(rows) > commPage, before != 0
		rows = rows[:min(len(rows), commPage)]
		slices.Reverse(rows)
	}
	items, err := c.commOuts(rows, commLang(c.q("lang")))
	return M{"items": items, "older": older, "newer": newer}, err
}

func s8CommSearch(c *ctx) (any, error) {
	_, room, _, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	q := cut(strings.ToLower(strings.Join(strings.Fields(c.q("q")), " ")), 100)
	if rlen(q) < 2 {
		return M{"items": []M{}}, nil
	}
	rows, err := c.rows(`SELECT * FROM comm_messages WHERE`+c.commSeen(room)+commLive+` AND (instr(fold, ?)>0 OR lower(callsign)=?) ORDER BY id DESC LIMIT ?`, q, q, commPage)
	if err != nil {
		return nil, err
	}
	items, err := c.commOuts(rows, commLang(c.q("lang")))
	return M{"items": items}, err
}

type commIn struct {
	Text     string  `json:"text"`
	Files    []int64 `json:"files"`
	ReplyTo  int64   `json:"reply_to"`
	ClientID string  `json:"client_id"`
}

func (c *ctx) commPost(room, me M, b commIn) (any, error) {
	if len(b.Files) > commFiles || rlen(b.ClientID) > 40 || rlen(b.Text) > commText*4 {
		return nil, herr(422, "invalid message")
	}
	mine := func() (any, error) { // ответ потерялся по дороге, сообщение уже есть
		if b.ClientID == "" {
			return nil, nil
		}
		r, err := c.row(`SELECT id FROM comm_messages WHERE author_id=? AND client_id=?`, c.pid(), b.ClientID)
		if err != nil || r == nil {
			return nil, err
		}
		return r["id"], nil
	}
	if id, err := mine(); err != nil || id != nil {
		return id, err
	}
	text := commClean(b.Text)
	if rlen(text) > commText {
		return nil, commErr(413, "text_long", "limit", commText)
	}
	slices.Sort(b.Files)
	want := slices.Compact(b.Files)
	if text == "" && len(want) == 0 {
		return nil, commErr(400, "empty")
	}
	if err := c.commMayWrite(room, me, len(want) > 0); err != nil {
		return nil, err
	}
	for _, l := range [][2]int{{10, 6}, {60, 20}, {3600, 300}} { // частоту считаем по базе
		n, err := c.count(`SELECT COUNT(*) FROM comm_messages WHERE author_id=? AND created_at>?`, c.pid(), ago(time.Duration(l[0])*time.Second))
		if err != nil {
			return nil, err
		}
		if n >= l[1] {
			c.w.Header().Set("Retry-After", strconv.Itoa(l[0]))
			return nil, commErr(429, "too_many", "retry_after", l[0])
		}
	}
	rid := integer(room["id"])
	for _, f := range want {
		n, err := c.count(`SELECT COUNT(*) FROM comm_files WHERE id=? AND pilot_id=? AND room_id=? AND message_id=0`, f, c.pid(), rid)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, commErr(400, "no_file")
		}
	}
	if b.ReplyTo > 0 {
		if n, err := c.count(`SELECT COUNT(*) FROM comm_messages WHERE id=? AND room_id=?`, b.ReplyTo, rid); err != nil {
			return nil, err
		} else if n == 0 {
			return nil, commErr(400, "no_message")
		}
	}
	var id int64
	p := c.opt()
	err := s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `INSERT INTO comm_messages(room_id, author_id, callsign, accent, text, fold, reply_to, client_id, images_json, lang, created_at) VALUES(?,?,?,?,?,?,?,?,'[]','',?)`,
			rid, p.ID, p.Callsign, orEmpty(p.Accent, "cyan"), text, strings.ToLower(text), max(0, b.ReplyTo), b.ClientID, nowStamp())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		for _, f := range want {
			if _, err := tx.ExecContext(c, `UPDATE comm_files SET message_id=? WHERE id=?`, id, f); err != nil {
				return err
			}
		}
		if err := commMark(c, tx, int64(rid), id); err != nil {
			return err
		}
		return commEmit(c, tx, int64(rid), id, "")
	})
	if err != nil {
		if old, e := mine(); e == nil && old != nil { // тот же client_id одновременно из двух окон
			return old, nil
		}
		return nil, err
	}
	if id%200 == 0 { // старые события и картинки, которые загрузили, но не отправили
		_ = c.exec(`DELETE FROM comm_events WHERE at<?`, ago(7*24*time.Hour))
		_ = c.exec(`DELETE FROM comm_files WHERE message_id=0 AND created_at<?`, ago(24*time.Hour))
	}
	return id, nil
}

func commMark(c *ctx, tx *sql.Tx, room, id int64) error {
	_, err := tx.ExecContext(c, `INSERT INTO comm_members(room_id, pilot_id, last_read_id, status, translate) VALUES(?,?,?,'ok',0)
		ON CONFLICT(room_id, pilot_id) DO UPDATE SET last_read_id=MAX(last_read_id, excluded.last_read_id)`, room, c.pid(), id)
	return err
}

func s8CommSend(c *ctx) (any, error) {
	_, room, me, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	var b commIn
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	id, err := c.commPost(room, me, b)
	if err != nil {
		return nil, err
	}
	return c.commOne(id)
}

func s8CommEdit(c *ctx) (any, error) {
	m, room, err := c.commMessage()
	if err != nil {
		return nil, err
	}
	var b commIn
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if int64(integer(m["author_id"])) != c.pid() || str(m["deleted_at"]) != "" || str(m["hidden_at"]) != "" {
		return nil, commErr(403, "not_yours")
	}
	text := commClean(b.Text)
	if rlen(text) > commText {
		return nil, commErr(413, "text_long", "limit", commText)
	}
	if n, err := c.count(`SELECT COUNT(*) FROM comm_files WHERE message_id=?`, m["id"]); err != nil {
		return nil, err
	} else if text == "" && n == 0 {
		return nil, commErr(400, "empty")
	}
	if room["kind"] == "dm" {
		other, err := c.commPartner(int64(integer(room["id"])))
		if err != nil {
			return nil, err
		}
		ok := false
		if other != nil {
			if ok, err = c.commDMOpen(c.pid(), int64(integer(other["pilot_id"]))); err != nil {
				return nil, err
			}
		}
		if !ok {
			return nil, commErr(403, "dm_closed")
		}
	} else if err := c.commMayWrite(room, nil, false); err != nil {
		return nil, err
	}
	if text != str(m["text"]) {
		if err := s2Tx(c, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(c, `UPDATE comm_messages SET text=?, fold=?, lang='', edited_at=? WHERE id=?`, text, strings.ToLower(text), nowStamp(), m["id"]); err != nil {
				return err
			}
			if _, err := tx.ExecContext(c, `DELETE FROM comm_translations WHERE message_id=?`, m["id"]); err != nil {
				return err
			}
			return commEmit(c, tx, int64(integer(m["room_id"])), int64(integer(m["id"])), "")
		}); err != nil {
			return nil, err
		}
	}
	return c.commOne(m["id"])
}

func commWipe(c *ctx, tx *sql.Tx, m M) error {
	for _, q := range []string{`DELETE FROM comm_translations WHERE message_id=?`, `DELETE FROM comm_reactions WHERE message_id=?`, `DELETE FROM comm_files WHERE message_id=?`} {
		if _, err := tx.ExecContext(c, q, m["id"]); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(c, `UPDATE comm_messages SET text='', fold='', lang='', images_json='[]', deleted_at=? WHERE id=?`, nowStamp(), m["id"]); err != nil {
		return err
	}
	return commEmit(c, tx, int64(integer(m["room_id"])), int64(integer(m["id"])), "")
}

func s8CommDelete(c *ctx) (any, error) {
	m, _, err := c.commMessage()
	if err != nil {
		return nil, err
	}
	if int64(integer(m["author_id"])) != c.pid() {
		return nil, commErr(403, "not_yours")
	}
	if str(m["deleted_at"]) == "" {
		err = s2Tx(c, func(tx *sql.Tx) error { return commWipe(c, tx, m) })
	}
	return M{"ok": true}, err
}

func s8CommReact(c *ctx) (any, error) {
	m, room, err := c.commMessage()
	if err != nil {
		return nil, err
	}
	var b struct{ Emoji string }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if !slices.Contains(commReactions, b.Emoji) || str(m["deleted_at"]) != "" || str(m["hidden_at"]) != "" {
		return nil, commErr(400, "bad_reaction")
	}
	if err := s10Limit("comm-react:"+s10Who(c), 60, time.Minute); err != nil {
		return nil, err
	}
	if room["kind"] == "dm" {
		other, err := c.commPartner(int64(integer(room["id"])))
		if err != nil {
			return nil, err
		}
		if other == nil {
			return nil, commErr(403, "dm_closed")
		}
		if ok, err := c.commDMOpen(c.pid(), int64(integer(other["pilot_id"]))); err != nil {
			return nil, err
		} else if !ok {
			return nil, commErr(403, "dm_closed")
		}
	}
	if err := s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `DELETE FROM comm_reactions WHERE message_id=? AND pilot_id=? AND emoji=?`, m["id"], c.pid(), b.Emoji)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := tx.ExecContext(c, `INSERT INTO comm_reactions(message_id, pilot_id, emoji) VALUES(?,?,?)`, m["id"], c.pid(), b.Emoji); err != nil {
				return err
			}
		}
		return commEmit(c, tx, int64(integer(m["room_id"])), int64(integer(m["id"])), "")
	}); err != nil {
		return nil, err
	}
	return c.commOne(m["id"])
}

func (c *ctx) commRead(room, id int64) (any, error) {
	top, err := c.count(`SELECT COALESCE(MAX(id),0) FROM comm_messages WHERE room_id=?`, room)
	if err != nil {
		return nil, err
	}
	if err := s2Tx(c, func(tx *sql.Tx) error { return commMark(c, tx, room, min(id, int64(top))) }); err != nil {
		return nil, err
	}
	return c.commCounts()
}

// ─── картинки ───

func (c *ctx) commMayUpload(room, me M) error {
	if err := c.commMayWrite(room, me, true); err != nil {
		return err
	}
	today, err := c.count(`SELECT COUNT(*) FROM comm_files WHERE pilot_id=? AND created_at>?`, c.pid(), ago(24*time.Hour))
	if err != nil {
		return err
	}
	if today >= commDayFiles {
		return commErr(429, "files_day", "limit", commDayFiles)
	}
	size, err := c.count(`SELECT COALESCE(SUM(size),0) FROM comm_files WHERE pilot_id=?`, c.pid())
	if err != nil {
		return err
	}
	if size >= commAllFiles {
		return commErr(413, "files_full")
	}
	return nil
}

func (c *ctx) commStore(room any, raw []byte) (M, error) {
	img, th, w, h, err := imaging.Process(raw)
	switch {
	case errors.Is(err, imaging.ErrBig):
		return nil, commErr(413, "image_big")
	case err != nil:
		return nil, commErr(415, "image_bad")
	}
	id, err := c.insert(`INSERT INTO comm_files(room_id, pilot_id, message_id, w, h, size, created_at, image, thumb) VALUES(?,?,0,?,?,?,?,?,?)`,
		room, c.pid(), w, h, len(img)+len(th), nowStamp(), img, th)
	return M{"id": id, "w": w, "h": h}, err
}

func s8CommUpload(c *ctx) (any, error) {
	_, room, me, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	if err := c.commMayUpload(room, me); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(c.r.Body, commFileBytes+1))
	if err != nil {
		return nil, herr(400, "bad body")
	}
	if len(raw) > commFileBytes {
		return nil, commErr(413, "image_big")
	}
	return c.commStore(room["id"], raw)
}

func (c *ctx) commMaySee(f M) (bool, error) {
	own := int64(integer(f["pilot_id"])) == c.pid()
	if integer(f["message_id"]) == 0 {
		return own, nil
	}
	m, err := c.row(`SELECT * FROM comm_messages WHERE id=?`, f["message_id"])
	if err != nil || m == nil || str(m["deleted_at"]) != "" {
		return false, err
	}
	if !own { // на сообщение пожаловались: модератор видит и картинку
		mod, err := c.commModerator()
		if err != nil {
			return false, err
		}
		n, err := c.count(`SELECT COUNT(*) FROM comm_reports WHERE message_id=? AND closed_by=0`, m["id"])
		if err != nil {
			return false, err
		}
		if mod && n > 0 {
			return true, nil
		}
	}
	if _, _, err := c.commRoom(int64(integer(f["room_id"]))); err != nil {
		return false, nil //nolint:nilerr // чужой диалог
	}
	return str(m["hidden_at"]) == "" || int64(integer(m["author_id"])) == c.pid(), nil
}

func s8CommFile(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("fid")
	kind := c.param("kind")
	if err != nil || kind != "image" && kind != "thumb" {
		return nil, commErr(404, "no_file")
	}
	f, err := c.row(`SELECT id, room_id, pilot_id, message_id FROM comm_files WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	ok := false
	if f != nil {
		if ok, err = c.commMaySee(f); err != nil {
			return nil, err
		}
	}
	if !ok {
		return nil, commErr(404, "no_file")
	}
	// no-cache: браузер хранит копию, но каждый раз спрашивает — за тем же экраном мог сесть другой пилот
	tag := `"` + strconv.FormatInt(id, 10) + "-" + kind + `"`
	h := c.w.Header()
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", tag)
	h.Set("Vary", "Cookie, Authorization")
	h.Set("X-Content-Type-Options", "nosniff")
	if c.r.Header.Get("If-None-Match") == tag {
		c.w.WriteHeader(http.StatusNotModified)
		return handled, nil
	}
	var raw []byte
	if err := c.db().QueryRowContext(c, `SELECT `+kind+` FROM comm_files WHERE id=?`, id).Scan(&raw); err != nil {
		return nil, err
	}
	h.Set("Content-Type", http.DetectContentType(raw))
	h.Set("Content-Length", strconv.Itoa(len(raw)))
	_, _ = c.w.Write(raw)
	return handled, nil
}

// ─── перевод ───

type commJob struct {
	id  int64
	dst string
}

var commTr = struct {
	sync.Mutex
	wait map[commJob]bool
	slot chan struct{}
}{wait: map[commJob]bool{}, slot: make(chan struct{}, 2)}

// commAsk ставит перевод в очередь. Личный диалог проверяется ещё раз прямо перед отправкой наружу.
func (c *ctx) commAsk(ids []int64, dst string) {
	bg := &ctx{Context: context.Background(), a: c.a, loaded: true}
	for _, id := range ids {
		j := commJob{id, dst}
		commTr.Lock()
		if commTr.wait[j] || len(commTr.wait) > 500 { // лишнее молча отбрасывается: клиент спросит снова
			commTr.Unlock()
			continue
		}
		commTr.wait[j] = true
		commTr.Unlock()
		go func() {
			commTr.slot <- struct{}{}
			defer func() {
				<-commTr.slot
				commTr.Lock()
				delete(commTr.wait, j)
				commTr.Unlock()
			}()
			if err := bg.commTranslate(j); err != nil {
				slog.Warn("comm translate", "err", err)
			}
		}()
	}
}

func (c *ctx) commTranslate(j commJob) error {
	live := func() (M, error) {
		m, err := c.row(`SELECT * FROM comm_messages WHERE id=? AND deleted_at IS NULL AND hidden_at IS NULL AND text<>''`, j.id)
		if err != nil || m == nil {
			return nil, err
		}
		if ok, err := c.commTranslatable(int64(integer(m["room_id"]))); err != nil || !ok {
			return nil, err
		}
		return m, nil
	}
	m, err := live()
	if err != nil || m == nil {
		return err
	}
	src := str(m["text"])
	state, text, lang := "fail", "", ""
	if !locOffline() {
		cx, stop := context.WithTimeout(c, 10*time.Second)
		text, lang, err = commGoogle(cx, src, j.dst)
		stop()
		if err == nil {
			if state = "ok"; lang == j.dst || text == src {
				state = "same"
			}
		}
	}
	if state != "ok" {
		text = ""
	}
	if now, err := live(); err != nil || now == nil || str(now["text"]) != src { // пока переводили, сообщение поправили
		return err
	}
	return s2Tx(c, func(tx *sql.Tx) error {
		if lang != "" {
			if _, err := tx.ExecContext(c, `UPDATE comm_messages SET lang=? WHERE id=?`, lang, j.id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(c, `INSERT INTO comm_translations(message_id, dst, state, text, at) VALUES(?,?,?,?,?)
			ON CONFLICT(message_id, dst) DO UPDATE SET state=excluded.state, text=excluded.text, at=excluded.at`, j.id, j.dst, state, text, nowStamp()); err != nil {
			return err
		}
		return commEmit(c, tx, int64(integer(m["room_id"])), j.id, j.dst)
	})
}

func s8CommTranslate(c *ctx) (any, error) {
	id, room, _, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	var b struct {
		IDs  []int  `json:"ids"`
		Lang string `json:"lang"`
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	dst := commLang(b.Lang)
	if dst == "" {
		return nil, commErr(400, "bad_lang")
	}
	if len(b.IDs) > commPage {
		return nil, herr(422, "too many ids")
	}
	if ok, err := c.commTranslatable(id); err != nil {
		return nil, err
	} else if !ok {
		return nil, commErr(403, "tr_not_agreed")
	}
	ids := make([]any, len(b.IDs))
	for i, x := range b.IDs {
		ids[i] = x
	}
	rows, err := c.commIn(`SELECT id, lang FROM comm_messages WHERE`+c.commSeen(room)+commLive+` AND text<>'' AND id IN (??)`, ids)
	if err != nil {
		return nil, err
	}
	have, err := c.commIn(`SELECT * FROM comm_translations WHERE dst=? AND message_id IN (??)`, ids, dst)
	if err != nil {
		return nil, err
	}
	out, wait := M{}, []int64{}
	ready := map[string]M{}
	for _, t := range have {
		if t["state"] != "fail" || str(t["at"]) > ago(time.Minute) { // минуту не повторяем неудачный перевод
			ready[str(t["message_id"])] = t
		}
	}
	for _, m := range rows {
		k := str(m["id"])
		if t := ready[k]; t != nil {
			out[k] = M{"state": t["state"], "text": t["text"]}
		} else if m["lang"] == dst {
			out[k] = M{"state": "same", "text": ""}
		} else {
			wait = append(wait, int64(integer(m["id"])))
		}
	}
	if len(wait) > 0 {
		if err := s10Limit("comm-tr:"+s10Who(c), 60, time.Minute); err != nil {
			return nil, err
		}
		c.commAsk(wait, dst)
	}
	return M{"tr": out, "wait": wait}, nil
}

// ─── личные ───

func (c *ctx) commBool() (bool, error) {
	f, err := s2Body(c)
	if err != nil {
		return false, err
	}
	f.need("on")
	return f.bool("on", false), f.err
}

func s8CommAllow(c *ctx) (any, error) {
	id, room, me, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	on, err := c.commBool()
	if err != nil {
		return nil, err
	}
	if room["kind"] != "dm" || me["status"] != "ok" {
		return nil, commErr(400, "dm_only")
	}
	if err := s2Tx(c, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(c, `UPDATE comm_members SET translate=? WHERE room_id=? AND pilot_id=?`, b2i(on), id, c.pid()); err != nil {
			return err
		}
		return commEmit(c, tx, id, 0, "")
	}); err != nil {
		return nil, err
	}
	return c.commLists()
}

func s8CommDM(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	var b struct {
		PilotID  int64 `json:"pilot_id"`
		Callsign string
	}
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if err := s10Limit("comm-dm:"+s10Who(c), 30, time.Minute); err != nil {
		return nil, err
	}
	var other *store.Pilot
	var err error
	if b.PilotID != 0 {
		other, err = c.commKnown(b.PilotID)
	} else if n := strings.TrimSpace(b.Callsign); n != "" && rlen(n) <= 64 {
		other, err = c.a.DB.PilotByCallsign(c, n)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	if other == nil || other.IsGuest {
		return nil, commErr(404, "no_pilot")
	}
	if other.ID == c.pid() {
		return nil, commErr(400, "self")
	}
	slug := "dm:" + strconv.FormatInt(min(other.ID, c.pid()), 10) + ":" + strconv.FormatInt(max(other.ID, c.pid()), 10)
	done := func() (any, error) {
		r, err := c.row(`SELECT id FROM comm_rooms WHERE slug=?`, slug)
		if err != nil || r == nil {
			return nil, orElse(err, commErr(409, "again"))
		}
		l, err := c.commLists()
		if err != nil {
			return nil, err
		}
		l["id"] = r["id"]
		return l, nil
	}
	room, err := c.row(`SELECT id FROM comm_rooms WHERE slug=?`, slug)
	if err != nil {
		return nil, err
	}
	if room != nil {
		id := int64(integer(room["id"]))
		if err := s2Tx(c, func(tx *sql.Tx) error { // сам отклонил, а теперь пишет сам
			res, err := tx.ExecContext(c, `UPDATE comm_members SET status='ok' WHERE room_id=? AND pilot_id=? AND status='declined'`, id, c.pid())
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				return commEmit(c, tx, id, 0, "")
			}
			return nil
		}); err != nil {
			return nil, err
		}
		return done()
	}
	if ok, err := c.commDMOpen(c.pid(), other.ID); err != nil {
		return nil, err
	} else if !ok {
		return nil, commErr(403, "dm_closed")
	}
	if n, err := c.count(`SELECT COUNT(*) FROM comm_rooms WHERE creator_id=? AND kind='dm' AND created_at>?`, c.pid(), ago(24*time.Hour)); err != nil {
		return nil, err
	} else if n >= commDayDialogs {
		return nil, commErr(429, "dm_day", "limit", commDayDialogs)
	}
	if err := s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `INSERT OR IGNORE INTO comm_rooms(kind, slug, pos, creator_id, created_at) VALUES('dm',?,0,?,?)`, slug, c.pid(), nowStamp())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(c, `INSERT INTO comm_members(room_id, pilot_id, last_read_id, status, translate) VALUES(?,?,0,'ok',0),(?,?,0,'pending',0)`, id, c.pid(), id, other.ID)
		return err
	}); err != nil {
		return nil, err
	}
	return done()
}

// commKnown — пилот по номеру, только если его сообщения и так видны: иначе перебором
// номеров узнали бы позывные всех.
func (c *ctx) commKnown(id int64) (*store.Pilot, error) {
	n, err := c.count(`SELECT COUNT(*) FROM (SELECT 1 FROM comm_messages WHERE author_id=? AND (room_id IN (SELECT id FROM comm_rooms WHERE kind='room')
		OR room_id IN (SELECT room_id FROM comm_members WHERE pilot_id=?)) LIMIT 1)`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if n > 0 {
		if p, err := c.a.DB.PilotByID(c, id); err == nil && p != nil {
			return p, nil
		}
	}
	return nil, commErr(404, "no_pilot")
}

func s8CommAnswer(c *ctx) (any, error) {
	id, room, me, err := c.commRoomParam()
	if err != nil {
		return nil, err
	}
	on, err := c.commBool()
	if err != nil {
		return nil, err
	}
	if room["kind"] != "dm" {
		return nil, commErr(400, "dm_only")
	}
	if me["status"] == "pending" { // об отказе собеседнику не сообщаем
		st := "declined"
		if on {
			st = "ok"
		}
		if err := s2Tx(c, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(c, `UPDATE comm_members SET status=? WHERE room_id=? AND pilot_id=?`, st, id, c.pid()); err != nil || !on {
				return err
			}
			return commEmit(c, tx, id, 0, "")
		}); err != nil {
			return nil, err
		}
	}
	return c.commLists()
}

func s8CommBlock(on bool) func(*ctx) (any, error) {
	return func(c *ctx) (any, error) {
		if err := c.commCrew(); err != nil {
			return nil, err
		}
		id, err := c.paramInt("pid")
		if err != nil {
			return nil, err
		}
		if !on {
			if err := c.exec(`DELETE FROM comm_blocks WHERE pilot_id=? AND blocked_id=?`, c.pid(), id); err != nil {
				return nil, err
			}
			return c.commState()
		}
		if id == c.pid() {
			return nil, commErr(400, "self")
		}
		if _, err := c.commKnown(id); err != nil {
			return nil, err
		}
		if err := c.exec(`INSERT OR IGNORE INTO comm_blocks(pilot_id, blocked_id) VALUES(?,?)`, c.pid(), id); err != nil {
			return nil, err
		}
		return c.commState()
	}
}

// ─── жалобы и порядок ───

func s8CommReport(c *ctx) (any, error) {
	m, room, err := c.commMessage()
	if err != nil {
		return nil, err
	}
	var b struct{ Reason string }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if rlen(b.Reason) > 300 {
		return nil, herr(422, "invalid reason")
	}
	if int64(integer(m["author_id"])) == c.pid() || str(m["deleted_at"]) != "" {
		return nil, commErr(400, "bad_report")
	}
	if n, err := c.count(`SELECT COUNT(*) FROM comm_reports WHERE pilot_id=? AND created_at>?`, c.pid(), ago(24*time.Hour)); err != nil {
		return nil, err
	} else if n >= commDayReports {
		return nil, commErr(429, "too_many", "retry_after", 3600)
	}
	return M{"ok": true}, s2Tx(c, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(c, `INSERT OR IGNORE INTO comm_reports(message_id, pilot_id, reason, text, created_at, closed_by) VALUES(?,?,?,?,?,0)`,
			m["id"], c.pid(), commClean(b.Reason), m["text"], nowStamp())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 || room["kind"] != "room" || str(m["hidden_at"]) != "" {
			return nil
		}
		var open int
		if err := tx.QueryRowContext(c, `SELECT COUNT(*) FROM comm_reports WHERE message_id=? AND closed_by=0`, m["id"]).Scan(&open); err != nil || open < commToHide {
			return err
		}
		if _, err := tx.ExecContext(c, `UPDATE comm_messages SET hidden_at=? WHERE id=?`, nowStamp(), m["id"]); err != nil {
			return err
		}
		return commEmit(c, tx, int64(integer(m["room_id"])), int64(integer(m["id"])), "")
	})
}

func (c *ctx) commNeedMod() error {
	if err := c.commCrew(); err != nil {
		return err
	}
	ok, err := c.commModerator()
	if err != nil {
		return err
	}
	if !ok {
		return commErr(403, "moderators_only")
	}
	return nil
}

// commDesk — открытые жалобы. Из личного диалога видно только сообщение, на которое пожаловались.
func (c *ctx) commDesk() (any, error) {
	rows, err := c.rows(`SELECT r.message_id, r.reason, r.text AS said, m.author_id, m.callsign, m.created_at, m.hidden_at, m.deleted_at, k.kind, k.slug
		FROM comm_reports r JOIN comm_messages m ON m.id=r.message_id JOIN comm_rooms k ON k.id=m.room_id WHERE r.closed_by=0 ORDER BY r.id LIMIT 500`)
	if err != nil {
		return nil, err
	}
	items, at := []M{}, map[int]M{}
	for _, r := range rows {
		id := integer(r["message_id"])
		x := at[id]
		if x == nil {
			files, err := c.rows(`SELECT id, w, h FROM comm_files WHERE message_id=? ORDER BY id`, id)
			if err != nil {
				return nil, err
			}
			room := "dm"
			if r["kind"] == "room" {
				room = str(r["slug"])
			}
			x = M{"id": id, "room": room, "author": r["author_id"], "callsign": r["callsign"], "files": files, "ts": commTS(r["created_at"]),
				"hidden": str(r["hidden_at"]) != "", "deleted": str(r["deleted_at"]) != "", "count": 0, "reasons": []string{}}
			at[id] = x
			items = append(items, x)
		}
		x["text"], x["count"] = r["said"], x["count"].(int)+1
		if s := str(r["reason"]); s != "" {
			x["reasons"] = append(x["reasons"].([]string), s)
		}
	}
	mutes := []M{}
	ms, err := c.rows(`SELECT p.id, p.callsign, m.until FROM comm_mutes m JOIN pilots p ON p.id=m.pilot_id`)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if u := commTS(m["until"]); u > unixNow() {
			mutes = append(mutes, M{"id": m["id"], "callsign": m["callsign"], "until": u})
		}
	}
	mods, err := c.rows(`SELECT p.id, p.callsign FROM comm_moderators m JOIN pilots p ON p.id=m.pilot_id`)
	return M{"reports": items, "mutes": mutes, "moderators": mods, "admin": c.isDeveloper()}, err
}

func s8CommDecide(c *ctx) (any, error) {
	if err := c.commNeedMod(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("mid")
	if err != nil {
		return nil, err
	}
	var b struct{ Action string }
	if err := c.bind(&b); err != nil {
		return nil, err
	}
	if b.Action != "keep" && b.Action != "delete" {
		return nil, herr(422, "invalid action")
	}
	m, err := c.row(`SELECT m.*, k.kind FROM comm_messages m JOIN comm_rooms k ON k.id=m.room_id WHERE m.id=?`, id)
	if err != nil {
		return nil, err
	}
	open, err := c.count(`SELECT COUNT(*) FROM comm_reports WHERE message_id=? AND closed_by=0`, id)
	if err != nil {
		return nil, err
	}
	if m == nil || m["kind"] != "room" && open == 0 { // без жалоб модератор убирает только в общих комнатах
		return nil, commErr(404, "no_message")
	}
	if err := s2Tx(c, func(tx *sql.Tx) error {
		if b.Action == "delete" && str(m["deleted_at"]) == "" {
			if err := commWipe(c, tx, m); err != nil {
				return err
			}
		} else if b.Action == "keep" && str(m["hidden_at"]) != "" {
			if _, err := tx.ExecContext(c, `UPDATE comm_messages SET hidden_at=NULL WHERE id=?`, id); err != nil {
				return err
			}
			if err := commEmit(c, tx, int64(integer(m["room_id"])), id, ""); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(c, `UPDATE comm_reports SET closed_by=? WHERE message_id=? AND closed_by=0`, c.pid(), id)
		return err
	}); err != nil {
		return nil, err
	}
	return c.commDesk()
}

func s8CommMute(c *ctx) (any, error) {
	if err := c.commNeedMod(); err != nil {
		return nil, err
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	f.need("pilot_id")
	f.need("hours")
	id, hours := f.int("pilot_id", 0), f.intIn("hours", 0, 0, 24*3650)
	if f.err != nil {
		return nil, f.err
	}
	who, err := c.a.DB.PilotByID(c, int64(id))
	if err != nil || who == nil {
		return nil, commErr(404, "no_pilot")
	}
	as := &ctx{Context: c.Context, a: c.a, r: c.r, w: c.w, pilot: who, loaded: true}
	mod, err := as.commModerator()
	if err != nil {
		return nil, err
	}
	if mod && !c.isDeveloper() || as.isDeveloper() {
		return nil, commErr(403, "moderators_only")
	}
	if err := c.exec(`DELETE FROM comm_mutes WHERE pilot_id=?`, id); err != nil {
		return nil, err
	}
	if hours > 0 {
		if err := c.exec(`INSERT INTO comm_mutes(pilot_id, until, by_id) VALUES(?,?,?)`, id, ago(-time.Duration(hours)*time.Hour), c.pid()); err != nil {
			return nil, err
		}
	}
	return c.commDesk()
}

func s8CommAppoint(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	if !c.isDeveloper() { // модераторов назначает только разработчик
		return nil, commErr(403, "moderators_only")
	}
	f, err := s2Body(c)
	if err != nil {
		return nil, err
	}
	f.need("callsign")
	f.need("on")
	name, on := strings.TrimSpace(f.str("callsign", "", 1, 64)), f.bool("on", false)
	if f.err != nil {
		return nil, f.err
	}
	who, err := c.a.DB.PilotByCallsign(c, name)
	if err != nil || who == nil || who.IsGuest {
		return nil, commErr(404, "no_pilot")
	}
	q := `DELETE FROM comm_moderators WHERE pilot_id=?`
	if on {
		q = `INSERT OR IGNORE INTO comm_moderators(pilot_id) VALUES(?)`
	}
	if err := c.exec(q, who.ID); err != nil {
		return nil, err
	}
	return c.commDesk()
}

// ─── прежние адреса: общий чат одной лентой ───

func (c *ctx) commGeneral() (M, M, error) {
	if err := c.commCrew(); err != nil {
		return nil, nil, err
	}
	r, err := c.row(`SELECT id FROM comm_rooms WHERE slug='general'`)
	if err != nil || r == nil {
		return nil, nil, orElse(err, commErr(404, "no_room"))
	}
	return c.commRoom(int64(integer(r["id"])))
}

func commOld(m M) M {
	images := []string{}
	for _, f := range m["files"].([]M) {
		images = append(images, "/api/comm/files/"+str(f["id"])+"/image")
	}
	return M{"id": m["id"], "callsign": m["callsign"], "accent": m["accent"], "text": m["text"], "ts": m["ts"], "mine": m["mine"],
		"images": append(images, m["images"].([]string)...)}
}

func init() {
	on("GET", "/api/comm", func(c *ctx) (any, error) {
		room, me, err := c.commGeneral()
		if err != nil {
			return nil, err
		}
		rows, err := c.rows(`SELECT * FROM comm_messages WHERE` + c.commSeen(room) + commLive + ` ORDER BY id DESC LIMIT 500`)
		if err != nil {
			return nil, err
		}
		slices.Reverse(rows)
		outs, err := c.commOuts(rows, "")
		if err != nil {
			return nil, err
		}
		for i := range outs {
			outs[i] = commOld(outs[i])
		}
		n, err := c.commUnread(room, me["last_read_id"])
		return M{"items": outs, "total": len(outs), "unread": n,
			"limits": M{"max_text": commText, "max_messages": 500, "max_images": 3, "max_image_bytes": 2_000_000}}, err
	})
	on("POST", "/api/comm", func(c *ctx) (any, error) {
		room, me, err := c.commGeneral()
		if err != nil {
			return nil, err
		}
		var b struct {
			Text   string
			Images []string
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if len(b.Images) > 3 {
			return nil, herr(422, "too many images")
		}
		in := commIn{Text: b.Text}
		for _, u := range b.Images {
			raw, err := commDecode(u)
			if err != nil || len(raw) > commFileBytes {
				return nil, commErr(415, "image_bad")
			}
			if err := c.commMayUpload(room, me); err != nil {
				return nil, err
			}
			f, err := c.commStore(room["id"], raw)
			if err != nil {
				return nil, err
			}
			in.Files = append(in.Files, f["id"].(int64))
		}
		id, err := c.commPost(room, me, in)
		if err != nil {
			return nil, err
		}
		m, err := c.commOne(id)
		if err != nil {
			return nil, err
		}
		return commOld(m.(M)), nil
	})
	on("POST", "/api/comm/read", func(c *ctx) (any, error) {
		room, _, err := c.commGeneral()
		if err != nil {
			return nil, err
		}
		_, err = c.commRead(int64(integer(room["id"])), 1<<60)
		return M{"unread": 0}, err
	})
	on("GET", "/api/comm/unread", func(c *ctx) (any, error) {
		if err := c.commCrew(); err != nil {
			return nil, err
		}
		return c.commCounts()
	})
	on("GET", "/api/comm/state", func(c *ctx) (any, error) {
		if err := c.commCrew(); err != nil {
			return nil, err
		}
		return c.commState()
	})
	on("GET", "/api/comm/updates", s8CommUpdates)
	on("GET", "/api/comm/rooms/{room_id}/messages", s8CommMessages)
	on("POST", "/api/comm/rooms/{room_id}/messages", s8CommSend)
	on("GET", "/api/comm/rooms/{room_id}/search", s8CommSearch)
	on("POST", "/api/comm/rooms/{room_id}/read", func(c *ctx) (any, error) {
		id, _, _, err := c.commRoomParam()
		if err != nil {
			return nil, err
		}
		f, err := s2Body(c)
		if err != nil {
			return nil, err
		}
		f.need("id")
		n := f.int("id", 0)
		if f.err != nil || n < 0 {
			return nil, herr(422, "invalid id")
		}
		return c.commRead(id, int64(n))
	})
	on("POST", "/api/comm/rooms/{room_id}/files", s8CommUpload)
	on("POST", "/api/comm/rooms/{room_id}/translate", s8CommTranslate)
	on("POST", "/api/comm/rooms/{room_id}/translation", s8CommAllow)
	on("POST", "/api/comm/rooms/{room_id}/answer", s8CommAnswer)
	on("PATCH", "/api/comm/messages/{mid}", s8CommEdit)
	on("DELETE", "/api/comm/messages/{mid}", s8CommDelete)
	on("POST", "/api/comm/messages/{mid}/react", s8CommReact)
	on("POST", "/api/comm/messages/{mid}/report", s8CommReport)
	on("DELETE", "/api/comm/files/{fid}", func(c *ctx) (any, error) {
		if err := c.commCrew(); err != nil {
			return nil, err
		}
		id, err := c.paramInt("fid")
		if err != nil {
			return nil, err
		}
		return M{"ok": true}, c.exec(`DELETE FROM comm_files WHERE id=? AND pilot_id=? AND message_id=0`, id, c.pid())
	})
	on("GET", "/api/comm/files/{fid}/{kind}", s8CommFile)
	on("POST", "/api/comm/dm", s8CommDM)
	on("POST", "/api/comm/blocks/{pid}", s8CommBlock(true))
	on("DELETE", "/api/comm/blocks/{pid}", s8CommBlock(false))
	on("GET", "/api/comm/moderation", func(c *ctx) (any, error) {
		if err := c.commNeedMod(); err != nil {
			return nil, err
		}
		return c.commDesk()
	})
	on("POST", "/api/comm/moderation/messages/{mid}", s8CommDecide)
	on("POST", "/api/comm/moderation/mute", s8CommMute)
	on("POST", "/api/comm/moderation/moderators", s8CommAppoint)
}
