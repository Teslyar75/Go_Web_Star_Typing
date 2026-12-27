package api

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

func init() {
	on("GET", "/api/catalog/gutenberg/search", s9CatSearch)
	on("GET", "/api/catalog/gutenberg/popular", s9CatPopular)
	on("GET", "/api/catalog/gutenberg/cefr", s9CatCEFR)
	on("POST", "/api/catalog/gutenberg/import", s9CatImport)
	on("GET", "/api/catalog/gutenberg/bilingual", s9CatBilingual)
	on("POST", "/api/catalog/gutenberg/bilingual/import", s9CatBiImport)
	on("GET", "/api/catalog/bilinguis/list", s9CatBilinguis)
	on("POST", "/api/catalog/bilinguis/import", s9CatBilinguisImport)
}

const gutendex = "https://gutendex.com/books/"

var (
	catStart = regexp.MustCompile(`(?i)\*\*\*\s*START OF (?:THE|THIS) PROJECT GUTENBERG EBOOK[^*\n]*\*\*\*`)
	catEnd   = regexp.MustCompile(`(?i)\*\*\*\s*END OF (?:THE|THIS) PROJECT GUTENBERG EBOOK`)
	cefrIDs  = map[string][]int{
		"A1": {21, 113, 2591, 55, 301, 500, 14838, 1597},
		"A2": {16, 11, 12, 46, 74, 35, 514, 47},
		"B1": {120, 215, 76, 1661, 244, 2852, 308, 42},
		"B2": {84, 1342, 1260, 174, 98, 345, 1400, 25344},
		"C1": {2701, 36, 64317, 766, 730, 996, 4217, 25305},
		"C2": {4300, 1727, 1497, 1232, 2600, 1399, 6130, 28054},
	}
	cefrTopics = map[string]string{"A1": "children", "A2": "juvenile", "B1": "adventure", "B2": "fiction", "C1": "literature", "C2": "philosophy"}
	biSeed     = [][4]any{
		{"en", 5200, "de", 22367}, {"en", 11, "de", 19778}, {"en", 12, "de", 28881},
		{"en", 1342, "de", 10765}, {"en", 84, "de", 10166}, {"en", 345, "de", 10066},
		{"en", 98, "fr", 13951}, {"en", 103, "fr", 46501}, {"en", 164, "fr", 50916},
		{"en", 1184, "fr", 17989}, {"en", 996, "es", 2000}, {"en", 500, "it", 19717},
	}
	bilinguisBooks = []M{
		{"slug": "alice", "title": "Alice's Adventures in Wonderland", "author": "Lewis Carroll", "pairs": [][2]string{{"en", "ru"}, {"en", "uk"}, {"ru", "en"}, {"uk", "en"}}},
		{"slug": "tomsawyer", "title": "The Adventures of Tom Sawyer", "author": "Mark Twain", "pairs": [][2]string{{"en", "ru"}, {"ru", "en"}}},
		{"slug": "baskerville", "title": "The Hound of the Baskervilles", "author": "Arthur Conan Doyle", "pairs": [][2]string{{"en", "ru"}, {"en", "uk"}, {"ru", "en"}, {"uk", "en"}}},
		{"slug": "metamorphosis", "title": "The Metamorphosis", "author": "Franz Kafka", "pairs": [][2]string{{"en", "ru"}, {"en", "uk"}, {"ru", "en"}, {"uk", "en"}}},
	}
)

func catJSON(rawURL string) (M, error) {
	if !safeURL(rawURL) {
		return nil, herr(400, "unsafe url")
	}
	code, data, err := httpGet(rawURL, map[string]string{"Accept": "application/json"}, 25*time.Second, 4<<20)
	if err != nil {
		return nil, herr(503, "catalog unreachable")
	}
	if code >= 400 {
		return nil, herr(400, "catalog HTTP "+itoa(code))
	}
	var m M
	if json.Unmarshal(data, &m) != nil {
		return nil, herr(503, "catalog unreachable")
	}
	return m, nil
}

func catBytes(rawURL string) ([]byte, error) {
	if !safeURL(rawURL) {
		return nil, herr(400, "unsafe url")
	}
	code, data, err := httpGet(rawURL, nil, 25*time.Second, 8<<20)
	if err != nil {
		return nil, herr(503, "download unreachable")
	}
	if code >= 400 {
		return nil, herr(400, "download HTTP "+itoa(code))
	}
	return data, nil
}

func catAuthors(item M) string {
	var names []string
	if arr, ok := item["authors"].([]any); ok {
		for _, a := range arr {
			if m, ok := a.(map[string]any); ok {
				if n := strings.TrimSpace(str(m["name"])); n != "" {
					names = append(names, n)
				}
			}
		}
	}
	return strings.Join(names, ", ")
}

func catPlain(formats M) string {
	for k, v := range formats {
		kl := strings.ToLower(k)
		if strings.Contains(kl, "text/plain") && strings.Contains(kl, "charset=utf-8") {
			return str(v)
		}
	}
	for k, v := range formats {
		kl := strings.ToLower(k)
		if strings.Contains(kl, "text/plain") && !strings.Contains(kl, "zip") {
			return str(v)
		}
	}
	return ""
}

func catCover(formats M) string {
	for k, v := range formats {
		u := str(v)
		kl := strings.ToLower(k)
		if u != "" && (strings.HasPrefix(kl, "image/") || strings.Contains(kl, "cover") || strings.HasSuffix(strings.ToLower(u), ".jpg") || strings.HasSuffix(strings.ToLower(u), ".png")) {
			return u
		}
	}
	return orEmpty(formats["image/jpeg"], str(formats["image/png"]))
}

func catNorm(item M, cefr string) M {
	if item["id"] == nil {
		return nil
	}
	formats, _ := item["formats"].(map[string]any)
	if formats == nil {
		formats = M{}
	}
	cover := catCover(formats)
	langs := []string{}
	if arr, ok := item["languages"].([]any); ok {
		for _, x := range arr {
			langs = append(langs, str(x))
		}
	}
	var cefrV any
	if cefr != "" {
		cefrV = cefr
	}
	return M{
		"id": integer(item["id"]), "title": strings.TrimSpace(str(item["title"])), "authors": catAuthors(item),
		"languages": langs, "text_url": catPlain(formats), "cover_url": cover, "has_cover": cover != "",
		"download_count": integer(item["download_count"]), "cefr": cefrV,
	}
}

func catPack(data M, query, cefr string) M {
	var results []M
	if arr, ok := data["results"].([]any); ok {
		for _, x := range arr {
			if m, ok := x.(map[string]any); ok {
				if b := catNorm(m, cefr); b != nil {
					results = append(results, b)
				}
			}
		}
	}
	if results == nil {
		results = []M{}
	}
	count := integer(data["count"])
	if count == 0 {
		count = len(results)
	}
	return M{"results": results, "count": count, "query": query, "next": data["next"] != nil && str(data["next"]) != ""}
}

func catDecode(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	return string(raw)
}

func catStrip(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if loc := catStart.FindStringIndex(text); loc != nil {
		text = text[loc[1]:]
	}
	if loc := catEnd.FindStringIndex(text); loc != nil {
		text = text[:loc[0]]
	}
	return strings.TrimSpace(text)
}

func catLooksBook(raw []byte) bool {
	s := strings.ToLower(string(raw[:min(len(raw), 400)]))
	return !strings.Contains(s, "<html") && len(raw) > 200
}

func catDownload(gid int) ([]byte, string, error) {
	urls := [][2]string{
		{"https://www.gutenberg.org/cache/epub/" + itoa(gid) + "/pg" + itoa(gid) + ".txt", "gutenberg"},
		{"https://www.gutenberg.org/ebooks/" + itoa(gid) + ".txt.utf-8", "gutenberg"},
	}
	var last error
	for _, u := range urls {
		raw, err := catBytes(u[0])
		if err != nil {
			last = err
			continue
		}
		if catLooksBook(raw) {
			return raw, u[1], nil
		}
	}
	if last != nil {
		return nil, "", last
	}
	return nil, "", herr(503, "book sources unavailable")
}

func s9CatSearch(c *ctx) (any, error) {
	q := strings.TrimSpace(c.q("q"))
	if q == "" {
		return nil, herr(422, "q required")
	}
	params := url.Values{"search": {q}}
	if lang := c.qs("languages", "en"); lang != "" {
		params.Set("languages", lang)
	}
	if page := c.qi("page", 1); page > 1 {
		params.Set("page", itoa(page))
	}
	data, err := catJSON(gutendex + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	return catPack(data, q, ""), nil
}

func s9CatPopular(c *ctx) (any, error) {
	params := url.Values{"sort": {"popular"}}
	if lang := c.qs("languages", "en"); lang != "" {
		params.Set("languages", lang)
	}
	if page := c.qi("page", 1); page > 1 {
		params.Set("page", itoa(page))
	}
	data, err := catJSON(gutendex + "?" + params.Encode())
	if err != nil {
		return nil, err
	}
	return catPack(data, "popular", ""), nil
}

func catByIDs(ids []int, lang, cefr string) []M {
	out := make([]M, len(ids))
	var wg sync.WaitGroup
	for i, gid := range ids {
		wg.Add(1)
		go func(i, gid int) {
			defer wg.Done()
			item, err := catJSON(gutendex + itoa(gid))
			if err != nil {
				return
			}
			b := catNorm(item, cefr)
			if b == nil {
				return
			}
			if lang != "" {
				ok := false
				for _, x := range b["languages"].([]string) {
					if x == lang {
						ok = true
					}
				}
				if langs, _ := b["languages"].([]string); len(langs) > 0 && !ok {
					return
				}
			}
			out[i] = b
		}(i, gid)
	}
	wg.Wait()
	var res []M
	for _, b := range out {
		if b != nil {
			res = append(res, b)
		}
	}
	if res == nil {
		res = []M{}
	}
	return res
}

func s9CatCEFR(c *ctx) (any, error) {
	lv := strings.ToUpper(strings.TrimSpace(c.q("level")))
	if _, ok := cefrIDs[lv]; !ok {
		return nil, herr(400, "unknown CEFR level: "+c.q("level"))
	}
	page := max(1, c.qi("page", 1))
	lang := strings.ToLower(strings.TrimSpace(c.qs("languages", "en")))
	query := "cefr " + lv
	ids := []int{}
	if lang == "" || lang == "en" {
		ids = cefrIDs[lv]
	}
	idPages := 0
	if len(ids) > 0 {
		idPages = max(1, (len(ids)+15)/16)
	}
	if len(ids) > 0 && page <= idPages {
		chunk := ids[(page-1)*16:]
		if len(chunk) > 16 {
			chunk = chunk[:16]
		}
		results := catByIDs(chunk, lang, lv)
		if len(results) > 0 {
			return M{"results": results, "count": len(ids), "query": query, "next": page < idPages || cefrTopics[lv] != ""}, nil
		}
	}
	topicPage := page
	if len(ids) > 0 {
		topicPage = page - idPages
		if topicPage < 1 {
			topicPage = page
		}
	}
	params := url.Values{"topic": {orEmpty(cefrTopics[lv], "fiction")}, "sort": {"popular"}}
	if lang != "" {
		params.Set("languages", lang)
	}
	if topicPage > 1 {
		params.Set("page", itoa(topicPage))
	}
	data, err := catJSON(gutendex + "?" + params.Encode())
	if err != nil {
		return M{"results": []M{}, "count": 0, "query": query, "next": false}, nil
	}
	packed := catPack(data, query, lv)
	packed["count"] = integer(packed["count"]) + len(ids)
	return packed, nil
}

func s9CatImport(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	gid := integer(b["gutenberg_id"])
	if gid < 1 {
		return nil, herr(422, "gutenberg_id")
	}
	raw, source, err := catDownload(gid)
	if err != nil {
		return nil, err
	}
	text := catStrip(catDecode(raw)) + "\n"
	if len(text) < 200 {
		return nil, herr(400, "downloaded text too short")
	}
	if len(text) > 500_000 {
		text = text[:500_000]
	}
	title := orEmpty(b["title"], "Gutenberg "+itoa(gid))
	doc, err := c.a.DB.ImportMono(c, title, orEmpty(b["lang"], "en"), "gutenberg:"+source, text, p.ID)
	if err != nil {
		return nil, err
	}
	return M{"text_id": doc.ID, "title": doc.Title, "chars": len(text)}, nil
}

func catFindTR(book M, langB string) M {
	title := strings.ToLower(str(book["title"]))
	first := strings.Split(title, " ")[0]
	q := url.Values{"search": {str(book["title"])}, "languages": {langB}}
	data, err := catJSON(gutendex + "?" + q.Encode())
	if err != nil {
		return nil
	}
	packed := catPack(data, "", "")
	for _, r := range packed["results"].([]M) {
		if strings.Contains(strings.ToLower(str(r["title"])), first) && str(r["text_url"]) != "" {
			return r
		}
	}
	return nil
}

func catAttach(book, tr M, langB string) M {
	if book == nil || tr == nil {
		return nil
	}
	return M{
		"id": book["id"], "title": book["title"], "authors": book["authors"], "languages": book["languages"],
		"text_url": book["text_url"], "cover_url": book["cover_url"], "has_cover": book["has_cover"],
		"gutenberg_id": book["id"], "gutenberg_id_tr": tr["id"], "title_tr": tr["title"], "lang_b": langB,
		"bilingual": true, "source": "gutenberg",
	}
}

func s9CatBilingual(c *ctx) (any, error) {
	la := strings.ToLower(orEmpty(c.q("lang_a"), "en"))
	lb := strings.ToLower(orEmpty(c.q("lang_b"), "de"))
	page := max(1, c.qi("page", 1))
	mode := orEmpty(c.q("mode"), "browse")
	if la == lb {
		return M{"count": 0, "next": false, "results": []M{}, "query": la + "→" + lb, "bilingual": true, "source": "gutenberg"}, nil
	}
	var results []M
	if mode == "browse" && page == 1 {
		for _, s := range biSeed {
			if str(s[0]) != la || str(s[2]) != lb {
				continue
			}
			a, err1 := catJSON(gutendex + itoa(s[1].(int)))
			b, err2 := catJSON(gutendex + itoa(s[3].(int)))
			if err1 != nil || err2 != nil {
				continue
			}
			if rec := catAttach(catNorm(a, ""), catNorm(b, ""), lb); rec != nil {
				results = append(results, rec)
			}
		}
		if results == nil {
			results = []M{}
		}
		return M{"count": len(results), "next": true, "results": results, "query": "свободные · 2 языка (" + strings.ToUpper(la) + "→" + strings.ToUpper(lb) + ")", "bilingual": true, "source": "gutenberg"}, nil
	}
	params := url.Values{"languages": {la}, "sort": {"popular"}}
	if mode == "search" {
		parts := strings.TrimSpace(c.q("author") + " " + c.q("title"))
		if parts != "" {
			params = url.Values{"search": {parts}, "languages": {la}}
		}
	}
	if mode == "cefr" {
		lv := strings.ToUpper(orEmpty(c.q("level"), "A1"))
		params = url.Values{"topic": {orEmpty(cefrTopics[lv], "fiction")}, "sort": {"popular"}, "languages": {la}}
	}
	if page > 1 {
		params.Set("page", itoa(page))
	}
	data, err := catJSON(gutendex + "?" + params.Encode())
	if err != nil {
		return nil, herr(503, "bilingual catalog unavailable")
	}
	packed := catPack(data, "", "")
	for _, book := range packed["results"].([]M) {
		if tr := catFindTR(book, lb); tr != nil {
			if rec := catAttach(book, tr, lb); rec != nil {
				results = append(results, rec)
			}
		}
	}
	if results == nil {
		results = []M{}
	}
	return M{"count": packed["count"], "next": packed["next"], "results": results, "query": packed["query"], "bilingual": true, "source": "gutenberg"}, nil
}

func s9CatBiImport(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	ida, idb := integer(b["gutenberg_id"]), integer(b["gutenberg_id_tr"])
	book, err := catJSON(gutendex + itoa(ida))
	if err != nil {
		return nil, herr(404, "book or translation not found")
	}
	tr, err := catJSON(gutendex + itoa(idb))
	if err != nil {
		return nil, herr(404, "book or translation not found")
	}
	ba, bb := catNorm(book, ""), catNorm(tr, "")
	if ba == nil || bb == nil || str(ba["text_url"]) == "" || str(bb["text_url"]) == "" {
		return nil, herr(404, "text_url missing")
	}
	rawA, err := catBytes(str(ba["text_url"]))
	if err != nil {
		return nil, herr(400, "download failed")
	}
	rawB, err := catBytes(str(bb["text_url"]))
	if err != nil {
		return nil, herr(400, "download failed")
	}
	textA, textB := catStrip(catDecode(rawA))+"\n", catStrip(catDecode(rawB))+"\n"
	if len(textA) < 200 || len(textB) < 200 {
		return nil, herr(400, "downloaded text too short")
	}
	if len(textA) > 400_000 {
		textA = textA[:400_000]
	}
	if len(textB) > 400_000 {
		textB = textB[:400_000]
	}
	la := orEmpty(b["lang_a"], "en")
	if langs, ok := ba["languages"].([]string); ok && len(langs) > 0 {
		la = langs[0]
	}
	lb := orEmpty(b["lang_b"], "de")
	title := orEmpty(b["title"], str(ba["title"]))
	doc, err := c.a.DB.ImportBilingual(c, title, la, lb, "gutenberg_bilingual", textA, textB, p.ID)
	if err != nil {
		return nil, err
	}
	return M{"text_id": doc.ID, "title": doc.Title, "chars": len(textA), "source": "gutenberg_bilingual", "gutenberg_id": ida, "gutenberg_id_tr": idb}, nil
}

func catLang(code string) string {
	c := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "_", "-"))
	if c == "ua" || c == "ukr" {
		return "uk"
	}
	return c
}

func s9CatBilinguis(c *ctx) (any, error) {
	la, lb := catLang(orEmpty(c.q("lang_a"), "en")), catLang(orEmpty(c.q("lang_b"), "ru"))
	if la == lb {
		return M{"count": 0, "results": []M{}, "query": "bilinguis · " + strings.ToUpper(la) + "→" + strings.ToUpper(lb), "bilingual": true, "source": "bilinguis"}, nil
	}
	var results []M
	for _, book := range bilinguisBooks {
		ok := false
		for _, p := range book["pairs"].([][2]string) {
			if p[0] == la && p[1] == lb {
				ok = true
			}
		}
		if !ok {
			continue
		}
		results = append(results, M{
			"id": "bilinguis:" + str(book["slug"]) + ":" + la + ":" + lb, "slug": book["slug"], "title": book["title"],
			"author": book["author"], "lang_a": la, "lang_b": lb, "source": "bilinguis",
			"page_url": "http://bilinguis.com/book/" + str(book["slug"]) + "/" + la + "/" + lb + "/", "bilingual": true,
		})
	}
	if results == nil {
		results = []M{}
	}
	return M{"count": len(results), "results": results, "query": "bilinguis · " + strings.ToUpper(la) + "→" + strings.ToUpper(lb), "bilingual": true, "source": "bilinguis"}, nil
}

func s9CatBilinguisImport(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	slug := strings.TrimSpace(str(b["slug"]))
	la, lb := catLang(orEmpty(b["lang_a"], "en")), catLang(orEmpty(b["lang_b"], "ru"))
	if slug == "" || la == lb {
		return nil, herr(400, "bad bilinguis pair")
	}
	index := "http://bilinguis.com/book/" + url.PathEscape(slug) + "/" + la + "/" + lb + "/"
	html, err := catBytes(index)
	if err != nil {
		return nil, herr(400, err.Error())
	}
	re := regexp.MustCompile(`href="([^"]+/` + regexp.QuoteMeta(slug) + `/[^"]+)"`)
	var chapters []string
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(html), -1) {
		u := m[1]
		if !strings.HasPrefix(u, "http") {
			u = "http://bilinguis.com" + u
		}
		if !seen[u] {
			seen[u] = true
			chapters = append(chapters, u)
		}
	}
	if len(chapters) == 0 {
		chapters = []string{index}
	}
	var partsA, partsB []string
	langReA := regexp.MustCompile(`(?is)<div[^>]*class="[^"]*` + regexp.QuoteMeta(la) + `[^"]*"[^>]*>(.*?)</div>`)
	langReB := regexp.MustCompile(`(?is)<div[^>]*class="[^"]*` + regexp.QuoteMeta(lb) + `[^"]*"[^>]*>(.*?)</div>`)
	strip := regexp.MustCompile(`<[^>]+>`)
	for i, ch := range chapters {
		if i > 40 {
			break
		}
		raw, err := catBytes(ch)
		if err != nil {
			continue
		}
		for _, m := range langReA.FindAllStringSubmatch(string(raw), -1) {
			if t := collapseSpace(strip.ReplaceAllString(m[1], " ")); t != "" {
				partsA = append(partsA, t)
			}
		}
		for _, m := range langReB.FindAllStringSubmatch(string(raw), -1) {
			if t := collapseSpace(strip.ReplaceAllString(m[1], " ")); t != "" {
				partsB = append(partsB, t)
			}
		}
	}
	textA, textB := strings.Join(partsA, "\n\n")+"\n", strings.Join(partsB, "\n\n")+"\n"
	if len(textA) < 200 || len(textB) < 200 {
		return nil, herr(400, "downloaded text too short")
	}
	title := orEmpty(b["title"], slug)
	doc, err := c.a.DB.ImportBilingual(c, title, la, lb, "bilinguis", textA, textB, p.ID)
	if err != nil {
		return nil, err
	}
	return M{"text_id": doc.ID, "title": doc.Title, "chars": len(textA), "source": "bilinguis", "slug": slug}, nil
}
