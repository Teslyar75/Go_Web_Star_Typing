package api

import (
	"regexp"
	"strings"
)

var (
	partnerCity = regexp.MustCompile(`^\s*(г|м|місто|город)\.?\s+`)
	partnerURL  = regexp.MustCompile(`^https?://[^\s/]+\.[^\s]+$`)
)

func cityKey(t string) string {
	t = strings.ToLower(strings.NewReplacer("|", " ", "%", " ", "_", " ").Replace(t))
	return strings.Join(strings.Fields(partnerCity.ReplaceAllString(t, "")), " ")
}

func partnerOut(p M) M {
	return M{"id": p["id"], "name": p["name"], "langs": strings.Split(strings.Trim(str(p["langs"]), "|"), "|"), "online": truthy(p["online"]),
		"url": p["url"], "phone": p["phone"], "address": p["address"], "about": p["about"]}
}

func (c *ctx) staff() error {
	if _, err := c.me(); err != nil {
		return err
	}
	if !c.isDev() {
		return herr(403, M{"code": "developer_only"})
	}
	return nil
}

func init() {
	on("GET", "/api/courses/partners", func(c *ctx) (any, error) {
		city, lang := c.q("city"), c.qs("lang", "en")
		if rlen(city) > 80 || rlen(lang) > 8 {
			return nil, herr(422, "invalid query")
		}
		rows, err := c.rows(`SELECT * FROM course_partners WHERE active=1 AND consent_at IS NOT NULL AND instr(langs, ?)>0 ORDER BY name`, "|"+lang+"|")
		if err != nil {
			return nil, err
		}
		key := cityKey(city)
		out, online := []M{}, []M{}
		for _, p := range rows {
			if key != "" && strings.Contains(str(p["cities"]), "|"+key+"|") {
				out = append(out, partnerOut(p))
			} else if truthy(p["online"]) {
				online = append(online, partnerOut(p))
			}
		}
		return M{"partners": append(out, online...)}, nil
	})
	on("POST", "/api/courses/partners", func(c *ctx) (any, error) {
		if err := c.staff(); err != nil {
			return nil, err
		}
		var b struct {
			Name, URL, Phone, Address, About string
			Cities, Langs                    []string
			Online, Consent                  bool
		}
		if err := c.bind(&b); err != nil {
			return nil, err
		}
		if n := rlen(b.Name); n < 2 || n > 120 || len(b.Cities) > 12 || len(b.Langs) == 0 || len(b.Langs) > 5 ||
			rlen(b.URL) > 300 || rlen(b.Phone) > 40 || rlen(b.Address) > 200 || rlen(b.About) > 300 || b.URL != "" && !partnerURL.MatchString(b.URL) {
			return nil, herr(422, "invalid partner")
		}
		var langs []string
		seen := map[string]bool{}
		for _, l := range b.Langs {
			if !strings.Contains(" en de es fr it ", " "+l+" ") || l == "" {
				return nil, herr(422, "unknown language")
			}
			if !seen[l] {
				seen[l] = true
				langs = append(langs, l)
			}
		}
		if !b.Consent {
			return nil, herr(400, M{"code": "consent_required"})
		}
		var keys []string
		for _, x := range b.Cities {
			if k := cityKey(x); k != "" && !seen["c:"+k] {
				seen["c:"+k] = true
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 && !b.Online {
			return nil, herr(400, M{"code": "city_required"})
		}
		cities := ""
		if len(keys) > 0 {
			cities = "|" + strings.Join(keys, "|") + "|"
		}
		if rlen(cities) > 600 {
			return nil, herr(400, M{"code": "too_many_cities"})
		}
		id, err := c.insert(`INSERT INTO course_partners(name, cities, langs, online, url, phone, address, about, active, consent_at, consent_terms) VALUES(?,?,?,?,?,?,?,?,1,?,?)`,
			strings.TrimSpace(b.Name), cities, "|"+strings.Join(langs, "|")+"|", b2i(b.Online), b.URL, strings.TrimSpace(b.Phone), strings.TrimSpace(b.Address), strings.TrimSpace(b.About), nowStamp(), "2026-12")
		if err != nil {
			return nil, err
		}
		p, err := c.row(`SELECT * FROM course_partners WHERE id=?`, id)
		return partnerOut(p), err
	})
	on("DELETE", "/api/courses/partners/{partner_id}", func(c *ctx) (any, error) {
		if err := c.staff(); err != nil {
			return nil, err
		}
		id, err := c.paramInt("partner_id")
		if err != nil {
			return nil, err
		}
		res, err := c.db().ExecContext(c, `DELETE FROM course_partners WHERE id=?`, id)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, herr(404, M{"code": "not_found"})
		}
		return M{"ok": true}, nil
	})
}
