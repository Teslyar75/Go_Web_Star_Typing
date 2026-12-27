package api

import (
	"crypto/sha1"
	"encoding/hex"
	"strconv"
)

const (
	slidesLimit    = 100
	slidesImageMax = 2 << 20
	slidesThumbMax = 80_000
	slidesNameMax  = 80
)

func init() {
	on("GET", "/api/slides", s7SlidesList)
	on("POST", "/api/slides", s7SlidesAdd)
	on("PUT", "/api/slides/order", s7SlidesOrder)
	on("PATCH", "/api/slides/{slide_id}", s7SlidesPatch)
	on("DELETE", "/api/slides/{slide_id}", s7SlidesDelete)
	on("GET", "/api/slides/{slide_id}/{kind}", s7SlidesFile)
}

func slidesName(s string) string { return cut(collapseSpace(s), slidesNameMax) }

func slidesOut(r M) M {
	d := str(r["digest"])
	if len(d) > 12 {
		d = d[:12]
	}
	return M{"id": r["id"], "name": r["name"], "on": truthy(r["shown"]), "w": r["w"], "h": r["h"], "v": d}
}

func slidesJPEG(raw []byte) bool {
	if len(raw) < 4 || raw[0] != 0xff || raw[1] != 0xd8 || raw[2] != 0xff {
		return false
	}
	i := len(raw)
	for i > 0 && raw[i-1] == 0 {
		i--
	}
	return i >= 2 && raw[i-2] == 0xff && raw[i-1] == 0xd9
}

func (c *ctx) slidesRows() ([]M, error) {
	return c.rows(`SELECT id, digest, name, shown, pos, w, h FROM pilot_slides WHERE pilot_id=? ORDER BY pos, id`, c.pid())
}

func (c *ctx) slidesOwn() (M, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("slide_id")
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT id, digest, name, shown, pos, w, h FROM pilot_slides WHERE id=? AND pilot_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "slide not found")
	}
	return row, nil
}

func s7SlidesList(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	rows, err := c.slidesRows()
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(rows))
	for _, r := range rows {
		items = append(items, slidesOut(r))
	}
	return M{"items": items, "limit": slidesLimit}, nil
}

func s7SlidesAdd(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	form, err := readForm(c, slidesImageMax)
	if err != nil {
		return nil, err
	}
	img, th := form.files["file"], form.files["thumb"]
	if len(img) == 0 || len(th) == 0 {
		return nil, herr(422, "file required")
	}
	if len(img[0].data) > slidesImageMax {
		return nil, herr(413, "photo too large")
	}
	if len(th[0].data) > slidesThumbMax {
		return nil, herr(413, "thumb too large")
	}
	if !slidesJPEG(img[0].data) || !slidesJPEG(th[0].data) {
		return nil, herr(415, "jpeg required")
	}
	sum := sha1.Sum(img[0].data)
	digest := hex.EncodeToString(sum[:])
	if row, err := c.row(`SELECT id FROM pilot_slides WHERE pilot_id=? AND digest=?`, c.pid(), digest); err != nil {
		return nil, err
	} else if row != nil {
		return nil, herr(409, "already added")
	}
	n, err := c.count(`SELECT COUNT(*) FROM pilot_slides WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	if n >= slidesLimit {
		return nil, herr(422, "no more than 100 photos")
	}
	last, err := c.count(`SELECT COALESCE(MAX(pos),0) FROM pilot_slides WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	w, _ := strconv.Atoi(form.field("w"))
	h, _ := strconv.Atoi(form.field("h"))
	if w < 1 || w > 20000 || h < 1 || h > 20000 {
		return nil, herr(422, "invalid size")
	}
	id, err := c.insert(`INSERT INTO pilot_slides(pilot_id, digest, name, shown, pos, w, h, image, thumb) VALUES(?,?,?,1,?,?,?,?,?)`,
		c.pid(), digest, slidesName(form.field("name")), last+1, w, h, img[0].data, th[0].data)
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT id, digest, name, shown, pos, w, h FROM pilot_slides WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	return slidesOut(row), nil
}

func s7SlidesOrder(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	raw, _ := b["ids"].([]any)
	if len(raw) > slidesLimit {
		return nil, herr(422, "too many ids")
	}
	place := map[int]int{}
	for i, x := range raw {
		place[integer(x)] = i
	}
	rows, err := c.slidesRows()
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(rows); i++ {
		for j := i + 1; j < len(rows); j++ {
			pi, oki := place[integer(rows[i]["id"])]
			pj, okj := place[integer(rows[j]["id"])]
			if !oki {
				pi = len(place)
			}
			if !okj {
				pj = len(place)
			}
			if pj < pi || (pj == pi && integer(rows[j]["id"]) < integer(rows[i]["id"])) {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
	for n, r := range rows {
		if err := c.exec(`UPDATE pilot_slides SET pos=? WHERE id=? AND pilot_id=?`, n+1, r["id"], c.pid()); err != nil {
			return nil, err
		}
	}
	items := make([]M, 0, len(rows))
	for _, r := range rows {
		items = append(items, slidesOut(r))
	}
	return M{"items": items, "limit": slidesLimit}, nil
}

func s7SlidesPatch(c *ctx) (any, error) {
	row, err := c.slidesOwn()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	name, shown := str(row["name"]), truthy(row["shown"])
	if _, ok := b["name"]; ok && b["name"] != nil {
		name = slidesName(str(b["name"]))
	}
	if _, ok := b["on"]; ok && b["on"] != nil {
		shown = truthy(b["on"])
	}
	if err := c.exec(`UPDATE pilot_slides SET name=?, shown=? WHERE id=? AND pilot_id=?`, name, b2i(shown), row["id"], c.pid()); err != nil {
		return nil, err
	}
	row["name"], row["shown"] = name, b2i(shown)
	return slidesOut(row), nil
}

func s7SlidesDelete(c *ctx) (any, error) {
	row, err := c.slidesOwn()
	if err != nil {
		return nil, err
	}
	if err := c.exec(`DELETE FROM pilot_slides WHERE id=? AND pilot_id=?`, row["id"], c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}

func s7SlidesFile(c *ctx) (any, error) {
	kind := c.param("kind")
	if kind != "image" && kind != "thumb" {
		return nil, herr(404, "not found")
	}
	row, err := c.slidesOwn()
	if err != nil {
		return nil, err
	}
	data, err := c.blob(`SELECT `+kind+` FROM pilot_slides WHERE id=? AND pilot_id=?`, row["id"], c.pid())
	if err != nil {
		return nil, err
	}
	writeBytes(c, 200, "image/jpeg", data, map[string]string{
		"Cache-Control": "private, max-age=604800", "Vary": "Cookie", "X-Content-Type-Options": "nosniff",
	})
	return handled, nil
}
