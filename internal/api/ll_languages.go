package api

import (
	"math"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

func init() {
	on("GET", "/api/languages", llLanguages)
	on("GET", "/api/ui-languages", func(c *ctx) (any, error) { return content.JSON("ui_languages"), nil })
	on("GET", "/api/i18n/{code}", llI18n)
}

func llLevelForXP(xp int) string {
	for _, s := range []struct {
		xp    int
		level string
	}{{5000, "C2"}, {3000, "C1"}, {1500, "B2"}, {800, "B1"}, {300, "A2"}} {
		if xp >= s.xp {
			return s.level
		}
	}
	return "A1"
}

func llSegments(xp, total, known int) int {
	const segments = 10
	if total > 0 && known > 0 {
		return max(1, int(math.RoundToEven(float64(known)/float64(total)*segments)))
	}
	if xp > 0 {
		return segments
	}
	return 0
}

func llLanguages(c *ctx) (any, error) {
	rows := []M{}
	for _, l := range content.Languages() {
		xp, total, known := 0, 0, 0
		if c.pid() != 0 {
			r, err := c.row(`SELECT data FROM language_progress WHERE pilot_id=? AND language=?`, c.pid(), l.Code)
			if err != nil {
				return nil, err
			}
			data := parseObj(str(r["data"]))
			xp = integer(obj(data["xp"])["total"])
			cards := obj(data["cards"])
			total = len(cards)
			for _, raw := range cards {
				cd := obj(raw)
				if truthy(cd["known"]) || truthy(cd["learned"]) {
					known++
				}
			}
		}
		segs := llSegments(xp, total, known)
		rows = append(rows, M{
			"code": l.Code, "name": l.NameTarget, "native_name": l.NameNative, "flag": l.Flag,
			"available_sections": llNonNil(l.Sections), "xp": xp,
			"level": llLevelForXP(xp), "started": segs > 0, "segments": segs, "segments_total": 10,
		})
	}
	return M{"languages": rows}, nil
}

func llI18n(c *ctx) (any, error) {
	code := c.param("code")
	for _, l := range arr(obj(content.JSON("ui_languages"))["languages"]) {
		if str(obj(l)["code"]) == code {
			return M{"code": code, "strings": content.JSON("i18n_" + code)}, nil
		}
	}
	return nil, herr(404, "unknown interface language")
}
