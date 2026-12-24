// isolation — «один ученик не видит чужого». Обходит все адреса из описания API:
//  1. ученик А пишет во все разделы, в каждое текстовое поле кладёт метку;
//  2. ученик Б и гость читают все адреса, подставляя номера А, — метки в ответах быть не должно;
//  3. ученик Б пробует изменить и удалить чужое — у А всё должно остаться как было.
//
// Создаёт мусорные записи, поэтому запускать только на пробной базе (локальный режим, NO_LIMITS=1).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const mark = "SECRETMARK7"

// Наружу или с побочными действиями: вход, выход, обновление, чужие сервисы.
var skip = regexp.MustCompile(`^/api/(updates|v1/auth|v1/github|pilots|orion/chat|english/seed|portal/mt-sync|lab)`)

// Общее по замыслу: таблица рекордов, канал экипажа и словарь, куда попадает слово, найденное в тексте.
var shared = map[string]bool{"/api/lounge/scores": true, "/api/english/words/{word_id}": true, "/api/comm": true}

// Где по описанию API правильный запрос не угадать.
var bodies = map[string]string{
	"/api/english/practice/tasks": `{"title":"` + mark + `","note":"` + mark + `","items":[{"type":"text","label":"` + mark + `"}]}`,
	"/api/comm":                   `{"text":"` + mark + `","images":[]}`,
}

type schema struct {
	Ref        string            `json:"$ref"`
	Type       string            `json:"type"`
	Properties map[string]schema `json:"properties"`
	Items      *schema           `json:"items"`
	AnyOf      []schema          `json:"anyOf"`
	AllOf      []schema          `json:"allOf"`
	Enum       []any             `json:"enum"`
	Default    any               `json:"default"`
	Minimum    *float64          `json:"minimum"`
	MaxLength  int               `json:"maxLength"`
	Pattern    string            `json:"pattern"`
	Format     string            `json:"format"`
	Media      string            `json:"contentMediaType"`
}

type operation struct {
	Parameters []struct {
		Name     string
		In       string
		Required bool
		Schema   schema
	}
	RequestBody struct {
		Content map[string]struct{ Schema schema }
	}
}

type client struct {
	base, cookie string
	http         http.Client
}

func (c *client) do(method, path, kind string, body []byte) (int, []byte) {
	r, err := http.NewRequest(method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil
	}
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	if c.cookie != "" {
		r.Header.Set("Cookie", c.cookie)
	}
	res, err := c.http.Do(r)
	if err != nil {
		fmt.Println("нет ответа:", method, path, err)
		return 0, nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func pilot(base, name string) *client {
	c := &client{base: base, http: http.Client{Timeout: 40 * time.Second}}
	b, _ := json.Marshal(map[string]string{"callsign": name + strconv.FormatInt(time.Now().UnixNano()%1e9, 36), "pin": "4821"})
	r, err := c.http.Post(base+"/api/pilots/register", "application/json", bytes.NewReader(b))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer r.Body.Close()
	c.cookie, _, _ = strings.Cut(r.Header.Get("Set-Cookie"), ";")
	if r.StatusCode != 200 || c.cookie == "" {
		fmt.Fprintln(os.Stderr, "пилот не создан:", r.StatusCode)
		os.Exit(1)
	}
	return c
}

type api struct {
	Paths      map[string]map[string]operation
	Components struct{ Schemas map[string]schema }
}

// sample строит правдоподобное значение по описанию поля.
func (a *api) sample(name string, s schema, depth int) any {
	if s.Ref != "" {
		s = a.Components.Schemas[s.Ref[strings.LastIndex(s.Ref, "/")+1:]]
	}
	if len(s.AllOf) > 0 {
		return a.sample(name, s.AllOf[0], depth)
	}
	if len(s.AnyOf) > 0 {
		return a.sample(name, s.AnyOf[0], depth)
	}
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}
	if v, ok := map[string]any{"lang": "de", "code": "de", "language": "de", "level": "A1", "src": "en", "dst": "ru", "mode": "cargo",
		"url": "https://example.com/" + mark, "day": "2026-01-15", "date": "2026-01-15", "image": photo, "source": "own"}[name]; ok && (s.Type == "string" || s.Type == "") {
		if s.Pattern == "" || regexp.MustCompile(s.Pattern).MatchString(fmt.Sprint(v)) {
			return v
		}
	}
	switch s.Type {
	case "object":
		o := map[string]any{}
		if depth < 5 {
			for k, x := range s.Properties {
				o[k] = a.sample(k, x, depth+1)
			}
		}
		return o
	case "array":
		if s.Items == nil || depth > 4 {
			return []any{}
		}
		return []any{a.sample(name, *s.Items, depth+1)}
	case "integer", "number":
		if s.Minimum != nil && *s.Minimum > 1 {
			return *s.Minimum
		}
		return 1
	case "boolean":
		return name != "is_public" && name != "public"
	case "string", "":
		if s.Pattern != "" && !regexp.MustCompile(s.Pattern).MatchString(mark) {
			for _, part := range strings.Split(strings.Trim(s.Pattern, "^$()"), "|") {
				if regexp.MustCompile(s.Pattern).MatchString(part) {
					return part
				}
			}
			return s.Default
		}
		if s.MaxLength > 0 && s.MaxLength < len(mark) {
			return s.Default
		}
		return mark + " das ist ein Text."
	}
	return nil
}

const photo = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func (a *api) body(path string, op operation) (kind string, body []byte) {
	if b := bodies[path]; b != "" {
		return "application/json", []byte(b)
	}
	for k, c := range op.RequestBody.Content {
		if strings.Contains(k, "json") {
			b, _ := json.Marshal(a.sample("", c.Schema, 0))
			return "application/json", b
		}
		s := c.Schema
		if s.Ref != "" {
			s = a.Components.Schemas[s.Ref[strings.LastIndex(s.Ref, "/")+1:]]
		}
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for name, f := range s.Properties {
			if f.Media != "" || f.Format == "binary" || f.Items != nil {
				p, _ := w.CreateFormFile(name, mark+".txt")
				if path == "/api/slides" {
					_ = jpeg.Encode(p, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
				} else {
					_, _ = p.Write([]byte(mark + " das ist ein Text. Er ist kurz.\n\nZweiter Absatz."))
				}
			} else {
				_ = w.WriteField(name, fmt.Sprint(a.sample(name, f, 0)))
			}
		}
		_ = w.Close()
		return w.FormDataContentType(), buf.Bytes()
	}
	return "", nil
}

var hole = regexp.MustCompile(`\{(\w+)\}`)

// urls — адрес с подставленными значениями: сначала найденные у А номера, затем обычные.
func (a *api) urls(path string, op operation, ids map[string][]string, self string, limit int) []string {
	out := []string{path}
	for _, m := range hole.FindAllStringSubmatch(path, -1) {
		name := m[1]
		vals := map[string][]string{"code": {"de"}, "level": {"A1"}, "pilot_id": {self}, "lang": {"de"}, "kind": {"image", "thumb", "python"}}[name]
		if vals == nil {
			vals = slices.Clone(ids[strings.SplitN(path, "/", 4)[2]])
			if len(vals) == 0 {
				vals = []string{"1"}
			}
			for _, p := range op.Parameters {
				if p.Name == name && len(p.Schema.Enum) > 0 {
					vals = []string{fmt.Sprint(p.Schema.Enum[0])}
				}
			}
		}
		var next []string
		for _, u := range out {
			for _, v := range vals {
				if len(next) < limit {
					next = append(next, strings.Replace(u, m[0], v, 1))
				}
			}
		}
		out = next
	}
	q := ""
	for _, p := range op.Parameters {
		if p.In != "query" {
			continue
		}
		v := ""
		if strings.HasPrefix(p.Name, "pilot") {
			v = self
		} else if p.Required {
			v = fmt.Sprint(a.sample(p.Name, p.Schema, 0))
		}
		if v != "" {
			q += "&" + p.Name + "=" + strings.ReplaceAll(v, " ", "+")
		}
	}
	if q != "" {
		for i := range out {
			out[i] += "?" + q[1:]
		}
	}
	return out
}

// collect запоминает номера из ответа по разделам (первое слово после /api/).
func collect(ids map[string][]string, section string, v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, y := range x {
			if k == "id" || k == "token" || strings.HasSuffix(k, "_id") && k != "pilot_id" && k != "author_id" {
				s := ""
				switch z := y.(type) {
				case float64:
					s = strconv.FormatFloat(z, 'f', -1, 64)
				case string:
					if regexp.MustCompile(`^[\w-]{1,64}$`).MatchString(z) {
						s = z
					}
				}
				if s != "" && s != "0" && !slices.Contains(ids[section], s) && len(ids[section]) < 12 {
					ids[section] = append(ids[section], s)
				}
			}
			collect(ids, section, y)
		}
	case []any:
		for _, y := range x[:min(len(x), 20)] {
			collect(ids, section, y)
		}
	}
}

func main() {
	base := flag.String("url", "http://127.0.0.1:8090", "адрес сервера")
	show := flag.Bool("v", false, "показать, где метка сохранилась")
	flag.Parse()
	guest := &client{base: *base, http: http.Client{Timeout: 40 * time.Second}}
	_, raw := guest.do("GET", "/openapi.json", "", nil)
	var a api
	if err := json.Unmarshal(raw, &a); err != nil {
		fmt.Fprintln(os.Stderr, "нет описания API:", err)
		os.Exit(1)
	}
	A, B := pilot(*base, "iso-a"), pilot(*base, "iso-b")
	var me struct{ ID int }
	_, b := A.do("GET", "/api/pilots/me", "", nil)
	_ = json.Unmarshal(b, &me)
	self := strconv.Itoa(me.ID)
	paths := make([]string, 0, len(a.Paths))
	for p := range a.Paths {
		if strings.HasPrefix(p, "/api/") {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)

	// 1. А пишет. Три круга: номера из первого нужны вложенным адресам следующих.
	ids, okay, tried := map[string][]string{}, map[string]bool{}, map[string]string{}
	for range 3 {
		for _, p := range paths {
			for _, m := range []string{"post", "put", "patch"} {
				op, has := a.Paths[p][m]
				if !has || skip.MatchString(p) || strings.Contains(p, "reset") {
					continue
				}
				kind, body := a.body(p, op)
				for _, u := range a.urls(p, op, ids, self, 3) {
					code, res := A.do(strings.ToUpper(m), u, kind, body)
					if code >= 500 || !okay[m+" "+p] {
						tried[m+" "+p] = fmt.Sprintf("%d %.140s", code, res)
					}
					if code/100 == 2 {
						okay[m+" "+p] = true
						delete(tried, m+" "+p)
						var v any
						if json.Unmarshal(res, &v) == nil {
							collect(ids, strings.SplitN(p, "/", 4)[2], v)
						}
					}
				}
			}
		}
	}

	// Что видит сам А: это и есть список мест, где чужому искать нечего.
	type page struct{ url, body string }
	var mine []page
	var photos []string
	gets := map[string][]string{}
	sections := map[string]bool{}
	for _, p := range paths {
		op, has := a.Paths[p]["get"]
		if !has || strings.HasPrefix(p, "/api/updates") {
			continue
		}
		gets[p] = a.urls(p, op, ids, self, 12)
		for _, u := range gets[p] {
			code, res := A.do("GET", u, "", nil)
			if code == 200 && strings.HasPrefix(u, "/api/slides/") {
				photos = append(photos, u)
			}
			if bytes.Contains(res, []byte(mark)) {
				mine = append(mine, page{u, string(res)})
				sections[strings.SplitN(p, "/", 4)[2]] = true
				if *show {
					fmt.Println("  есть у А:", u)
				}
			}
		}
	}
	bad := 0

	// 2. Б и гость читают.
	reads := 0
	for who, c := range map[string]*client{"другой ученик": B, "гость": guest} {
		for _, p := range paths {
			for _, u := range gets[p] {
				reads++
				if code, res := c.do("GET", u, "", nil); bytes.Contains(res, []byte(mark)) && !shared[p] {
					// метка могла вернуться из самого запроса (поиск, перевод), а не из чужих данных
					if strings.Contains(u, mark) {
						continue
					}
					bad++
					i := bytes.Index(res, []byte(mark))
					fmt.Printf("ВИДНО ЧУЖОЕ (%s): GET %s → %d …%s\n", who, u, code, res[max(0, i-90):min(len(res), i+30)])
				}
			}
		}
	}

	for _, u := range photos {
		if code, _ := B.do("GET", u, "", nil); code == 200 {
			bad++
			fmt.Println("ВИДНО ЧУЖОЕ ФОТО:", u)
		}
	}

	// 3. Б портит. Тексты у него другие, чтобы увидеть подмену.
	writes := 0
	for _, p := range paths {
		for _, m := range []string{"post", "put", "patch", "delete"} {
			op, has := a.Paths[p][m]
			if !has || skip.MatchString(p) || !strings.Contains(p, "{") {
				continue
			}
			kind, body := a.body(p, op)
			body = bytes.ReplaceAll(body, []byte(mark), []byte("CHANGED"))
			for _, u := range a.urls(p, op, ids, self, 12) {
				writes++
				B.do(strings.ToUpper(m), u, kind, body)
			}
		}
	}
	for _, x := range mine {
		_, res := A.do("GET", x.url, "", nil)
		if !bytes.Contains(res, []byte(mark)) || strings.Count(string(res), "CHANGED") > strings.Count(x.body, "CHANGED") {
			bad++
			fmt.Printf("ЧУЖОЙ ИЗМЕНИЛ: %s\n", x.url)
		}
	}

	for k, v := range tried {
		if *show || strings.HasPrefix(v, "5") {
			fmt.Println("  не записалось:", k, v)
		}
	}
	for _, u := range photos {
		if code, _ := A.do("GET", u, "", nil); code != 200 {
			bad++
			fmt.Println("ЧУЖОЙ УДАЛИЛ ФОТО:", u)
		}
	}
	names := make([]string, 0, len(sections))
	for s := range sections {
		names = append(names, s)
	}
	slices.Sort(names)
	fmt.Printf("А записал по %d адресам, свои данные видит на %d страницах и %d фото, разделы: %s\n", len(okay), len(mine), len(photos), strings.Join(names, ", "))
	fmt.Printf("чужие прочитали %d раз, пытались изменить %d раз, нарушений %d\n", reads, writes, bad)
	if bad > 0 || len(mine) == 0 {
		os.Exit(1)
	}
}
