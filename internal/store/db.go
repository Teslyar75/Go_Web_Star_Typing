// Package store — SQLite Star Typing: открытие, миграции и доступ к данным Stage 1.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// DB — рабочая база с совместимой схемой Python/SQLAlchemy.
type DB struct {
	SQL *sql.DB
}

// Open открывает базу для чтения и записи и применяет безопасные миграции.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()}
	q := url.Values{"_pragma": {"busy_timeout(30000)", "journal_mode(WAL)"}}
	u.RawQuery = q.Encode()
	sqlDB, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1) // одна запись за раз — как у SQLite и прогресса пилота
	sqlDB.SetConnMaxLifetime(time.Hour)
	d := &DB{SQL: sqlDB}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := d.Migrate(ctx); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Close() error { return d.SQL.Close() }

func (d *DB) Migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS pilots (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			callsign VARCHAR(64) NOT NULL UNIQUE,
			display_name VARCHAR(128) DEFAULT '',
			pin_hash VARCHAR(128) DEFAULT '',
			accent VARCHAR(32) DEFAULT 'cyan',
			skin VARCHAR(32) DEFAULT 'spaceship',
			xp INTEGER DEFAULT 0,
			avatar_data TEXT DEFAULT '',
			is_guest BOOLEAN DEFAULT 0,
			is_teacher BOOLEAN DEFAULT 0,
			learning_language VARCHAR(16) DEFAULT '',
			interface_language VARCHAR(16) DEFAULT 'uk',
			city VARCHAR(80) DEFAULT '',
			in_rating BOOLEAN DEFAULT 0,
			auth_epoch INTEGER DEFAULT 0,
			github_login VARCHAR(64) DEFAULT '',
			github_ok BOOLEAN DEFAULT 0,
			github_checked INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS texts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			title VARCHAR(512) DEFAULT '',
			lang VARCHAR(16) DEFAULT 'und',
			source VARCHAR(64) DEFAULT 'upload',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			prepared TEXT DEFAULT '',
			prep_opts VARCHAR(256) DEFAULT '',
			is_public BOOLEAN DEFAULT 0,
			owner_id INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS paragraphs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			text_id INTEGER NOT NULL,
			idx INTEGER NOT NULL,
			body TEXT NOT NULL,
			char_start INTEGER DEFAULT 0,
			char_end INTEGER DEFAULT 0,
			UNIQUE(text_id, idx)
		)`,
		`CREATE TABLE IF NOT EXISTS sentences (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			text_id INTEGER NOT NULL,
			paragraph_id INTEGER,
			idx INTEGER NOT NULL,
			para_idx INTEGER DEFAULT 0,
			body TEXT NOT NULL,
			char_start INTEGER DEFAULT 0,
			char_end INTEGER DEFAULT 0,
			UNIQUE(text_id, idx)
		)`,
		`CREATE TABLE IF NOT EXISTS segments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			text_id INTEGER NOT NULL,
			idx INTEGER NOT NULL,
			para_idx INTEGER DEFAULT 0,
			original TEXT DEFAULT '',
			translation TEXT DEFAULT '',
			status VARCHAR(16) DEFAULT 'aligned',
			original_sentence_id INTEGER,
			char_start INTEGER DEFAULT 0,
			char_end INTEGER DEFAULT 0,
			UNIQUE(text_id, idx)
		)`,
		`CREATE TABLE IF NOT EXISTS pilot_texts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			pilot_id INTEGER NOT NULL,
			text_id INTEGER NOT NULL,
			sentence_id INTEGER DEFAULT 0,
			mode VARCHAR(32) DEFAULT 'reader',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(pilot_id, text_id)
		)`,
		`CREATE TABLE IF NOT EXISTS typing_sessions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			pilot_id INTEGER,
			text_id INTEGER,
			mode VARCHAR(32) DEFAULT 'cargo',
			lang VARCHAR(16) DEFAULT 'en',
			chars INTEGER DEFAULT 0,
			typed INTEGER DEFAULT 0,
			errors INTEGER DEFAULT 0,
			elapsed REAL DEFAULT 0,
			cpm REAL DEFAULT 0,
			acc REAL DEFAULT 0,
			rhythm REAL DEFAULT 0,
			best_streak INTEGER DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS ix_typing_sessions_pilot ON typing_sessions(pilot_id)`,
		`CREATE INDEX IF NOT EXISTS ix_pilot_texts_pilot ON pilot_texts(pilot_id)`,
	}
	for _, s := range stmts {
		if _, err := d.SQL.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	cols := []struct{ table, col, def string }{
		{"pilots", "avatar_data", "TEXT DEFAULT ''"},
		{"pilots", "is_guest", "BOOLEAN DEFAULT 0"},
		{"pilots", "is_teacher", "BOOLEAN DEFAULT 0"},
		{"pilots", "city", "VARCHAR(80) DEFAULT ''"},
		{"pilots", "in_rating", "BOOLEAN DEFAULT 0"},
		{"pilots", "auth_epoch", "INTEGER DEFAULT 0"},
		{"pilots", "learning_language", "VARCHAR(16) DEFAULT ''"},
		{"pilots", "interface_language", "VARCHAR(16) DEFAULT 'uk'"},
		{"pilots", "github_login", "VARCHAR(64) DEFAULT ''"},
		{"pilots", "github_ok", "BOOLEAN DEFAULT 0"},
		{"pilots", "github_checked", "INTEGER DEFAULT 0"},
		{"texts", "prepared", "TEXT DEFAULT ''"},
		{"texts", "prep_opts", "VARCHAR(256) DEFAULT ''"},
		{"texts", "is_public", "BOOLEAN DEFAULT 0"},
		{"texts", "owner_id", "INTEGER DEFAULT 0"},
	}
	var indexes []string
	for _, line := range strings.Split(strings.TrimSpace(schema), "\n") {
		if strings.HasPrefix(line, "CREATE TABLE") {
			if _, err := d.SQL.ExecContext(ctx, line); err != nil {
				return fmt.Errorf("migrate: %w", err)
			}
			continue
		}
		indexes = append(indexes, line)
	}
	cols = append(cols, extraColumns...)
	for _, c := range cols {
		if err := addColumn(ctx, d.SQL, c.table, c.col, c.def); err != nil {
			return err
		}
	}
	indexes = append(indexes, `CREATE INDEX IF NOT EXISTS ix_texts_owner ON texts(owner_id)`)
	for _, line := range indexes {
		if _, err := d.SQL.ExecContext(ctx, line); err != nil {
			return fmt.Errorf("migrate index: %w", err)
		}
	}
	// Старые приватные тексты без владельца: берём первого с полки.
	_, _ = d.SQL.ExecContext(ctx, `
		UPDATE texts SET owner_id = (
			SELECT pilot_id FROM pilot_texts WHERE text_id = texts.id ORDER BY id ASC LIMIT 1
		)
		WHERE COALESCE(owner_id, 0) = 0
		  AND COALESCE(is_public, 0) = 0
		  AND EXISTS (SELECT 1 FROM pilot_texts WHERE text_id = texts.id)`)
	return nil
}

func addColumn(ctx context.Context, db *sql.DB, table, col, def string) error {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == col {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if found {
		return nil
	}
	_, err = db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, def))
	return err
}

// schema — таблицы Stage 2–3 в том же виде, что создаёт SQLAlchemy эталона.
//
//go:embed schema.sql
var schema string

var extraColumns = []struct{ table, col, def string }{
	{"card_progress", "bin", "VARCHAR(32) DEFAULT 'inbox'"},
	{"card_progress", "english_xp", "INTEGER DEFAULT 0"},
	{"vocab_words", "slug", "VARCHAR(80) DEFAULT ''"},
	{"vocab_words", "rank", "INTEGER DEFAULT 0"},
	{"vocab_words", "meta", "TEXT DEFAULT ''"},
	{"card_progress", "known", "INTEGER DEFAULT 0"},
	{"card_progress", "my_tr", "VARCHAR(256) DEFAULT ''"},
	{"card_progress", "mark", "VARCHAR(16) DEFAULT ''"},
	{"card_progress", "returned_at", "BIGINT DEFAULT 0"},
	{"language_word_progress", "mark", "VARCHAR(16) DEFAULT ''"},
	{"language_word_progress", "returned_at", "BIGINT DEFAULT 0"},
	{"verb_marks", "returned_at", "BIGINT DEFAULT 0"},
	{"card_progress", "wh_state", "VARCHAR(16) DEFAULT ''"},
	{"card_progress", "wh_runs", "INTEGER DEFAULT 0"},
	{"card_progress", "wh_goal", "INTEGER DEFAULT 2"},
	{"card_progress", "wh_stars", "INTEGER DEFAULT 0"},
	{"card_progress", "wh_run", "TEXT DEFAULT ''"},
	{"card_progress", "wh_avg", "FLOAT DEFAULT 0"},
	{"card_progress", "wh_q", "TEXT DEFAULT ''"},
	{"practice_tasks", "items", "TEXT DEFAULT '[]'"},
	{"practice_reps", "item_key", "VARCHAR(48) DEFAULT ''"},
	{"practice_reps", "checked", "INTEGER DEFAULT 0"},
	{"practice_reps", "misses", "INTEGER DEFAULT 0"},
	{"practice_reps", "streak", "INTEGER DEFAULT 0"},
	{"practice_tasks", "lang", "VARCHAR(8) DEFAULT 'en'"},
	{"practice_tasks", "group_id", "INTEGER DEFAULT 0"},
	{"practice_tasks", "batch", "VARCHAR(32) DEFAULT ''"},
	{"practice_tasks", "kind", "VARCHAR(12) DEFAULT 'homework'"},
	{"practice_tasks", "review", "VARCHAR(12) DEFAULT ''"},
	{"practice_tasks", "review_note", "VARCHAR(400) DEFAULT ''"},
	{"practice_task_events", "done_at", "TIMESTAMP"},
	{"practice_task_events", "day", "VARCHAR(10) DEFAULT ''"},
	{"pilot_docs", "kind", "VARCHAR(8) DEFAULT 'text'"},
	{"comm_messages", "images_json", "TEXT DEFAULT '[]'"},
	{"comm_messages", "room_id", "INTEGER DEFAULT 0"},
	{"comm_messages", "fold", "TEXT DEFAULT ''"},
	{"comm_messages", "reply_to", "INTEGER DEFAULT 0"},
	{"comm_messages", "client_id", "VARCHAR(40) DEFAULT ''"},
	{"comm_messages", "lang", "VARCHAR(8) DEFAULT ''"},
	{"comm_messages", "edited_at", "TIMESTAMP"},
	{"comm_messages", "deleted_at", "TIMESTAMP"},
	{"comm_messages", "hidden_at", "TIMESTAMP"},
}
