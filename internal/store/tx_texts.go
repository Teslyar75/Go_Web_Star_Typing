package store

import (
	"context"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/textproc"
)

// ImportBilingual сохраняет двуязычный текст на полку владельца.
func (d *DB) ImportBilingual(ctx context.Context, title, langSrc, langTgt, source, original, translation string, ownerID int64) (*TextDoc, error) {
	src := textproc.Segment(original, langSrc)
	tgt := textproc.Segment(translation, langTgt)
	pairs := textproc.AlignSegments(src, tgt)
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO texts(title, lang, source, prepared, prep_opts, is_public, owner_id)
		VALUES(?,?,?,'','',0,?)`,
		orDefault(title, "Bilingual"), langSrc+"-"+langTgt, orDefault(source, "bilingual"), ownerID)
	if err != nil {
		return nil, err
	}
	tid, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	paraIDs := map[int]int64{}
	for _, p := range src.Paragraphs {
		r, err := tx.ExecContext(ctx, `INSERT INTO paragraphs(text_id, idx, body, char_start, char_end) VALUES(?,?,?,?,?)`,
			tid, p.Idx, p.Body, p.CharStart, p.CharEnd)
		if err != nil {
			return nil, err
		}
		pid, _ := r.LastInsertId()
		paraIDs[p.Idx] = pid
	}
	for _, s := range src.Sentences {
		var para any
		if id, ok := paraIDs[s.ParaIdx]; ok {
			para = id
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sentences(text_id, paragraph_id, idx, para_idx, body, char_start, char_end)
			VALUES(?,?,?,?,?,?,?)`, tid, para, s.Idx, s.ParaIdx, s.Body, s.CharStart, s.CharEnd); err != nil {
			return nil, err
		}
	}
	for i, p := range pairs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO segments(text_id, idx, para_idx, original, translation, status, char_start, char_end)
			VALUES(?,?,?,?,?,?,0,0)`, tid, i, p.ParaIdx, p.Original, p.Translation, p.Status); err != nil {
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

// ReplacePrepared меняет prepared, если он всё ещё равен old и пилот вправе его менять.
func (d *DB) ReplacePrepared(ctx context.Context, pilotID, textID int64, old, next string) (bool, error) {
	res, err := d.SQL.ExecContext(ctx, `
		UPDATE texts SET prepared=? WHERE id=? AND prepared=? AND (
			(owner_id=? AND owner_id<>0) OR EXISTS(SELECT 1 FROM pilot_texts WHERE pilot_id=? AND text_id=texts.id))`,
		next, textID, old, pilotID, pilotID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
