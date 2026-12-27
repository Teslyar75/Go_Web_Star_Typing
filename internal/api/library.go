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

func (a *API) serveLibrary(w http.ResponseWriter, r *http.Request, p string) {
	rest := strings.TrimPrefix(strings.TrimPrefix(p, "/api/library"), "/")
	switch {
	case r.Method == http.MethodGet && rest == "":
		a.listLibrary(w, r)
	case r.Method == http.MethodPost && rest == "shelf":
		a.addShelf(w, r)
	case strings.HasSuffix(rest, "/position") && r.Method == http.MethodPut:
		id, ok := textIDFrom(rest, "/position")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.putPosition(w, r, id)
	case strings.HasSuffix(rest, "/position") && r.Method == http.MethodGet:
		id, ok := textIDFrom(rest, "/position")
		if !ok {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.getPosition(w, r, id)
	case r.Method == http.MethodPatch && rest != "" && !strings.Contains(rest, "/"):
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.renameShelf(w, r, id)
	case r.Method == http.MethodDelete && rest != "" && !strings.Contains(rest, "/"):
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.removeShelf(w, r, id)
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func (a *API) libraryItem(doc *store.TextDoc, sentenceID int, mode string, chars, words, segments int) map[string]any {
	bilingual := bilingual(doc)
	title, author := doc.Title, ""
	if i := strings.Index(title, " · "); i >= 0 && len(title[i+3:]) < 80 {
		title, author = title[:i], title[i+3:]
	}
	prepChars, prepLower := 0, true
	if !bilingual {
		prepChars = len(strings.TrimSpace(doc.Prepared))
		opts := textproc.DefaultOpts
		if strings.TrimSpace(doc.PrepOpts) != "" {
			_ = json.Unmarshal([]byte(doc.PrepOpts), &opts)
		}
		prepLower = opts["lower"]
	}
	pct := 0.0
	if segments <= 1 {
		if sentenceID > 0 {
			pct = 100
		}
	} else {
		pct = float64(sentenceID) * 100 / float64(segments-1)
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		pct = float64(int(pct*10+0.5)) / 10
	}
	return map[string]any{
		"text_id": doc.ID, "title": or(title, "#"+strconv.FormatInt(doc.ID, 10)), "author": author,
		"lang": doc.Lang, "source": doc.Source, "sentence_id": sentenceID, "mode": mode,
		"segments": segments, "progress_pct": pct, "chars": chars, "words": words,
		"prepared_chars": prepChars, "prep_lower": prepLower, "bilingual": bilingual,
		"print_allowed": !bilingual,
	}
}

func (a *API) listLibrary(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	rows, err := a.DB.ListShelf(r.Context(), p.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		doc, err := a.DB.TextByID(r.Context(), row.TextID)
		if err != nil {
			continue
		}
		if strings.TrimSpace(doc.Prepared) == "" && !bilingual(doc) {
			_, _ = a.DB.EnsurePrepared(r.Context(), doc, nil)
		}
		chars, words, segs, _ := a.DB.SegmentStats(r.Context(), doc.ID)
		out = append(out, a.libraryItem(doc, row.SentenceID, row.Mode, chars, words, segs))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) addShelf(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	var body struct {
		TextID int64 `json:"text_id"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	doc, err := a.DB.TextByID(r.Context(), body.TextID)
	if err != nil {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, body.TextID)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	row, err := a.DB.ShelfRow(r.Context(), p.ID, body.TextID)
	if errors.Is(err, store.ErrNotFound) {
		if !doc.IsPublic {
			fail(w, http.StatusNotFound, "text not found")
			return
		}
		if err := a.DB.LinkPilotText(r.Context(), p.ID, body.TextID); err != nil {
			fail(w, http.StatusInternalServerError, "db")
			return
		}
		row, err = a.DB.ShelfRow(r.Context(), p.ID, body.TextID)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	chars, words, segs, _ := a.DB.SegmentStats(r.Context(), doc.ID)
	writeJSON(w, http.StatusOK, a.libraryItem(doc, row.SentenceID, row.Mode, chars, words, segs))
}

func (a *API) renameShelf(w http.ResponseWriter, r *http.Request, textID int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanWrite(r.Context(), p.ID, textID)
	if !requireOwned(w, err, ok) {
		return
	}
	var body struct {
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	doc, _ := a.DB.TextByID(r.Context(), textID)
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = doc.Title
	}
	author := strings.TrimSpace(body.Author)
	if author != "" {
		title = title + " · " + author
	}
	if err := a.DB.RenameText(r.Context(), textID, title); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	doc, _ = a.DB.TextByID(r.Context(), textID)
	row, _ := a.DB.ShelfRow(r.Context(), p.ID, textID)
	sid, mode := 0, "reader"
	if row != nil {
		sid, mode = row.SentenceID, row.Mode
	}
	chars, words, segs, _ := a.DB.SegmentStats(r.Context(), textID)
	writeJSON(w, http.StatusOK, a.libraryItem(doc, sid, mode, chars, words, segs))
}

func (a *API) removeShelf(w http.ResponseWriter, r *http.Request, textID int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	removed, err := a.DB.RemoveFromShelf(r.Context(), p.ID, textID)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, "text not found")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func (a *API) putPosition(w http.ResponseWriter, r *http.Request, textID int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	ok, err := a.DB.CanRead(r.Context(), p.ID, textID)
	if !requireOwned(w, err, ok) {
		return
	}
	doc, _ := a.DB.TextByID(r.Context(), textID)
	var body struct {
		SentenceID int    `json:"sentence_id"`
		Mode       string `json:"mode"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if body.Mode == "" {
		body.Mode = "reader"
	}
	row, err := a.DB.ShelfRow(r.Context(), p.ID, textID)
	if errors.Is(err, store.ErrNotFound) {
		if !doc.IsPublic {
			fail(w, http.StatusNotFound, "text not found")
			return
		}
	}
	row, err = a.DB.UpsertPosition(r.Context(), p.ID, textID, body.SentenceID, body.Mode)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	chars, words, segs, _ := a.DB.SegmentStats(r.Context(), textID)
	writeJSON(w, http.StatusOK, a.libraryItem(doc, row.SentenceID, row.Mode, chars, words, segs))
}

func (a *API) getPosition(w http.ResponseWriter, r *http.Request, textID int64) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	row, err := a.DB.ShelfRow(r.Context(), p.ID, textID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"text_id": textID, "sentence_id": 0, "mode": "reader"})
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text_id": textID, "sentence_id": row.SentenceID, "mode": row.Mode})
}
