package api

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const (
	commMaxText   = 500
	commMaxMsgs   = 500
	commMaxImages = 3
	commMaxImage  = 2_000_000
)

var commDataURL = regexp.MustCompile(`(?i)^data:(image/(?:png|jpeg|jpg|gif|webp));base64,([A-Za-z0-9+/=\s]+)$`)

func init() {
	on("GET", "/api/comm", s8CommList)
	on("GET", "/api/comm/unread", s8CommUnread)
	on("POST", "/api/comm", s8CommSend)
	on("POST", "/api/comm/read", s8CommRead)
}

func commTS(v any) float64 {
	t := store.ParseStamp(str(v))
	if t.IsZero() {
		return 0
	}
	return float64(t.UnixNano()) / 1e9
}

func commImages(raw string) []string {
	var data []any
	if json.Unmarshal([]byte(orEmpty(raw, "[]")), &data) != nil {
		return []string{}
	}
	var out []string
	for _, x := range data {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
		if len(out) >= commMaxImages {
			break
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func commOut(r M, pid int64) M {
	return M{
		"id": r["id"], "callsign": r["callsign"], "accent": orEmpty(r["accent"], "cyan"),
		"text": r["text"], "images": commImages(str(r["images_json"])), "ts": commTS(r["created_at"]),
		"mine": int64(integer(r["author_id"])) == pid,
	}
}

func (c *ctx) commCrew() error {
	p, err := c.me()
	if err != nil {
		return err
	}
	if p.IsGuest {
		return herr(401, "login required")
	}
	return nil
}

func (c *ctx) commLastRead() float64 {
	row, _ := c.row(`SELECT last_ts FROM comm_read WHERE pilot_id=?`, c.pid())
	if row == nil {
		return 0
	}
	return num(row["last_ts"])
}

func (c *ctx) commUnreadN() (int, error) {
	last := c.commLastRead()
	rows, err := c.rows(`SELECT author_id, created_at FROM comm_messages`)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if int64(integer(r["author_id"])) != c.pid() && commTS(r["created_at"]) > last {
			n++
		}
	}
	return n, nil
}

func (c *ctx) commMark(ts float64) error {
	return c.exec(`INSERT INTO comm_read(pilot_id, last_ts) VALUES(?,?)
		ON CONFLICT(pilot_id) DO UPDATE SET last_ts = CASE WHEN comm_read.last_ts < excluded.last_ts THEN excluded.last_ts ELSE comm_read.last_ts END`,
		c.pid(), ts)
}

func s8CommList(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	rows, err := c.rows(`SELECT * FROM comm_messages ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(rows))
	for _, r := range rows {
		items = append(items, commOut(r, c.pid()))
	}
	unread, err := c.commUnreadN()
	if err != nil {
		return nil, err
	}
	return M{"items": items, "total": len(rows), "unread": unread, "limits": M{
		"max_text": commMaxText, "max_messages": commMaxMsgs, "max_images": commMaxImages, "max_image_bytes": commMaxImage,
	}}, nil
}

func s8CommUnread(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	n, err := c.commUnreadN()
	if err != nil {
		return nil, err
	}
	return M{"unread": n}, nil
}

func s8CommSend(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	text := cut(collapseSpace(str(b["text"])), commMaxText)
	var images []string
	if raw, ok := b["images"].([]any); ok {
		if len(raw) > commMaxImages {
			return nil, herr(422, "too many images")
		}
		for _, x := range raw {
			s := strings.TrimSpace(str(x))
			m := commDataURL.FindStringSubmatch(s)
			if m == nil {
				return nil, herr(422, "bad image")
			}
			b64 := strings.Join(strings.Fields(m[2]), "")
			decoded, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				decoded, err = base64.RawStdEncoding.DecodeString(b64)
			}
			if err != nil {
				return nil, herr(422, "bad image")
			}
			if len(decoded) > commMaxImage {
				return nil, herr(422, "image too large")
			}
			mime := strings.ToLower(strings.ReplaceAll(m[1], "image/jpg", "image/jpeg"))
			images = append(images, "data:"+mime+";base64,"+b64)
		}
	}
	if text == "" && len(images) == 0 {
		return nil, herr(400, "empty")
	}
	p := c.opt()
	now := nowStamp()
	id, err := c.insert(`INSERT INTO comm_messages(author_id, callsign, accent, text, images_json, created_at) VALUES(?,?,?,?,?,?)`,
		c.pid(), p.Callsign, orEmpty(p.Accent, "cyan"), text, toJSON(images), now)
	if err != nil {
		return nil, err
	}
	extra, err := c.rows(`SELECT id FROM comm_messages ORDER BY id DESC LIMIT -1 OFFSET ?`, commMaxMsgs)
	if err != nil {
		return nil, err
	}
	for _, e := range extra {
		_ = c.exec(`DELETE FROM comm_messages WHERE id=?`, e["id"])
	}
	row, err := c.row(`SELECT * FROM comm_messages WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	_ = c.commMark(commTS(row["created_at"]))
	return commOut(row, c.pid()), nil
}

func s8CommRead(c *ctx) (any, error) {
	if err := c.commCrew(); err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT created_at FROM comm_messages ORDER BY id DESC LIMIT 1`)
	if err != nil {
		return nil, err
	}
	ts := 0.0
	if row != nil {
		ts = commTS(row["created_at"])
	} else {
		ts = float64(time.Now().UnixNano()) / 1e9
		ts = 0
	}
	if err := c.commMark(ts); err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}
