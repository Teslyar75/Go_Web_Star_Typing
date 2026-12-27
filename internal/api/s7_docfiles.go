package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/docfmt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/imaging"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/scheme"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

// Картинки и схемы документов. В тексте картинка — короткая метка ![подпись|ширина](st:ключ), данные —
// в pilot_doc_files. Запись не меняется: правка схемы создаёт новую, поэтому каждая версия документа
// показывает свою картинку. Прежние документы с <img src="data:…"> читаем как есть.

const (
	docsImageMax   = 12_000_000
	docsFilesTotal = 100 << 20
	docsShown      = 560 // ширина новой картинки в тексте
)

var (
	docsToken  = regexp.MustCompile(`!\[([^\]\n]*?)(?:\|(\d{1,4}))?\]\(st:([0-9a-f]{16})\)`)
	docsLegacy = regexp.MustCompile(`<img src="data:image/(?:png|jpe?g|gif|webp);base64,([A-Za-z0-9+/=]+)"(?: width="(\d{1,4})")?[^<>]*>|!\[[^\]\n]*\]\(data:image/(?:png|jpe?g|gif|webp);base64,([A-Za-z0-9+/=]+)\)`)
	docsNameRx = regexp.MustCompile(`[\[\]|\n]`)
	docsDraw   sync.Mutex // рисуем по одной: большая схема занимает десятки мегабайт
	// файл открывается только как картинка: ни скриптов, ни подмены типа
	docsSafe = map[string]string{"X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox"}
)

func init() {
	on("GET", "/api/docs/scheme/templates", s7SchemeTemplates)
	on("POST", "/api/docs/scheme/from-steps", s7SchemeFromSteps)
	on("POST", "/api/docs/scheme", s7SchemeDoc)
	on("POST", "/api/docs/{doc_id}/schemes", s7SchemeAdd)
	on("GET", "/api/docs/{doc_id}/schemes/{key}", s7SchemeGet)
	on("POST", "/api/docs/{doc_id}/files", s7DocsFileAdd)
	on("GET", "/api/docs/{doc_id}/files/{key}", s7DocsFileGet)
	on("GET", "/api/docs/{doc_id}/versions/{version_id}", s7DocsVersion)
}

// docsVisible — текст без картинок: для счёта слов, начала текста и поиска.
func docsVisible(body string) string {
	return docsLegacy.ReplaceAllString(docsToken.ReplaceAllString(body, " "), " ")
}

func docsMark(key string, width int, name string) string {
	name = cut(strings.TrimSpace(docsNameRx.ReplaceAllString(name, " ")), 60)
	if width > 0 {
		name += "|" + itoa(width)
	}
	return "![" + name + "](st:" + key + ")"
}

func docsKeys(body string) map[string]bool {
	out := map[string]bool{}
	for _, m := range docsToken.FindAllStringSubmatch(body, -1) {
		out[m[3]] = true
	}
	return out
}

func docsAdded(key string, width int) M {
	return M{"key": key, "width": width, "token": docsMark(key, min(width, docsShown), "")}
}

func (c *ctx) docsNew(title, body, kind string) (M, error) {
	now := nowStamp()
	id, err := c.insert(`INSERT INTO pilot_docs(pilot_id, title, body, rev, kind, created_at, updated_at) VALUES(?,?,?,1,?,?,?)`, c.pid(), title, body, kind, now, now)
	if err != nil {
		return nil, err
	}
	return c.row(`SELECT * FROM pilot_docs WHERE id=?`, id)
}

// docsDrop убирает недоделанный документ и возвращает причину.
func (c *ctx) docsDrop(doc M, why error) error {
	return errors.Join(why, c.exec(`DELETE FROM pilot_doc_files WHERE doc_id=?`, doc["id"]), c.exec(`DELETE FROM pilot_docs WHERE id=?`, doc["id"]))
}

func (c *ctx) docsRoom(size int) error {
	used, err := c.count(`SELECT COALESCE(SUM(size),0) FROM pilot_doc_files WHERE pilot_id=?`, c.pid())
	if err == nil && used+size > docsFilesTotal {
		return herr(413, "docs_files_full")
	}
	return err
}

func (c *ctx) docsPut(doc M, mime string, data []byte, src, words string) (string, error) {
	size := len(data) + len(src)
	if err := c.docsRoom(size); err != nil {
		return "", err
	}
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	if data == nil {
		data = []byte{}
	}
	key := hex.EncodeToString(raw)
	return key, c.exec(`INSERT INTO pilot_doc_files(doc_id, pilot_id, key, mime, data, scheme, words, size, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		doc["id"], c.pid(), key, mime, data, src, words, size, nowStamp())
}

func docsPicture(raw []byte) ([]byte, string, int, error) {
	if len(raw) > docsImageMax {
		return nil, "", 0, herr(413, "image_big")
	}
	data, mime, w, _, err := imaging.Clean(raw, 2400)
	if errors.Is(err, imaging.ErrBig) {
		return nil, "", 0, herr(413, "image_big")
	}
	if err != nil {
		return nil, "", 0, herr(415, "image_bad")
	}
	return data, mime, w, nil
}

func (c *ctx) docsAddImage(doc M, raw []byte) (string, int, error) {
	data, mime, w, err := docsPicture(raw)
	if err != nil {
		return "", 0, err
	}
	key, err := c.docsPut(doc, mime, data, "", "")
	return key, w, err
}

func (c *ctx) docsAddScheme(doc M, s *scheme.Scheme) (string, int, error) {
	key, err := c.docsPut(doc, "image/png", nil, s.JSON(), cut(s.Words(), 20_000))
	return key, s.Width(), err
}

func docsScheme(v any) (*scheme.Scheme, error) {
	s, err := scheme.CleanValue(v)
	if err != nil {
		return nil, herr(422, "scheme_bad")
	}
	return s, nil
}

// docsReplaceScheme — новая запись вместо прежней (прежняя остаётся версиям); возвращает текст с новой меткой.
func (c *ctx) docsReplaceScheme(doc M, body, key string, v any) (string, error) {
	old, err := c.docsFind(doc, key)
	if err != nil {
		return "", err
	}
	if str(old["scheme"]) == "" {
		return "", herr(404, "file not found")
	}
	s, err := docsScheme(v)
	if err != nil {
		return "", err
	}
	if s.JSON() == str(old["scheme"]) {
		return body, nil // ничего не изменилось
	}
	was, err := scheme.Clean([]byte(str(old["scheme"])))
	if err != nil {
		return "", err
	}
	next, width, err := c.docsAddScheme(doc, s)
	if err != nil {
		return "", err
	}
	return docsSwap(docsToken, body, func(m []string) string {
		if m[3] != key {
			return m[0]
		}
		shown, _ := strconv.Atoi(m[2])
		if shown == 0 || shown == min(was.Width(), docsShown) { // ширину, которую пилот не менял, ведём за рисунком
			shown = min(width, docsShown)
		}
		return docsMark(next, shown, m[1])
	}), nil
}

func docsSwap(rx *regexp.Regexp, s string, f func(m []string) string) string {
	var b strings.Builder
	pos := 0
	for _, at := range rx.FindAllStringSubmatchIndex(s, -1) {
		m := make([]string, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = s[at[2*i]:at[2*i+1]]
			}
		}
		b.WriteString(s[pos:at[0]])
		b.WriteString(f(m))
		pos = at[1]
	}
	return b.String() + s[pos:]
}

func (c *ctx) docsFind(doc M, key string) (M, error) {
	row, err := c.row(`SELECT id, key, mime, scheme FROM pilot_doc_files WHERE doc_id=? AND pilot_id=? AND key=?`, doc["id"], c.pid(), key)
	if err == nil && row == nil {
		err = herr(404, "file not found")
	}
	return row, err
}

// docsDrawn — картинка для показа; схему рисуем из источника.
func (c *ctx) docsDrawn(row M) ([]byte, string, error) {
	src := str(row["scheme"])
	if src == "" {
		raw, err := c.blob(`SELECT data FROM pilot_doc_files WHERE id=?`, row["id"])
		return raw, str(row["mime"]), err
	}
	s, err := scheme.Clean([]byte(src))
	if err != nil {
		return nil, "", err
	}
	docsDraw.Lock()
	defer docsDraw.Unlock()
	raw, _, _, err := s.PNG()
	return raw, "image/png", err
}

// docsAdopt: метку скопировали из другого своего документа — копируем и файл, чужие не трогаем.
func (c *ctx) docsAdopt(doc M, body string) error {
	for key := range docsKeys(body) {
		src, err := c.row(`SELECT id, size FROM pilot_doc_files WHERE pilot_id=? AND key=?
			AND NOT EXISTS(SELECT 1 FROM pilot_doc_files WHERE doc_id=? AND key=?) LIMIT 1`, c.pid(), key, doc["id"], key)
		if err != nil {
			return err
		}
		if src == nil {
			continue
		}
		if err := c.docsRoom(integer(src["size"])); err != nil {
			return err
		}
		if err := c.exec(`INSERT INTO pilot_doc_files(doc_id, pilot_id, key, mime, data, scheme, words, size, created_at)
			SELECT ?, pilot_id, key, mime, data, scheme, words, size, ? FROM pilot_doc_files WHERE id=?`, doc["id"], nowStamp(), src["id"]); err != nil {
			return err
		}
	}
	return nil
}

// docsSchemeKeys — какие метки текста — схемы: клиент предлагает править только их.
func (c *ctx) docsSchemeKeys(doc M) []string {
	keys, out := docsKeys(str(doc["body"])), []string{}
	if len(keys) == 0 {
		return out
	}
	all, err := c.strs(`SELECT key FROM pilot_doc_files WHERE doc_id=? AND scheme<>'' ORDER BY key`, doc["id"])
	if err != nil {
		return out
	}
	for _, k := range all {
		if keys[k] {
			out = append(out, k)
		}
	}
	return out
}

// docsSchemeWords — надписи схем документа, чтобы искать и по ним.
func (c *ctx) docsSchemeWords() (func(doc M) string, error) {
	rows, err := c.rows(`SELECT doc_id, key, words FROM pilot_doc_files WHERE pilot_id=? AND words<>''`, c.pid())
	return func(doc M) string {
		keys, out := docsKeys(str(doc["body"])), ""
		for _, r := range rows {
			if integer(r["doc_id"]) == integer(doc["id"]) && keys[str(r["key"])] {
				out += " " + str(r["words"])
			}
		}
		return out
	}, err
}

// docsSweep убирает файлы, которых нет ни в тексте, ни в версиях. Свежие ждут: их ещё могут вернуть отменой.
func (c *ctx) docsSweep(doc M) error {
	files, err := c.rows(`SELECT id, key, scheme<>'' AS drawn, created_at FROM pilot_doc_files WHERE doc_id=?`, doc["id"])
	if err != nil || len(files) == 0 {
		return err
	}
	bodies, err := c.strs(`SELECT body FROM pilot_doc_versions WHERE doc_id=?`, doc["id"])
	if err != nil {
		return err
	}
	used := docsKeys(strings.Join(append(bodies, str(doc["body"])), "\n"))
	for _, f := range files {
		wait := 24 * time.Hour
		if integer(f["drawn"]) != 0 {
			wait = time.Hour
		}
		if !used[str(f["key"])] && time.Since(store.ParseStamp(str(f["created_at"]))) > wait {
			if err := c.exec(`DELETE FROM pilot_doc_files WHERE id=?`, f["id"]); err != nil {
				return err
			}
		}
	}
	return nil
}

// docsContent — текст с метками → содержимое файла.
func (c *ctx) docsContent(doc M) (docfmt.Content, error) {
	body := str(doc["body"])
	out := docfmt.Content{Images: map[string][]byte{}, Schemes: map[string]*scheme.Scheme{}}
	type mark struct {
		at    []int
		token bool
	}
	var marks []mark
	for _, at := range docsToken.FindAllStringSubmatchIndex(body, -1) {
		marks = append(marks, mark{at, true})
	}
	for _, at := range docsLegacy.FindAllStringSubmatchIndex(body, -1) {
		marks = append(marks, mark{at, false})
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].at[0] < marks[j].at[0] })
	pos := 0
	for _, m := range marks {
		if m.at[0] < pos {
			continue
		}
		get := func(i int) string {
			if m.at[2*i] < 0 {
				return ""
			}
			return body[m.at[2*i]:m.at[2*i+1]]
		}
		var raw []byte
		var mime string
		var src *scheme.Scheme
		width, _ := strconv.Atoi(get(2))
		if m.token {
			row, err := c.docsFind(doc, get(3))
			if err != nil {
				var he *httpErr
				if errors.As(err, &he) {
					continue
				}
				return out, err
			}
			if raw, mime, err = c.docsDrawn(row); err != nil {
				return out, err
			}
			if s := str(row["scheme"]); s != "" {
				if src, err = scheme.Clean([]byte(s)); err != nil {
					return out, err
				}
			}
		} else {
			data, err := base64.StdEncoding.DecodeString(get(1) + get(3))
			if err != nil {
				continue
			}
			if raw, mime, _, err = docsPicture(data); err != nil {
				continue
			}
		}
		name := "images/" + itoa(len(out.Images)+1) + ".png"
		if mime == "image/jpeg" {
			name = strings.TrimSuffix(name, "png") + "jpg"
		}
		out.Images[name] = raw
		if src != nil {
			out.Schemes[name] = src
		}
		if m.at[0] > pos {
			out.Segments = append(out.Segments, docfmt.Segment{Text: body[pos:m.at[0]]})
		}
		out.Segments = append(out.Segments, docfmt.Segment{Image: name, Width: width})
		pos = m.at[1]
	}
	if pos < len(body) {
		out.Segments = append(out.Segments, docfmt.Segment{Text: body[pos:]})
	}
	return out, nil
}

func docsFull(err error) bool {
	var he *httpErr
	return !errors.As(err, &he) || he.detail == "docs_files_full"
}

// docsFromContent — содержимое файла в документ пилота: картинки и схемы в таблицу, в текст — метки.
func (c *ctx) docsFromContent(doc M, in docfmt.Content) (string, error) {
	var b strings.Builder
	for _, s := range in.Segments {
		if s.Image == "" {
			b.WriteString(s.Text)
			continue
		}
		var key string
		var w int
		var err error
		if d := in.Schemes[s.Image]; d != nil {
			key, w, err = c.docsAddScheme(doc, d)
		} else if raw := in.Images[s.Image]; raw != nil {
			key, w, err = c.docsAddImage(doc, raw)
		} else {
			continue
		}
		if err != nil {
			if docsFull(err) {
				return "", err
			}
			continue // битая картинка не мешает открыть остальное
		}
		if s.Width > 0 {
			w = s.Width
		} else {
			w = min(w, docsShown)
		}
		b.WriteString(docsMark(key, w, ""))
	}
	return docsSwap(docsLegacy, b.String(), func(m []string) string {
		raw, err := base64.StdEncoding.DecodeString(m[1] + m[3])
		if err != nil {
			return m[0]
		}
		key, w, err := c.docsAddImage(doc, raw)
		if err != nil {
			return m[0]
		}
		w = min(w, docsShown)
		if shown, _ := strconv.Atoi(m[2]); shown > 0 {
			w = shown
		}
		return docsMark(key, w, "")
	}), nil
}

func s7SchemeTemplates(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	items := []M{}
	for _, t := range scheme.Templates() {
		items = append(items, M{"id": t.ID, "kind": t.Kind, "label": t.Title, "data": t.Data})
	}
	blocks := M{}
	for _, b := range scheme.NewBlocks() {
		blocks[b.Type] = b
	}
	return M{"items": items, "blocks": blocks}, nil
}

func s7SchemeFromSteps(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	text := str(b["text"])
	if len([]rune(text)) > 200_000 {
		return nil, herr(422, "text too long")
	}
	s, err := scheme.FromText(text)
	if err != nil {
		return nil, herr(422, "scheme_bad")
	}
	return M{"data": s}, nil
}

func s7SchemeDoc(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	s, err := docsScheme(b["data"])
	if err != nil {
		return nil, err
	}
	doc, err := c.docsNew(cut(strings.TrimSpace(str(b["title"])), docsTitleMax), "", s.Kind)
	if err != nil {
		return nil, err
	}
	key, w, err := c.docsAddScheme(doc, s)
	if err == nil {
		doc["body"] = docsMark(key, min(w, docsShown), "")
		err = c.exec(`UPDATE pilot_docs SET body=? WHERE id=?`, doc["body"], doc["id"])
	}
	if err != nil {
		return nil, c.docsDrop(doc, err)
	}
	return c.docsOut(doc), nil
}

func s7SchemeAdd(c *ctx) (any, error) {
	doc, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	s, err := docsScheme(b["data"])
	if err != nil {
		return nil, err
	}
	key, w, err := c.docsAddScheme(doc, s)
	if err != nil {
		return nil, err
	}
	return docsAdded(key, w), nil
}

func s7SchemeGet(c *ctx) (any, error) {
	doc, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	row, err := c.docsFind(doc, c.param("key"))
	if err != nil {
		return nil, err
	}
	src := str(row["scheme"])
	if src == "" {
		return nil, herr(404, "file not found")
	}
	s, err := scheme.Clean([]byte(src))
	if err != nil {
		return nil, err
	}
	hdr := map[string]string{}
	for k, v := range docsSafe {
		hdr[k] = v
	}
	kind := c.qs("fmt", "json")
	var raw []byte
	mime := "application/json"
	switch {
	case kind == "json":
		writeBytes(c, 200, mime, []byte(src), hdr)
		return handled, nil
	case kind == "png":
		raw, mime, err = c.docsDrawn(row)
	case kind == "svg":
		raw, mime = []byte(s.SVG()), "image/svg+xml"
	case kind == "zip" && s.Kind == "site":
		mime = "application/zip"
		raw, err = s.Site()
	default:
		return nil, herr(400, "unknown fmt")
	}
	if err != nil {
		return nil, err
	}
	hdr["Content-Disposition"] = "attachment; filename*=UTF-8''" + url.PathEscape(docsSafeName(str(doc["title"]), kind))
	writeBytes(c, 200, mime, raw, hdr)
	return handled, nil
}

func s7DocsFileAdd(c *ctx) (any, error) {
	doc, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	form, err := readForm(c, docsImageMax)
	if err != nil {
		return nil, err
	}
	if len(form.files["file"]) == 0 {
		return nil, herr(422, "file required")
	}
	key, w, err := c.docsAddImage(doc, form.files["file"][0].data)
	if err != nil {
		return nil, err
	}
	return docsAdded(key, w), nil
}

func s7DocsFileGet(c *ctx) (any, error) {
	doc, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	row, err := c.docsFind(doc, c.param("key"))
	if err != nil {
		return nil, err
	}
	raw, mime, err := c.docsDrawn(row)
	if err != nil {
		return nil, err
	}
	hdr := map[string]string{"Cache-Control": "private, max-age=31536000, immutable"}
	for k, v := range docsSafe {
		hdr[k] = v
	}
	writeBytes(c, 200, mime, raw, hdr)
	return handled, nil
}

// s7DocsVersion — посмотреть прежнее состояние, ничего не меняя.
func s7DocsVersion(c *ctx) (any, error) {
	doc, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	id, err := c.paramInt("version_id")
	if err != nil {
		return nil, err
	}
	v, err := c.row(`SELECT * FROM pilot_doc_versions WHERE id=? AND doc_id=? AND pilot_id=?`, id, doc["id"], c.pid())
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, herr(404, "version not found")
	}
	return M{"id": v["id"], "rev": v["rev"], "title": v["title"], "body": v["body"], "created_at": isoTime(v["created_at"])}, nil
}
