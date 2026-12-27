package api

import (
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/docfmt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

const (
	docsTitleMax    = 512
	docsBodyMax     = 1_500_000
	docsImportMax   = 24_000_000
	docsVersionKeep = 20
)

func init() {
	on("GET", "/api/docs/templates", s7DocsTemplates)
	on("GET", "/api/docs", s7DocsList)
	on("POST", "/api/docs", s7DocsCreate)
	on("POST", "/api/docs/import", s7DocsImport)
	on("GET", "/api/docs/{doc_id}", s7DocsGet)
	on("PUT", "/api/docs/{doc_id}", s7DocsSave)
	on("DELETE", "/api/docs/{doc_id}", s7DocsTrash)
	on("POST", "/api/docs/{doc_id}/restore-trash", s7DocsRestoreTrash)
	on("DELETE", "/api/docs/{doc_id}/purge", s7DocsPurge)
	on("GET", "/api/docs/{doc_id}/export", s7DocsExport)
	on("GET", "/api/docs/{doc_id}/versions", s7DocsVersions)
	on("POST", "/api/docs/{doc_id}/restore", s7DocsRestore)
}

func docsWords(body string) int { return len(strings.Fields(docsVisible(body))) }

func (c *ctx) docsOut(r M) M {
	return M{
		"kind": orEmpty(str(r["kind"]), "text"), "schemes": c.docsSchemeKeys(r),
		"id": r["id"], "title": r["title"], "body": r["body"], "rev": r["rev"],
		"words":      docsWords(str(r["body"])),
		"deleted_at": isoTime(r["deleted_at"]), "created_at": isoTime(r["created_at"]), "updated_at": isoTime(r["updated_at"]),
	}
}

func docsListItem(r M) M {
	snip := collapseSpace(docsVisible(str(r["body"])))
	if utf8.RuneCountInString(snip) > 120 {
		snip = string([]rune(snip)[:120])
	}
	return M{
		"id": r["id"], "title": r["title"], "rev": r["rev"], "kind": orEmpty(str(r["kind"]), "text"), "words": docsWords(str(r["body"])), "snippet": snip,
		"deleted_at": isoTime(r["deleted_at"]), "created_at": isoTime(r["created_at"]), "updated_at": isoTime(r["updated_at"]),
	}
}

func (c *ctx) docsOwned(allowTrash bool) (M, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	id, err := c.paramInt("doc_id")
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT * FROM pilot_docs WHERE id=? AND pilot_id=?`, id, c.pid())
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, herr(404, "document not found")
	}
	if str(row["deleted_at"]) != "" && !allowTrash {
		return nil, herr(404, "document not found")
	}
	return row, nil
}

func (c *ctx) docsSnapshot(row M, force bool) error {
	last, err := c.row(`SELECT created_at FROM pilot_doc_versions WHERE doc_id=? AND pilot_id=? ORDER BY created_at DESC, id DESC LIMIT 1`, row["id"], c.pid())
	if err != nil {
		return err
	}
	if last != nil && !force {
		at := store.ParseStamp(str(last["created_at"]))
		if !at.IsZero() && time.Since(at) < 10*time.Minute {
			return nil
		}
	}
	if _, err := c.insert(`INSERT INTO pilot_doc_versions(doc_id, pilot_id, rev, title, body, created_at) VALUES(?,?,?,?,?,?)`,
		row["id"], c.pid(), row["rev"], row["title"], row["body"], nowStamp()); err != nil {
		return err
	}
	extra, err := c.rows(`SELECT id FROM pilot_doc_versions WHERE doc_id=? AND pilot_id=? ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?`,
		row["id"], c.pid(), docsVersionKeep)
	if err != nil {
		return err
	}
	for _, e := range extra {
		if err := c.exec(`DELETE FROM pilot_doc_versions WHERE id=? AND pilot_id=?`, e["id"], c.pid()); err != nil {
			return err
		}
	}
	return c.docsSweep(row)
}

func s7DocsTemplates(c *ctx) (any, error) {
	lang := strings.ToLower(c.qs("lang", "ru"))
	if len(lang) > 2 {
		lang = lang[:2]
	}
	labels := map[string]map[string][]string{
		"ru": {"meeting": {"Заметки встречи", "Встреча", "Участники", "Обсудили", "Решения", "Задачи"}, "todo": {"Список дел", "Дела"}, "book": {"Конспект книги", "Конспект", "Автор", "Главное", "Цитаты", "Мои мысли"}, "diary": {"Дневник", "", "Что было", "Что получилось", "Что завтра"}, "table": {"Таблица", "Таблица", "Что", "Сколько", "Заметка"}},
		"en": {"meeting": {"Meeting notes", "Meeting", "Attendees", "Discussed", "Decisions", "Tasks"}, "todo": {"To-do list", "Tasks"}, "book": {"Book notes", "Notes", "Author", "Key points", "Quotes", "My thoughts"}, "diary": {"Diary", "", "What happened", "What worked", "Tomorrow"}, "table": {"Table", "Table", "What", "How many", "Note"}},
		"uk": {"meeting": {"Нотатки зустрічі", "Зустріч", "Учасники", "Обговорили", "Рішення", "Завдання"}, "todo": {"Список справ", "Справи"}, "book": {"Конспект книги", "Конспект", "Автор", "Головне", "Цитати", "Мої думки"}, "diary": {"Щоденник", "", "Що було", "Що вийшло", "Що завтра"}, "table": {"Таблиця", "Таблиця", "Що", "Скільки", "Нотатка"}},
		"de": {"meeting": {"Besprechungsnotizen", "Besprechung", "Teilnehmer", "Besprochen", "Beschlüsse", "Aufgaben"}, "todo": {"Aufgabenliste", "Aufgaben"}, "book": {"Buchnotizen", "Notizen", "Autor", "Wesentliches", "Zitate", "Meine Gedanken"}, "diary": {"Tagebuch", "", "Was war", "Was gelang", "Morgen"}, "table": {"Tabelle", "Tabelle", "Was", "Wieviel", "Notiz"}},
	}
	pack := labels[lang]
	if pack == nil {
		pack = labels["en"]
	}
	m, t, b, d, tb := pack["meeting"], pack["todo"], pack["book"], pack["diary"], pack["table"]
	return M{"items": []M{
		{"id": "meeting", "label": m[0], "title": m[1], "body": "## " + m[2] + "\n- \n\n## " + m[3] + "\n- \n\n## " + m[4] + "\n- \n\n## " + m[5] + "\n- [ ] \n"},
		{"id": "todo", "label": t[0], "title": t[1], "body": "- [ ] \n- [ ] \n- [ ] \n"},
		{"id": "book", "label": b[0], "title": b[1], "body": "**" + b[2] + ":** \n\n## " + b[3] + "\n- \n\n## " + b[4] + "\n> \n\n## " + b[5] + "\n"},
		{"id": "diary", "label": d[0], "title": d[1], "body": "## " + d[2] + "\n\n## " + d[3] + "\n- \n\n## " + d[4] + "\n- [ ] \n"},
		{"id": "table", "label": tb[0], "title": tb[1], "body": "| " + tb[2] + " | " + tb[3] + " | " + tb[4] + " |\n|---|---|---|\n| | | |\n| | | |\n"},
	}}, nil
}

func s7DocsList(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	sortKey := c.qs("sort", "updated")
	if sortKey != "updated" && sortKey != "created" && sortKey != "title" {
		sortKey = "updated"
	}
	trash := c.qb("trash")
	rows, err := c.rows(`SELECT * FROM pilot_docs WHERE pilot_id=?`, c.pid())
	if err != nil {
		return nil, err
	}
	var keep []M
	for _, r := range rows {
		del := str(r["deleted_at"]) != ""
		if trash == del {
			keep = append(keep, r)
		}
	}
	sort.SliceStable(keep, func(i, j int) bool {
		if trash {
			return str(keep[i]["deleted_at"]) > str(keep[j]["deleted_at"]) || (str(keep[i]["deleted_at"]) == str(keep[j]["deleted_at"]) && integer(keep[i]["id"]) > integer(keep[j]["id"]))
		}
		if sortKey == "title" {
			return strings.ToLower(str(keep[i]["title"])) < strings.ToLower(str(keep[j]["title"]))
		}
		key := "updated_at"
		if sortKey == "created" {
			key = "created_at"
		}
		return str(keep[i][key]) > str(keep[j][key]) || (str(keep[i][key]) == str(keep[j][key]) && integer(keep[i]["id"]) > integer(keep[j]["id"]))
	})
	q := strings.TrimSpace(c.q("q"))
	if q != "" {
		words := strings.Fields(strings.ToLower(q))
		inside, err := c.docsSchemeWords()
		if err != nil {
			return nil, err
		}
		var hit []M
		for _, r := range keep {
			hay := strings.ToLower(str(r["title"]) + "\n" + docsVisible(str(r["body"])) + "\n" + inside(r))
			ok := true
			for _, w := range words {
				if !strings.Contains(hay, w) {
					ok = false
					break
				}
			}
			if ok {
				hit = append(hit, r)
			}
		}
		keep = hit
	}
	items := make([]M, 0, len(keep))
	for _, r := range keep {
		items = append(items, docsListItem(r))
	}
	return M{"items": items, "sort": sortKey, "trash": trash}, nil
}

func s7DocsCreate(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	title := cut(strings.TrimSpace(str(b["title"])), docsTitleMax)
	body := str(b["body"])
	if utf8.RuneCountInString(body) > docsBodyMax {
		return nil, herr(422, "body too large")
	}
	row, err := c.docsNew(title, body, "text")
	if err != nil {
		return nil, err
	}
	if err := c.docsAdopt(row, body); err != nil {
		return nil, c.docsDrop(row, err)
	}
	return c.docsOut(row), nil
}

func s7DocsImport(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	form, err := readForm(c, docsImportMax)
	if err != nil {
		return nil, err
	}
	files := form.files["file"]
	if len(files) == 0 {
		return nil, herr(422, "file required")
	}
	name := files[0].name
	if name == "" {
		name = "doc.txt"
	}
	title, content, kind, err := docfmt.Read(name, files[0].data)
	if err != nil {
		return nil, herr(400, "import failed: "+cut(err.Error(), 200))
	}
	row, err := c.docsNew(cut(title, docsTitleMax), "", kind)
	if err != nil {
		return nil, err
	}
	body, err := c.docsFromContent(row, content)
	if err == nil && utf8.RuneCountInString(body) > docsBodyMax {
		err = herr(413, "body too large")
	}
	if err == nil {
		err = c.exec(`UPDATE pilot_docs SET body=? WHERE id=?`, body, row["id"])
	}
	if err != nil {
		return nil, c.docsDrop(row, err)
	}
	row["body"] = body
	return c.docsOut(row), nil
}

func s7DocsGet(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	return c.docsOut(row), nil
}

func s7DocsSave(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	rev := integer(b["rev"])
	if rev < 1 {
		return nil, herr(422, "invalid rev")
	}
	if rev != integer(row["rev"]) {
		return nil, herr(409, M{"code": "conflict", "doc": c.docsOut(row)})
	}
	title := cut(strings.TrimSpace(str(b["title"])), docsTitleMax)
	body := str(b["body"])
	if utf8.RuneCountInString(body) > docsBodyMax {
		return nil, herr(422, "body too large")
	}
	if err := c.docsSnapshot(row, false); err != nil {
		return nil, err
	}
	if err := c.docsAdopt(row, body); err != nil {
		return nil, err
	}
	if p, ok := b["scheme"].(map[string]any); ok {
		if body, err = c.docsReplaceScheme(row, body, str(p["key"]), p["data"]); err != nil {
			return nil, err
		}
	}
	if err := c.exec(`UPDATE pilot_docs SET title=?, body=?, rev=?, updated_at=? WHERE id=? AND pilot_id=?`,
		title, body, integer(row["rev"])+1, nowStamp(), row["id"], c.pid()); err != nil {
		return nil, err
	}
	row, err = c.row(`SELECT * FROM pilot_docs WHERE id=? AND pilot_id=?`, row["id"], c.pid())
	if err != nil {
		return nil, err
	}
	return c.docsOut(row), nil
}

func s7DocsTrash(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	now := nowStamp()
	if err := c.exec(`UPDATE pilot_docs SET deleted_at=?, updated_at=? WHERE id=? AND pilot_id=?`, now, now, row["id"], c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true, "id": row["id"], "deleted_at": isoTime(now)}, nil
}

func s7DocsRestoreTrash(c *ctx) (any, error) {
	row, err := c.docsOwned(true)
	if err != nil {
		return nil, err
	}
	if str(row["deleted_at"]) == "" {
		return c.docsOut(row), nil
	}
	if err := c.exec(`UPDATE pilot_docs SET deleted_at=NULL, updated_at=? WHERE id=? AND pilot_id=?`, nowStamp(), row["id"], c.pid()); err != nil {
		return nil, err
	}
	row, err = c.row(`SELECT * FROM pilot_docs WHERE id=? AND pilot_id=?`, row["id"], c.pid())
	if err != nil {
		return nil, err
	}
	return c.docsOut(row), nil
}

func s7DocsPurge(c *ctx) (any, error) {
	row, err := c.docsOwned(true)
	if err != nil {
		return nil, err
	}
	if str(row["deleted_at"]) == "" {
		return nil, herr(400, "purge: only from trash")
	}
	if err := c.exec(`DELETE FROM pilot_doc_versions WHERE doc_id=? AND pilot_id=?`, row["id"], c.pid()); err != nil {
		return nil, err
	}
	if err := c.exec(`DELETE FROM pilot_doc_files WHERE doc_id=? AND pilot_id=?`, row["id"], c.pid()); err != nil {
		return nil, err
	}
	if err := c.exec(`DELETE FROM pilot_docs WHERE id=? AND pilot_id=?`, row["id"], c.pid()); err != nil {
		return nil, err
	}
	return M{"ok": true, "id": row["id"]}, nil
}

func docsSafeName(title, ext string) string {
	base := cut(alnumKeep(title, " -_"), 48)
	if base == "" {
		base = "doc"
	}
	return base + "." + ext
}

func s7DocsExport(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	kind := strings.ToLower(c.qs("fmt", "md"))
	switch kind {
	case "txt", "md", "html", "docx", "stdoc", "pdf":
	default:
		return nil, herr(400, "fmt must be one of txt md html docx stdoc pdf")
	}
	title := str(row["title"])
	content, err := c.docsContent(row)
	if err != nil {
		return nil, err
	}
	var data []byte
	mime, ext := "text/html; charset=utf-8", "html"
	hdr := map[string]string{}
	switch kind {
	case "pdf": // ближайшее на странице — печать в PDF
		data, err = docfmt.HTML(title, content)
		hdr["X-Docs-Export-Note"] = "pdf-via-print"
	case "html":
		data, err = docfmt.HTML(title, content)
	case "txt":
		data, mime, ext = docfmt.TXT(title, content), "text/plain; charset=utf-8", "txt"
	case "md":
		var zipped bool
		mime, ext = "text/markdown; charset=utf-8", "md"
		if data, zipped, err = docfmt.MD(title, content); zipped { // с картинками — архив
			mime, ext = "application/zip", "zip"
		}
	case "docx":
		mime, ext = "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx"
		data, err = docfmt.DOCX(title, content)
	case "stdoc":
		mime, ext = "application/zip", "stdoc"
		data, err = docfmt.STDOC(title, content, store.ParseStamp(str(row["created_at"])), store.ParseStamp(str(row["updated_at"])), str(row["kind"]))
	}
	if err != nil {
		return nil, err
	}
	hdr["Content-Disposition"] = "attachment; filename*=UTF-8''" + url.PathEscape(docsSafeName(title, ext))
	writeBytes(c, 200, mime, data, hdr)
	return handled, nil
}

func s7DocsVersions(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	vers, err := c.rows(`SELECT * FROM pilot_doc_versions WHERE doc_id=? AND pilot_id=? ORDER BY created_at DESC, id DESC LIMIT ?`, row["id"], c.pid(), docsVersionKeep)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(vers))
	for _, v := range vers {
		items = append(items, M{"id": v["id"], "rev": v["rev"], "title": v["title"], "words": docsWords(str(v["body"])), "created_at": isoTime(v["created_at"])})
	}
	return M{"items": items}, nil
}

func s7DocsRestore(c *ctx) (any, error) {
	row, err := c.docsOwned(false)
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	vid := integer(b["version_id"])
	ver, err := c.row(`SELECT * FROM pilot_doc_versions WHERE id=? AND doc_id=? AND pilot_id=?`, vid, row["id"], c.pid())
	if err != nil {
		return nil, err
	}
	if ver == nil {
		return nil, herr(404, "version not found")
	}
	if err := c.docsSnapshot(row, true); err != nil {
		return nil, err
	}
	if err := c.exec(`UPDATE pilot_docs SET title=?, body=?, rev=?, updated_at=? WHERE id=? AND pilot_id=?`,
		ver["title"], ver["body"], integer(row["rev"])+1, nowStamp(), row["id"], c.pid()); err != nil {
		return nil, err
	}
	row, err = c.row(`SELECT * FROM pilot_docs WHERE id=? AND pilot_id=?`, row["id"], c.pid())
	if err != nil {
		return nil, err
	}
	return c.docsOut(row), nil
}
