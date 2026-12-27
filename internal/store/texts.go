package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/textproc"
)

type TextDoc struct {
	ID        int64
	Title     string
	Lang      string
	Source    string
	Prepared  string
	PrepOpts  string
	IsPublic  bool
	OwnerID   int64
	CreatedAt time.Time
}

type Segment struct {
	Idx         int
	ParaIdx     int
	Original    string
	Translation string
	Status      string
	CharStart   int
	CharEnd     int
}

type PilotText struct {
	ID         int64
	PilotID    int64
	TextID     int64
	SentenceID int
	Mode       string
	UpdatedAt  time.Time
}

func (d *DB) ImportMono(ctx context.Context, title, lang, source, content string, ownerID int64) (*TextDoc, error) {
	seg := textproc.Segment(content, lang)
	prepared := textproc.Process(content, textproc.DefaultOpts)
	opts := textproc.OptsJSON(textproc.DefaultOpts)
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO texts(title, lang, source, prepared, prep_opts, is_public, owner_id)
		VALUES(?,?,?,?,?,0,?)`,
		orDefault(title, "Untitled"), orDefault(lang, "und"), orDefault(source, "upload"), prepared, opts, ownerID)
	if err != nil {
		return nil, err
	}
	tid, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	paraIDs := map[int]int64{}
	for _, p := range seg.Paragraphs {
		r, err := tx.ExecContext(ctx, `INSERT INTO paragraphs(text_id, idx, body, char_start, char_end) VALUES(?,?,?,?,?)`,
			tid, p.Idx, p.Body, p.CharStart, p.CharEnd)
		if err != nil {
			return nil, err
		}
		pid, _ := r.LastInsertId()
		paraIDs[p.Idx] = pid
	}
	for _, s := range seg.Sentences {
		var para any
		if id, ok := paraIDs[s.ParaIdx]; ok {
			para = id
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sentences(text_id, paragraph_id, idx, para_idx, body, char_start, char_end)
			VALUES(?,?,?,?,?,?,?)`, tid, para, s.Idx, s.ParaIdx, s.Body, s.CharStart, s.CharEnd); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO segments(text_id, idx, para_idx, original, translation, status, char_start, char_end)
			VALUES(?,?,?,?, '','aligned',?,?)`, tid, s.Idx, s.ParaIdx, s.Body, s.CharStart, s.CharEnd); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pilot_texts(pilot_id, text_id, sentence_id, mode) VALUES(?,?,0,'reader')
		ON CONFLICT(pilot_id, text_id) DO NOTHING`, ownerID, tid); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.TextByID(ctx, tid)
}

func (d *DB) TextByID(ctx context.Context, id int64) (*TextDoc, error) {
	var t TextDoc
	var pub int
	var created string
	err := d.SQL.QueryRowContext(ctx, `
		SELECT id, COALESCE(title,''), COALESCE(lang,'und'), COALESCE(source,'upload'),
			COALESCE(prepared,''), COALESCE(prep_opts,''), COALESCE(is_public,0), COALESCE(owner_id,0),
			COALESCE(created_at, CURRENT_TIMESTAMP)
		FROM texts WHERE id=?`, id).Scan(&t.ID, &t.Title, &t.Lang, &t.Source, &t.Prepared, &t.PrepOpts, &pub, &t.OwnerID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.IsPublic = pub != 0
	return &t, nil
}

func (d *DB) CanRead(ctx context.Context, pilotID, textID int64) (bool, error) {
	t, err := d.TextByID(ctx, textID)
	if err != nil {
		return false, err
	}
	if t.IsPublic || t.OwnerID == pilotID {
		return true, nil
	}
	var n int
	err = d.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM pilot_texts WHERE pilot_id=? AND text_id=?`, pilotID, textID).Scan(&n)
	return n > 0, err
}

func (d *DB) CanWrite(ctx context.Context, pilotID, textID int64) (bool, error) {
	t, err := d.TextByID(ctx, textID)
	if err != nil {
		return false, err
	}
	if t.OwnerID == pilotID && t.OwnerID != 0 {
		return true, nil
	}
	var n int
	err = d.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM pilot_texts WHERE pilot_id=? AND text_id=?`, pilotID, textID).Scan(&n)
	return n > 0, err
}

func (d *DB) LinkPilotText(ctx context.Context, pilotID, textID int64) error {
	_, err := d.SQL.ExecContext(ctx, `
		INSERT INTO pilot_texts(pilot_id, text_id, sentence_id, mode) VALUES(?,?,0,'reader')
		ON CONFLICT(pilot_id, text_id) DO NOTHING`, pilotID, textID)
	return err
}

func (d *DB) ListShelf(ctx context.Context, pilotID int64) ([]PilotText, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT id, pilot_id, text_id, COALESCE(sentence_id,0), COALESCE(mode,'reader'),
			COALESCE(updated_at, CURRENT_TIMESTAMP)
		FROM pilot_texts WHERE pilot_id=? ORDER BY updated_at DESC`, pilotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PilotText
	for rows.Next() {
		var p PilotText
		var updated string
		if err := rows.Scan(&p.ID, &p.PilotID, &p.TextID, &p.SentenceID, &p.Mode, &updated); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) ShelfRow(ctx context.Context, pilotID, textID int64) (*PilotText, error) {
	var p PilotText
	var updated string
	err := d.SQL.QueryRowContext(ctx, `
		SELECT id, pilot_id, text_id, COALESCE(sentence_id,0), COALESCE(mode,'reader'),
			COALESCE(updated_at, CURRENT_TIMESTAMP)
		FROM pilot_texts WHERE pilot_id=? AND text_id=?`, pilotID, textID).
		Scan(&p.ID, &p.PilotID, &p.TextID, &p.SentenceID, &p.Mode, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (d *DB) UpsertPosition(ctx context.Context, pilotID, textID int64, sentenceID int, mode string) (*PilotText, error) {
	_, err := d.SQL.ExecContext(ctx, `
		INSERT INTO pilot_texts(pilot_id, text_id, sentence_id, mode, updated_at)
		VALUES(?,?,?,?,CURRENT_TIMESTAMP)
		ON CONFLICT(pilot_id, text_id) DO UPDATE SET
			sentence_id=excluded.sentence_id, mode=excluded.mode, updated_at=CURRENT_TIMESTAMP`,
		pilotID, textID, max0(sentenceID), trunc(mode, 32))
	if err != nil {
		return nil, err
	}
	return d.ShelfRow(ctx, pilotID, textID)
}

func (d *DB) RemoveFromShelf(ctx context.Context, pilotID, textID int64) (string, error) {
	res, err := d.SQL.ExecContext(ctx, `DELETE FROM pilot_texts WHERE pilot_id=? AND text_id=?`, pilotID, textID)
	if err != nil {
		return "", err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", ErrNotFound
	}
	doc, err := d.TextByID(ctx, textID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "shelf", nil
		}
		return "", err
	}
	var remaining int
	if err := d.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM pilot_texts WHERE text_id=?`, textID).Scan(&remaining); err != nil {
		return "", err
	}
	if remaining == 0 && !doc.IsPublic && (doc.OwnerID == 0 || doc.OwnerID == pilotID) {
		tx, err := d.SQL.BeginTx(ctx, nil)
		if err != nil {
			return "", err
		}
		defer tx.Rollback()
		for _, q := range []string{
			`DELETE FROM segments WHERE text_id=?`,
			`DELETE FROM sentences WHERE text_id=?`,
			`DELETE FROM paragraphs WHERE text_id=?`,
			`DELETE FROM texts WHERE id=?`,
		} {
			if _, err := tx.ExecContext(ctx, q, textID); err != nil {
				return "", err
			}
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "text", nil
	}
	return "shelf", nil
}

func (d *DB) RenameText(ctx context.Context, textID int64, title string) error {
	_, err := d.SQL.ExecContext(ctx, `UPDATE texts SET title=? WHERE id=?`, title, textID)
	return err
}

func (d *DB) RebuildOriginal(ctx context.Context, textID int64) (string, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT body FROM paragraphs WHERE text_id=? ORDER BY idx`, textID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return "", err
		}
		if s := strings.TrimSpace(body); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n\n"), rows.Err()
	}
	rows2, err := d.SQL.QueryContext(ctx, `SELECT body FROM sentences WHERE text_id=? ORDER BY idx`, textID)
	if err != nil {
		return "", err
	}
	defer rows2.Close()
	var sents []string
	for rows2.Next() {
		var body string
		if err := rows2.Scan(&body); err != nil {
			return "", err
		}
		if s := strings.TrimSpace(body); s != "" {
			sents = append(sents, s)
		}
	}
	return strings.Join(sents, " "), rows2.Err()
}

func (d *DB) EnsurePrepared(ctx context.Context, doc *TextDoc, opts map[string]bool) (string, error) {
	stale := !strings.Contains(doc.PrepOpts, `"glue"`)
	if strings.TrimSpace(doc.Prepared) != "" && opts == nil && !stale {
		return doc.Prepared, nil
	}
	original, err := d.RebuildOriginal(ctx, doc.ID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(original) == "" {
		return "", nil
	}
	use := opts
	if use == nil && strings.TrimSpace(doc.PrepOpts) != "" {
		_ = json.Unmarshal([]byte(doc.PrepOpts), &use)
	}
	prepared := textproc.Process(original, textproc.NormOpts(use))
	optsJSON := textproc.OptsJSON(use)
	if _, err := d.SQL.ExecContext(ctx, `UPDATE texts SET prepared=?, prep_opts=? WHERE id=?`, prepared, optsJSON, doc.ID); err != nil {
		return "", err
	}
	doc.Prepared, doc.PrepOpts = prepared, optsJSON
	return prepared, nil
}

func (d *DB) ListSegments(ctx context.Context, textID int64, offset, limit int) ([]Segment, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT COALESCE(idx,0), COALESCE(para_idx,0), COALESCE(original,''), COALESCE(translation,''),
			COALESCE(status,'aligned'), COALESCE(char_start,0), COALESCE(char_end,0)
		FROM segments WHERE text_id=? ORDER BY idx LIMIT ? OFFSET ?`, textID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Segment
	for rows.Next() {
		var s Segment
		if err := rows.Scan(&s.Idx, &s.ParaIdx, &s.Original, &s.Translation, &s.Status, &s.CharStart, &s.CharEnd); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) SegmentStats(ctx context.Context, textID int64) (chars, words, segments int, err error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT COALESCE(original,'') FROM segments WHERE text_id=? ORDER BY idx`, textID)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return 0, 0, 0, err
		}
		if s := strings.TrimSpace(o); s != "" {
			parts = append(parts, s)
		}
		segments++
	}
	body := strings.Join(parts, " ")
	return len(body), len(strings.Fields(body)), segments, rows.Err()
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return strings.TrimSpace(s)
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
