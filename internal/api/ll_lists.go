package api

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/content"
)

const llFavorites = "favorites"

func init() {
	on("GET", llBase+"/lists", llLists)
	on("POST", llBase+"/lists", llListCreate)
	on("DELETE", llBase+"/lists/{list_id}", llListDelete)
	on("GET", llBase+"/lists/{list_id}/words", llListWords)
	on("POST", llBase+"/lists/{list_id}/words", llListAdd)
	on("DELETE", llBase+"/lists/{list_id}/words/{slug}", llListRemove)
}

func llListRow(item M) M {
	n := 0
	for _, s := range arr(item["slugs"]) {
		if truthy(s) {
			n++
		}
	}
	id := str(item["id"])
	return M{"id": id, "name": str(item["name"]), "kind": llPick(id == llFavorites, "favorite", "custom"), "count": n}
}

func (c *ctx) llFindList() (*progress, M, error) {
	p, err := c.loadProgress(c.param("code"))
	if err != nil {
		return nil, nil, err
	}
	id := c.param("list_id")
	for _, raw := range arr(p.data["lists"]) {
		if item, ok := raw.(M); ok && str(item["id"]) == id {
			return p, item, nil
		}
	}
	return nil, nil, herr(404, "list not found")
}

func llListVocab(code string) (*content.Vocab, error) {
	v := content.Dict(code)
	if v == nil {
		return nil, herr(404, "unknown learning language")
	}
	return v, nil
}

func llLists(c *ctx) (any, error) {
	out := []M{}
	if c.pid() == 0 {
		return out, nil
	}
	p, err := c.loadProgress(c.param("code"))
	if err != nil {
		return nil, err
	}
	for _, raw := range arr(p.data["lists"]) {
		if item, ok := raw.(M); ok {
			out = append(out, llListRow(item))
		}
	}
	return out, nil
}

func llListCreate(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	name := b.sized("name", 1, 128)
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	p, err := c.loadProgress(c.param("code"))
	if err != nil {
		return nil, err
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	item := M{"id": "l-" + hex.EncodeToString(rnd[:]), "name": strings.TrimSpace(name), "slugs": []any{}, "created": today()}
	p.data["lists"] = append(arr(p.data["lists"]), item)
	if err := p.save(); err != nil {
		return nil, err
	}
	return llListRow(item), nil
}

func llListDelete(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	id := c.param("list_id")
	if id == llFavorites {
		return nil, herr(400, "cannot delete favorite")
	}
	p, _, err := c.llFindList()
	if err != nil {
		return nil, err
	}
	lists := arr(p.data["lists"])
	i := slices.IndexFunc(lists, func(raw any) bool { return str(obj(raw)["id"]) == id })
	p.data["lists"] = slices.Delete(lists, i, i+1)
	if err := p.save(); err != nil {
		return nil, err
	}
	return M{"ok": true}, nil
}

func llListWords(c *ctx) (any, error) {
	items := []M{}
	out := M{"list": c.param("list_id"), "items": items}
	if c.pid() == 0 {
		return out, nil
	}
	p, item, err := c.llFindList()
	if err != nil {
		return nil, err
	}
	v, err := llListVocab(p.code)
	if err != nil {
		return nil, err
	}
	known := llKnownOf(p)
	for _, s := range strList(item["slugs"]) {
		if w := v.Word(s); w != nil {
			items = append(items, c.wordJSON(w, known, nil))
		}
	}
	out["items"] = items
	return out, nil
}

func llListAdd(c *ctx) (any, error) {
	b, err := c.llBody()
	if err != nil {
		return nil, err
	}
	slug := b.sized("slug", 1, 128)
	if b.err != nil {
		return nil, b.err
	}
	if _, err := c.me(); err != nil {
		return nil, err
	}
	p, item, err := c.llFindList()
	if err != nil {
		return nil, err
	}
	v, err := llListVocab(p.code)
	if err != nil {
		return nil, err
	}
	if v.Word(slug) == nil {
		return nil, herr(404, "word not found")
	}
	slugs := strList(item["slugs"])
	if !slices.Contains(slugs, slug) {
		slugs = append(slugs, slug)
		item["slugs"] = slugs
		if err := p.save(); err != nil {
			return nil, err
		}
	}
	return M{"ok": true, "count": len(slugs)}, nil
}

func llListRemove(c *ctx) (any, error) {
	if _, err := c.me(); err != nil {
		return nil, err
	}
	p, item, err := c.llFindList()
	if err != nil {
		return nil, err
	}
	slugs := strList(item["slugs"])
	if i := slices.Index(slugs, c.param("slug")); i >= 0 {
		slugs = slices.Delete(slugs, i, i+1)
		item["slugs"] = slugs
		if err := p.save(); err != nil {
			return nil, err
		}
	}
	return M{"ok": true, "count": len(slugs)}, nil
}
