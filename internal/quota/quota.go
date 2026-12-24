// Package quota считает, сколько места занимают книги, документы и фото пилота.
package quota

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

// Публичные книги каталога общие, их в личное место не считаем. length(BLOB) — байты.
const used = `SELECT
 COALESCE((SELECT SUM(length(image)+length(thumb)) FROM pilot_slides WHERE pilot_id=?1),0)
+COALESCE((SELECT SUM(length(CAST(body AS BLOB))) FROM pilot_docs WHERE pilot_id=?1),0)
+COALESCE((SELECT SUM(length(CAST(body AS BLOB))) FROM pilot_doc_versions WHERE pilot_id=?1),0)
+COALESCE((SELECT SUM(length(CAST(text AS BLOB))+length(CAST(images_json AS BLOB))) FROM comm_messages WHERE author_id=?1),0)
+COALESCE((SELECT SUM(length(CAST(original AS BLOB))+length(CAST(translation AS BLOB))) FROM book_sentence_cards WHERE pilot_id=?1),0)
+COALESCE((SELECT SUM(
   length(CAST(COALESCE(t.prepared,'') AS BLOB))
  +COALESCE((SELECT SUM(length(CAST(body AS BLOB))) FROM paragraphs WHERE text_id=t.id),0)
  +COALESCE((SELECT SUM(length(CAST(s.body AS BLOB))) FROM sentences s JOIN paragraphs p ON p.id=s.paragraph_id WHERE p.text_id=t.id),0)
  +COALESCE((SELECT SUM(length(CAST(original AS BLOB))+length(CAST(translation AS BLOB))) FROM segments WHERE text_id=t.id),0))
  FROM texts t WHERE NOT COALESCE(t.is_public,0) AND t.id IN (SELECT text_id FROM pilot_texts WHERE pilot_id=?1)),0)`

type entry struct {
	bytes int64
	at    time.Time
}

type Meter struct {
	db    *sql.DB
	limit int64
	mu    sync.Mutex
	seen  map[int64]entry
}

func New(db *sql.DB, limit int64) *Meter {
	return &Meter{db: db, limit: limit, seen: map[int64]entry{}}
}

func (m *Meter) Used(ctx context.Context, pilot int64) (int64, error) {
	var n int64
	err := m.db.QueryRowContext(ctx, used, pilot).Scan(&n)
	return n, err
}

// Fits — поместится ли ещё size байт. Пересчитываем не чаще раза в минуту, принятое прибавляем сразу.
func (m *Meter) Fits(ctx context.Context, pilot, size int64) (bool, error) {
	m.mu.Lock()
	e, ok := m.seen[pilot]
	m.mu.Unlock()
	if !ok || time.Since(e.at) > time.Minute {
		n, err := m.Used(ctx, pilot)
		if err != nil {
			return false, err
		}
		e = entry{n, time.Now()}
	}
	if e.bytes+size > m.limit {
		m.mu.Lock()
		delete(m.seen, pilot) // удалит лишнее — следующая попытка посчитает заново
		m.mu.Unlock()
		return false, nil
	}
	e.bytes += size
	m.mu.Lock()
	if len(m.seen) > 10_000 {
		clear(m.seen)
	}
	m.seen[pilot] = e
	m.mu.Unlock()
	return true, nil
}
