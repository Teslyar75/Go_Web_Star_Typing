package store

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Stamp — время в формате SQLAlchemy для SQLite (UTC).
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05.000000") }

func ParseStamp(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, f := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", time.RFC3339Nano, "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

type StudyEvent struct {
	EventID string
	Client  string
	Lang    string
	Section string
	Ref     string
	OK      *bool
	Score   *int
	Seconds *float64
	TaskID  *int64
	Checked bool
	At      time.Time // нулевое — сейчас
	Day     string
}

func Bool(b bool) *bool        { return &b }
func Int(i int) *int           { return &i }
func Float(f float64) *float64 { return &f }

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// pyFloat повторяет repr(float) Python для json.dumps.
func pyFloat(v float64) string {
	v = math.RoundToEven(v*1e4) / 1e4
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

func pyString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r > 0x7e:
			if r > 0xffff {
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// RunID — номер захода набора, одинаковый с Python (study_log.run_id).
func RunID(mode string, chars, typed, errs int, cpm, elapsed float64) string {
	key := fmt.Sprintf("[%s, %d, %d, %d, %s, %s]", pyString(mode), chars, typed, errs, pyFloat(cpm), pyFloat(elapsed))
	sum := sha1.Sum([]byte(key))
	return "run:" + hex.EncodeToString(sum[:])
}

func toDay(ctx context.Context, tx *sql.Tx, pid int64, day, lang, section string, items, good, seconds int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO study_days(pilot_id, day, lang, section, items, good, seconds) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(pilot_id, day, lang, section) DO UPDATE SET items=items+excluded.items, good=good+excluded.good, seconds=seconds+excluded.seconds`,
		pid, day, lang, section, items, good, seconds)
	return err
}

// AddStudy записывает занятие; false — оно уже было.
func (d *DB) AddStudy(ctx context.Context, pid int64, e StudyEvent) (bool, error) {
	if pid == 0 {
		return false, nil
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	done := now
	if !e.At.IsZero() && e.At.Before(now) {
		done = e.At.UTC()
	}
	if e.Client == "" {
		e.Client = "web"
	}
	ref := cutRunes(e.Ref, 160)
	var score any
	if e.Score != nil {
		sc := max(0, min(100, *e.Score))
		score = sc
		if e.Section != "speaking" && e.Client != "desktop" {
			var id int64
			var tref, tday, tlang, tsec, tev string
			var ttask sql.NullInt64
			var tok sql.NullBool
			var tsecs int
			err := tx.QueryRowContext(ctx, `SELECT id, ref, task_id, event_id, ok, day, lang, section, seconds FROM study_events
				WHERE pilot_id=? AND section='speaking' AND score=? AND client=? AND done_at BETWEEN ? AND ? ORDER BY id DESC LIMIT 1`,
				pid, sc, e.Client, Stamp(done.Add(-10*time.Second)), Stamp(done.Add(10*time.Second))).
				Scan(&id, &tref, &ttask, &tev, &tok, &tday, &tlang, &tsec, &tsecs)
			if err == nil {
				ev := tev
				if e.EventID != "" {
					ev = cutRunes(e.EventID, 80)
					var n int
					if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM study_events WHERE pilot_id=? AND event_id=?`, pid, ev).Scan(&n); err != nil {
						return false, err
					}
					if n > 0 {
						return false, nil
					}
				}
				if ref == "" {
					ref = tref
				}
				var task any
				if e.TaskID != nil && *e.TaskID != 0 {
					task = *e.TaskID
				} else if ttask.Valid {
					task = ttask.Int64
				}
				ok := tok.Bool
				var okv any
				if tok.Valid {
					okv = boolInt(tok.Bool)
				}
				if e.OK != nil {
					ok = *e.OK
					okv = boolInt(ok)
				}
				if _, err := tx.ExecContext(ctx, `UPDATE study_events SET section=?, lang=?, ref=?, task_id=?, event_id=?, ok=? WHERE id=?`,
					e.Section, e.Lang, ref, task, ev, okv, id); err != nil {
					return false, err
				}
				if err := toDay(ctx, tx, pid, tday, tlang, tsec, -1, -boolInt(tok.Bool), -tsecs); err != nil {
					return false, err
				}
				if err := toDay(ctx, tx, pid, tday, e.Lang, e.Section, 1, boolInt(ok), tsecs); err != nil {
					return false, err
				}
				return false, tx.Commit()
			} else if !errors.Is(err, sql.ErrNoRows) {
				return false, err
			}
		}
	}
	secs := 0.0
	if e.Seconds != nil {
		secs = *e.Seconds
	} else {
		var prev sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT MAX(done_at) FROM study_events WHERE pilot_id=? AND done_at<? AND done_at>=?`,
			pid, Stamp(done), Stamp(done.Add(-120*time.Second))).Scan(&prev); err != nil {
			return false, err
		}
		if prev.Valid {
			secs = done.Sub(ParseStamp(prev.String)).Seconds()
		}
	}
	seconds := max(0, min(6*3600, int(math.RoundToEven(secs))))
	day := e.Day
	if day == "" {
		day = done.Local().Format("2006-01-02")
	}
	ev := cutRunes(e.EventID, 80)
	if ev == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		ev = hex.EncodeToString(b[:])
	}
	var okv any
	good := 0
	if e.OK != nil {
		okv = boolInt(*e.OK)
		good = boolInt(*e.OK)
	}
	var task any
	if e.TaskID != nil {
		task = *e.TaskID
	}
	lang, section := cutRunes(e.Lang, 8), cutRunes(e.Section, 24)
	res, err := tx.ExecContext(ctx, `INSERT INTO study_events(pilot_id, event_id, client, lang, section, ref, ok, score, seconds, task_id, checked, day, done_at, received_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pilot_id, event_id) DO NOTHING`,
		pid, ev, e.Client, lang, section, ref, okv, score, seconds, task, boolInt(e.Checked), day, Stamp(done), Stamp(now))
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if err := toDay(ctx, tx, pid, day, lang, section, 1, good, seconds); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// SessionAlive — сессия аккаунта не отозвана и не истекла.
func (d *DB) SessionAlive(ctx context.Context, sid string, now time.Time) bool {
	var revoked, expires, seen sql.NullString
	err := d.SQL.QueryRowContext(ctx, `SELECT CAST(revoked_at AS TEXT), CAST(expires_at AS TEXT), CAST(last_seen_at AS TEXT) FROM account_sessions WHERE sid=?`, sid).
		Scan(&revoked, &expires, &seen)
	if err != nil || revoked.Valid {
		return false
	}
	if expires.Valid && !ParseStamp(expires.String).After(now) {
		return false
	}
	if !seen.Valid || now.Sub(ParseStamp(seen.String)) > 2*time.Minute { // чаще, чем окно «в сети»
		_, _ = d.SQL.ExecContext(ctx, `UPDATE account_sessions SET last_seen_at=? WHERE sid=?`, Stamp(now), sid)
	}
	return true
}
