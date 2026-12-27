package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func init() {
	on("GET", "/api/radio/nowplaying", s5NowPlaying)
	on("GET", "/api/radio/stations/top", s5StationsTop)
	on("GET", "/api/radio/stations/search", s5StationsSearch)
	on("GET", "/api/radio/meta/countries", s5MetaCountries)
	on("GET", "/api/radio/meta/languages", s5MetaLanguages)
	on("GET", "/api/radio/meta/tags", s5MetaTags)
	on("GET", "/api/radio/favs", s5ListFavs)
	on("PUT", "/api/radio/favs", s5PutFavs)
}

func s5NowPlaying(c *ctx) (any, error) {
	u := c.q("url")
	if n := rlen(u); n < 8 || n > 2000 {
		return nil, herr(422, "invalid url")
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, herr(400, "url must be http(s)")
	}
	title := s5FetchICY(u)
	return M{"title": title, "ok": title != nil}, nil
}

func s5StationsTop(c *ctx) (any, error) {
	limit, err := c.qr("limit", 120, 1, 200)
	if err != nil {
		return nil, err
	}
	list, err := s5RBTop(limit)
	if err != nil {
		return nil, herr(503, "radio-browser unreachable: "+err.Error())
	}
	return list, nil
}

func s5StationsSearch(c *ctx) (any, error) {
	limit, err := c.qr("limit", 120, 1, 200)
	if err != nil {
		return nil, err
	}
	list, err := s5RBSearch(c.q("name"), c.q("country"), c.q("language"), c.q("tag"), limit)
	if err != nil {
		return nil, herr(503, "radio-browser unreachable: "+err.Error())
	}
	return list, nil
}

func s5MetaCountries(c *ctx) (any, error) {
	list, err := s5RBCountries()
	if err != nil {
		return nil, herr(503, "radio-browser unreachable: "+err.Error())
	}
	return list, nil
}

func s5MetaLanguages(c *ctx) (any, error) {
	list, err := s5RBLanguages()
	if err != nil {
		return nil, herr(503, "radio-browser unreachable: "+err.Error())
	}
	return list, nil
}

func s5MetaTags(c *ctx) (any, error) {
	list, err := s5RBTags()
	if err != nil {
		return nil, herr(503, "radio-browser unreachable: "+err.Error())
	}
	return list, nil
}

func s5ListFavs(c *ctx) (any, error) {
	p := c.opt()
	if p == nil {
		return []any{}, nil
	}
	rows, err := c.rows(`SELECT payload FROM pilot_radio_favs WHERE pilot_id=? ORDER BY updated_at DESC`, p.ID)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, r := range rows {
		var v any
		if json.Unmarshal([]byte(str(r["payload"])), &v) == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

func s5PutFavs(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	defer c.r.Body.Close()
	var body []M
	if err := json.NewDecoder(c.r.Body).Decode(&body); err != nil {
		return nil, herr(422, "invalid json")
	}
	if err := c.exec(`DELETE FROM pilot_radio_favs WHERE pilot_id=?`, p.ID); err != nil {
		return nil, err
	}
	n := 0
	for _, raw := range body {
		if n >= 40 {
			break
		}
		urlResolved := str(raw["url_resolved"])
		if rlen(urlResolved) < 8 {
			return nil, herr(422, "invalid url_resolved")
		}
		item := M{
			"stationuuid":  str(raw["stationuuid"]),
			"name":         str(raw["name"]),
			"url_resolved": urlResolved,
			"country":      str(raw["country"]),
			"favicon":      str(raw["favicon"]),
			"tags":         str(raw["tags"]),
			"language":     str(raw["language"]),
		}
		uuid := str(item["stationuuid"])
		if uuid == "" {
			uuid = urlResolved
		}
		uuid = cut(uuid, 200)
		payload, _ := json.Marshal(item)
		if err := c.exec(`INSERT INTO pilot_radio_favs(pilot_id, station_uuid, payload, updated_at) VALUES(?,?,?,?)`,
			p.ID, uuid, string(payload), nowStamp()); err != nil {
			return nil, err
		}
		n++
	}
	return M{"ok": true, "count": min(len(body), 40)}, nil
}

// --- SSRF ---

var s5BlockedHosts = map[string]bool{
	"localhost": true, "metadata.google.internal": true, "metadata": true,
	"metadata.azure.com": true, "169.254.169.254": true,
}

func s5HostPublic(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || s5BlockedHosts[h] {
		return false
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return !s5IPBlocked(ip)
	}
	addrs, err := net.LookupIP(h)
	if err != nil || len(addrs) == 0 {
		return false
	}
	for _, ip := range addrs {
		if s5IPBlocked(ip) {
			return false
		}
	}
	return true
}

func s5IPBlocked(ip net.IP) bool {
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4.Equal(net.IPv4(169, 254, 169, 254)) {
		return true
	}
	// reserved: treat IPv4 240/4 as blocked (Go IsPrivate doesn't cover all reserved)
	if ip4 := ip.To4(); ip4 != nil && ip4[0] >= 240 {
		return true
	}
	return false
}

// --- ICY ---

var s5TitleRE = regexp.MustCompile(`(?i)StreamTitle='([^']*)';`)

func s5FetchICY(raw string) *string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !s5HostPublic(u.Hostname()) {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Icy-MetaData", "1")
	req.Header.Set("User-Agent", "StarTypingWeb/1.0")
	req.Header.Set("Accept", "*/*")
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	metaInt := 0
	if v := resp.Header.Get("icy-metaint"); v != "" {
		metaInt = atoi(v)
	} else if v := resp.Header.Get("Icy-MetaInt"); v != "" {
		metaInt = atoi(v)
	}
	if metaInt <= 0 || metaInt > 1_000_000 {
		name := resp.Header.Get("icy-name")
		if name == "" {
			name = resp.Header.Get("ice-name")
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil
		}
		return &name
	}
	const maxBytes = 64_000
	buf := make([]byte, 0, min(maxBytes, metaInt+1+4096))
	tmp := make([]byte, 8192)
	for len(buf) < metaInt+1+4096 && len(buf) < maxBytes {
		n, err := resp.Body.Read(tmp[:min(len(tmp), maxBytes-len(buf))])
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil || len(buf) >= metaInt+1 {
			break
		}
	}
	if len(buf) < metaInt+1 {
		return nil
	}
	metaLen := int(buf[metaInt]) * 16
	start, end := metaInt+1, metaInt+1+metaLen
	if end > len(buf) {
		return nil
	}
	m := s5TitleRE.FindSubmatch(buf[start:end])
	if m == nil {
		return nil
	}
	title := strings.TrimSpace(string(m[1]))
	if title == "" {
		return nil
	}
	return &title
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
