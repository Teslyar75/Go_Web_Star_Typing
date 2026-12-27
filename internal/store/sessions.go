package store

import (
	"context"
	"database/sql"
	"time"
)

type TypingSession struct {
	ID         int64
	PilotID    sql.NullInt64
	TextID     sql.NullInt64
	Mode       string
	Lang       string
	Chars      int
	Typed      int
	Errors     int
	Elapsed    float64
	CPM        float64
	Acc        float64
	Rhythm     float64
	BestStreak int
	CreatedAt  time.Time
}

func XPForSession(chars int, acc, cpm float64) int {
	if chars <= 0 {
		return 0
	}
	base := chars / 10
	if base < 1 {
		base = 1
	}
	bonus := 0
	if acc >= 95 {
		bonus = 5
	} else if acc >= 85 {
		bonus = 2
	}
	speed := 0
	if cpm >= 200 {
		speed = 3
	} else if cpm >= 100 {
		speed = 1
	}
	return base + bonus + speed
}

func (d *DB) SaveSession(ctx context.Context, s *TypingSession) error {
	res, err := d.SQL.ExecContext(ctx, `
		INSERT INTO typing_sessions(pilot_id, text_id, mode, lang, chars, typed, errors, elapsed, cpm, acc, rhythm, best_streak)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		nullInt(s.PilotID), nullInt(s.TextID), s.Mode, s.Lang, s.Chars, s.Typed, s.Errors, s.Elapsed, s.CPM, s.Acc, s.Rhythm, s.BestStreak)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	s.ID = id
	return nil
}

func (d *DB) ListSessions(ctx context.Context, pilotID int64, limit int) ([]TypingSession, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT id, pilot_id, text_id, COALESCE(mode,'cargo'), COALESCE(lang,'en'),
			COALESCE(chars,0), COALESCE(typed,0), COALESCE(errors,0), COALESCE(elapsed,0),
			COALESCE(cpm,0), COALESCE(acc,0), COALESCE(rhythm,0), COALESCE(best_streak,0),
			COALESCE(created_at, CURRENT_TIMESTAMP)
		FROM typing_sessions WHERE pilot_id=? ORDER BY id DESC LIMIT ?`, pilotID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectSessions(rows)
}

func (d *DB) AllSessions(ctx context.Context, pilotID int64) ([]TypingSession, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT id, pilot_id, text_id, COALESCE(mode,'cargo'), COALESCE(lang,'en'),
			COALESCE(chars,0), COALESCE(typed,0), COALESCE(errors,0), COALESCE(elapsed,0),
			COALESCE(cpm,0), COALESCE(acc,0), COALESCE(rhythm,0), COALESCE(best_streak,0),
			COALESCE(created_at, CURRENT_TIMESTAMP)
		FROM typing_sessions WHERE pilot_id=? ORDER BY id ASC`, pilotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectSessions(rows)
}

func (d *DB) ResetSessions(ctx context.Context, pilotID int64) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM typing_sessions WHERE pilot_id=?`, pilotID); err != nil {
		return err
	}
	// Таблицы миссий могут отсутствовать до полного переноса — игнорируем ошибки.
	_, _ = tx.ExecContext(ctx, `DELETE FROM pilot_key_stats WHERE pilot_id=?`, pilotID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM drill_progress WHERE pilot_id=?`, pilotID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM mission_claims WHERE pilot_id=?`, pilotID)
	if _, err := tx.ExecContext(ctx, `UPDATE pilots SET xp=0 WHERE id=?`, pilotID); err != nil {
		return err
	}
	return tx.Commit()
}

func collectSessions(rows *sql.Rows) ([]TypingSession, error) {
	var out []TypingSession
	for rows.Next() {
		var s TypingSession
		var created string
		if err := rows.Scan(&s.ID, &s.PilotID, &s.TextID, &s.Mode, &s.Lang, &s.Chars, &s.Typed, &s.Errors,
			&s.Elapsed, &s.CPM, &s.Acc, &s.Rhythm, &s.BestStreak, &created); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func nullInt(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
