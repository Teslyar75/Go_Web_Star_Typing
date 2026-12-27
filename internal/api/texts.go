package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/textproc"
)

func (a *API) serveTexts(w http.ResponseWriter, r *http.Request, p string) {
	rest := strings.TrimPrefix(strings.TrimPrefix(p, "/api/texts"), "/")
	switch {
	case r.Method == http.MethodPost && rest == "":
		a.createText(w, r)
	case r.Method == http.MethodPost && rest == "prepare-text":
		a.prepareText(w, r)
	case strings.HasSuffix(rest, "/content") && r.Method == http.MethodGet:
		id, ok := textIDFrom(rest, "/content")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.getContent(w, r, id)
	case strings.HasSuffix(rest, "/prepared") && r.Method == http.MethodGet:
		id, ok := textIDFrom(rest, "/prepared")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.getPrepared(w, r, id)
	case strings.HasSuffix(rest, "/prepared") && r.Method == http.MethodPost:
		id, ok := textIDFrom(rest, "/prepared")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.regenPrepared(w, r, id)
	case strings.HasSuffix(rest, "/segments") && r.Method == http.MethodGet:
		id, ok := textIDFrom(rest, "/segments")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.getSegments(w, r, id)
	case r.Method == http.MethodGet && rest != "" && !strings.Contains(rest, "/"):
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.getText(w, r, id)
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func textIDFrom(rest, suffix string) (int64, bool) {
	base := strings.TrimSuffix(rest, suffix)
	base = strings.TrimSuffix(base, "/")
	id, err := strconv.ParseInt(base, 10, 64)
	return id, err == nil && id > 0
}

func (a *API) createText(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	var body struct {
		Title   string `json:"title"`
		Lang    string `json:"lang"`
		Content string `json:"content"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if strings.TrimSpace(body.Content) == "" {
		fail(w, http.StatusBadRequest, "content required")
		return
	}
	if len(body.Content) > a.MaxChars {
		fail(w, http.StatusBadRequest, "text too long")
		return
	}
	doc, err := a.DB.ImportMono(r.Context(), body.Title, body.Lang, "upload", body.Content, p.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": doc.ID, "title": doc.Title, "lang": doc.Lang, "source": doc.Source,
	})
}

func (a *API) getText(w http.ResponseWriter, r *http.Request, id int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, id)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	doc, err := a.DB.TextByID(r.Context(), id)
	if err != nil {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": doc.ID, "title": doc.Title, "lang": doc.Lang, "source": doc.Source,
	})
}

func (a *API) getContent(w http.ResponseWriter, r *http.Request, id int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, id)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	doc, err := a.DB.TextByID(r.Context(), id)
	if err != nil {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	body, err := a.DB.RebuildOriginal(r.Context(), id)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": doc.ID, "title": or(doc.Title, "#"+strconv.FormatInt(doc.ID, 10)),
		"lang": doc.Lang, "kind": "reading", "body": body, "chars": len(body),
	})
}

func (a *API) getPrepared(w http.ResponseWriter, r *http.Request, id int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, id)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	doc, err := a.DB.TextByID(r.Context(), id)
	if err != nil {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	if bilingual(doc) {
		fail(w, http.StatusBadRequest, "bilingual texts are not for typing")
		return
	}
	body, err := a.DB.EnsurePrepared(r.Context(), doc, nil)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	opts := textproc.DefaultOpts
	if strings.TrimSpace(doc.PrepOpts) != "" {
		_ = json.Unmarshal([]byte(doc.PrepOpts), &opts)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": doc.ID, "title": or(doc.Title, "#"+strconv.FormatInt(doc.ID, 10)),
		"lang": doc.Lang, "kind": "typing", "body": body, "chars": len(body), "opts": opts,
	})
}

func (a *API) regenPrepared(w http.ResponseWriter, r *http.Request, id int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanWrite(r.Context(), p.ID, id)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	doc, err := a.DB.TextByID(r.Context(), id)
	if err != nil {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	if bilingual(doc) {
		fail(w, http.StatusBadRequest, "bilingual texts are not for typing")
		return
	}
	var body struct {
		Lower    bool `json:"lower"`
		Punct    bool `json:"punct"`
		Spaces   bool `json:"spaces"`
		Translit bool `json:"translit"`
		Yo       bool `json:"yo"`
		Glue     bool `json:"glue"`
	}
	body.Lower, body.Punct, body.Spaces, body.Glue = true, true, true, true
	_ = readJSON(r, &body)
	opts := map[string]bool{
		"lower": body.Lower, "punct": body.Punct, "spaces": body.Spaces,
		"translit": body.Translit, "yo": body.Yo, "glue": body.Glue,
	}
	if _, err := a.DB.EnsurePrepared(r.Context(), doc, opts); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	a.getPrepared(w, r, id)
}

func (a *API) getSegments(w http.ResponseWriter, r *http.Request, id int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, id)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	offset, limit := 0, 200
	if v := r.URL.Query().Get("offset"); v != "" {
		offset, _ = strconv.Atoi(v)
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, _ = strconv.Atoi(v)
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	segs, err := a.DB.ListSegments(r.Context(), id, offset, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	out := make([]map[string]any, 0, len(segs))
	for _, s := range segs {
		out = append(out, map[string]any{
			"idx": s.Idx, "para_idx": s.ParaIdx, "original": s.Original, "translation": s.Translation,
			"status": s.Status, "char_start": s.CharStart, "char_end": s.CharEnd,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) prepareText(w http.ResponseWriter, r *http.Request) {
	if a.requirePilot(w, r) == nil {
		return
	}
	var body struct {
		Text string          `json:"text"`
		Opts map[string]bool `json:"opts"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if len(body.Text) > a.MaxChars {
		fail(w, http.StatusBadRequest, "text too long")
		return
	}
	plain, fixes := textproc.Prepare(body.Text, body.Opts)
	writeJSON(w, http.StatusOK, map[string]any{"text": plain, "count": len(fixes), "examples": textproc.GlueExamples(fixes, 8)})
}

func bilingual(doc *store.TextDoc) bool {
	return strings.HasPrefix(doc.Source, "bilingu") || strings.Contains(doc.Lang, "-")
}

func requireOwned(w http.ResponseWriter, err error, ok bool) bool {
	if errors.Is(err, store.ErrNotFound) || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return false
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return false
	}
	return true
}
