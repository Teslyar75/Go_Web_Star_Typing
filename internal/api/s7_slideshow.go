package api

import (
	"embed"
	"encoding/json"
	"math/rand"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed themes/*.json
var s7Themes embed.FS

var (
	s7SkinRe   = regexp.MustCompile(`^[a-z_]{2,32}$`)
	s7HTMLRe   = regexp.MustCompile(`<[^>]+>`)
	s7SlideMu  sync.Mutex
	s7SlideHit = map[string]s7SlideCache{}
)

type s7SlideCache struct {
	at    time.Time
	items []M
}

func init() {
	on("GET", "/api/slideshow/providers", s7SlideProviders)
	on("GET", "/api/slideshow/images", s7SlideImages)
	on("POST", "/api/slideshow/unsplash/track", s7SlideTrack)
}

func s7ThemeSlide(skin string) M {
	if !s7SkinRe.MatchString(skin) {
		return nil
	}
	raw, err := s7Themes.ReadFile("themes/" + skin + ".json")
	if err != nil {
		return M{}
	}
	var doc M
	if json.Unmarshal(raw, &doc) != nil {
		return M{}
	}
	if m, ok := doc["slideshow"].(map[string]any); ok {
		return m
	}
	return M{}
}

func s7SlideProviders(c *ctx) (any, error) {
	unsplash := strings.TrimSpace(envOr("UNSPLASH_ACCESS_KEY", "")) != ""
	def := "wikimedia"
	if unsplash {
		def = "unsplash"
	}
	return M{
		"default": def, "unsplash": unsplash, "wikimedia": true, "pexels": false,
		"pexels_note": "paused",
		"links":       M{"unsplash": "https://unsplash.com/developers", "pexels": "https://www.pexels.com/api/"},
		"paid": []M{
			{"id": "shutterstock", "name": "Shutterstock", "url": "https://www.shutterstock.com/developers"},
			{"id": "getty", "name": "Getty Images", "url": "https://developers.gettyimages.com/"},
			{"id": "adobe_stock", "name": "Adobe Stock", "url": "https://developer.adobe.com/stock/"},
		},
	}, nil
}

func s7JSON(u string, headers map[string]string) (any, error) {
	if headers == nil {
		headers = map[string]string{}
	}
	headers["User-Agent"] = "StarTypingWeb/0.9 (idle-slideshow)"
	code, data, err := httpJSON("GET", u, headers, nil, 12*time.Second)
	if err != nil || code >= 400 {
		return nil, errString("fetch")
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		return nil, errString("json")
	}
	return v, nil
}

func s7WikiPages(data any) []M {
	root, _ := data.(map[string]any)
	q, _ := root["query"].(map[string]any)
	pages, _ := q["pages"].(map[string]any)
	var out []M
	for _, pg := range pages {
		m, _ := pg.(map[string]any)
		info, _ := m["imageinfo"].([]any)
		if len(info) == 0 {
			continue
		}
		ii, _ := info[0].(map[string]any)
		mime := str(ii["mime"])
		if mime != "image/jpeg" && mime != "image/png" {
			continue
		}
		u := orEmpty(ii["thumburl"], str(ii["url"]))
		if u == "" {
			continue
		}
		meta, _ := ii["extmetadata"].(map[string]any)
		artist := ""
		if a, ok := meta["Artist"].(map[string]any); ok {
			artist = s7HTMLRe.ReplaceAllString(str(a["value"]), "")
		}
		out = append(out, M{"url": u, "title": str(m["title"]), "author": strings.TrimSpace(artist), "source": "wikimedia"})
	}
	return out
}

func s7FetchWikiCats(cats []string) []M {
	var out []M
	for _, cat := range cats {
		if len(out) >= 40 {
			break
		}
		q := url.Values{}
		q.Set("action", "query")
		q.Set("format", "json")
		q.Set("generator", "categorymembers")
		q.Set("gcmtitle", cat)
		q.Set("gcmtype", "file")
		q.Set("gcmlimit", "20")
		q.Set("prop", "imageinfo")
		q.Set("iiprop", "url|size|extmetadata|mime")
		q.Set("iiurlwidth", "1920")
		data, err := s7JSON("https://commons.wikimedia.org/w/api.php?"+q.Encode(), nil)
		if err != nil {
			continue
		}
		out = append(out, s7WikiPages(data)...)
	}
	return out
}

func s7FetchTopics(topics []string, per int) []M {
	if per <= 0 {
		per = 3
	}
	var out []M
	for i, topic := range topics {
		if i >= 12 {
			break
		}
		q := url.Values{}
		q.Set("action", "query")
		q.Set("format", "json")
		q.Set("generator", "search")
		q.Set("gsrsearch", "filetype:bitmap "+topic)
		q.Set("gsrnamespace", "6")
		q.Set("gsrlimit", "30")
		q.Set("prop", "imageinfo")
		q.Set("iiprop", "url|size|extmetadata|mime")
		q.Set("iiurlwidth", "1920")
		data, err := s7JSON("https://commons.wikimedia.org/w/api.php?"+q.Encode(), nil)
		if err != nil {
			continue
		}
		pages := s7WikiPages(data)
		if len(pages) > per {
			pages = pages[:per]
		}
		out = append(out, pages...)
	}
	return out
}

func s7FetchUnsplash(queries []string, key string) []M {
	var out []M
	for _, q := range queries {
		u := "https://api.unsplash.com/search/photos?per_page=8&query=" + url.QueryEscape(q)
		data, err := s7JSON(u, map[string]string{"Authorization": "Client-ID " + key})
		if err != nil {
			continue
		}
		root, _ := data.(map[string]any)
		results, _ := root["results"].([]any)
		for _, r := range results {
			m, _ := r.(map[string]any)
			urls, _ := m["urls"].(map[string]any)
			user, _ := m["user"].(map[string]any)
			links, _ := m["links"].(map[string]any)
			img := orEmpty(urls["regular"], str(urls["full"]))
			if img == "" {
				continue
			}
			out = append(out, M{
				"url": img, "title": str(m["alt_description"]), "author": str(user["name"]),
				"source": "unsplash", "download_location": str(links["download_location"]),
				"html": str(links["html"]) + "?utm_source=star_typing&utm_medium=referral",
			})
		}
	}
	return out
}

func s7AsStrings(v any) []string {
	switch x := v.(type) {
	case []any:
		var out []string
		for _, i := range x {
			if s := str(i); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return x
	}
	return nil
}

func s7SlideImages(c *ctx) (any, error) {
	skin := c.q("skin")
	if !s7SkinRe.MatchString(skin) {
		return nil, herr(400, "bad skin")
	}
	conf := s7ThemeSlide(skin)
	if conf == nil {
		return nil, herr(400, "bad skin")
	}
	prov := c.qs("provider", "auto")
	key := strings.TrimSpace(osUnsplash())
	if prov == "auto" {
		if key != "" {
			prov = "unsplash"
		} else {
			prov = "wikimedia"
		}
	}
	if prov == "unsplash" && key == "" {
		prov = "wikimedia"
	}
	if prov != "wikimedia" && prov != "unsplash" {
		prov = "wikimedia"
	}
	ck := prov + ":" + skin
	s7SlideMu.Lock()
	hit, ok := s7SlideHit[ck]
	s7SlideMu.Unlock()
	var items []M
	if ok && time.Since(hit.at) < 6*time.Hour && len(hit.items) > 0 {
		items = append([]M{}, hit.items...)
	} else {
		queries := s7AsStrings(conf["queries"])
		if len(queries) == 0 {
			queries = s7AsStrings(conf["topics"])
		}
		cats := s7AsStrings(conf["wikimedia"])
		topics := s7AsStrings(conf["topics"])
		per := integer(conf["per_topic"])
		if prov == "unsplash" {
			items = s7FetchUnsplash(queries, key)
			if len(items) == 0 {
				prov, ck = "wikimedia", "wikimedia:"+skin
				items = s7FetchWikiCats(cats)
				if len(topics) > 0 {
					items = append(items, s7FetchTopics(topics, per)...)
				}
			}
		} else {
			items = s7FetchWikiCats(cats)
			if len(topics) > 0 {
				items = append(items, s7FetchTopics(topics, per)...)
			}
			if len(items) == 0 && len(queries) > 0 {
				items = s7FetchTopics(queries, per)
			}
		}
		var keep []M
		for _, it := range items {
			if str(it["url"]) != "" {
				keep = append(keep, it)
			}
		}
		items = keep
		if len(items) > 0 {
			s7SlideMu.Lock()
			s7SlideHit[ck] = s7SlideCache{time.Now(), items}
			s7SlideMu.Unlock()
		}
	}
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	if len(items) > 40 {
		items = items[:40]
	}
	if items == nil {
		items = []M{}
	}
	return M{"provider": prov, "items": items}, nil
}

func osUnsplash() string { return envOr("UNSPLASH_ACCESS_KEY", "") }

func s7SlideTrack(c *ctx) (any, error) {
	key := osUnsplash()
	if key == "" {
		return M{"ok": false}, nil
	}
	loc := c.q("download_location")
	if !strings.HasPrefix(loc, "https://api.unsplash.com/photos/") {
		return nil, herr(400, "bad location")
	}
	_, err := s7JSON(loc, map[string]string{"Authorization": "Client-ID " + key})
	return M{"ok": err == nil}, nil
}
