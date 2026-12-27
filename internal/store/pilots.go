package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type Pilot struct {
	ID                int64
	Callsign          string
	DisplayName       string
	PINHash           string
	Accent            string
	Skin              string
	XP                int
	AvatarData        string
	IsGuest           bool
	IsTeacher         bool
	LearningLanguage  string
	InterfaceLanguage string
	City              string
	InRating          bool
	AuthEpoch         int
	CreatedAt         time.Time
}

var Ranks = []struct {
	XP   int
	Name string
}{
	{0, "Кадет"}, {100, "Пилот-стажёр"}, {300, "Мичман"}, {700, "Лейтенант"},
	{1500, "Капитан-лейтенант"}, {3000, "Капитан"}, {6000, "Коммодор"}, {12000, "Адмирал флота"},
}

func RankFor(xp int) (name string, lo int, hi *int) {
	cur := Ranks[0]
	var next *int
	for i, r := range Ranks {
		if xp >= r.XP {
			cur = r
			if i+1 < len(Ranks) {
				v := Ranks[i+1].XP
				next = &v
			} else {
				next = nil
			}
		}
	}
	return cur.Name, cur.XP, next
}

func (d *DB) CountPilots(ctx context.Context) (int, error) {
	var n int
	err := d.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM pilots`).Scan(&n)
	return n, err
}

func (d *DB) CreatePilot(ctx context.Context, p *Pilot) error {
	res, err := d.SQL.ExecContext(ctx, `
		INSERT INTO pilots(callsign, display_name, pin_hash, accent, skin, xp, avatar_data, is_guest, is_teacher,
			learning_language, interface_language, city, in_rating, auth_epoch, github_login, github_ok, github_checked)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,'',0,0)`,
		p.Callsign, p.DisplayName, p.PINHash, p.Accent, p.Skin, p.XP, p.AvatarData, boolInt(p.IsGuest), boolInt(p.IsTeacher),
		p.LearningLanguage, nullDefault(p.InterfaceLanguage, "uk"), p.City, boolInt(p.InRating), p.AuthEpoch)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ErrConflict
		}
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	p.ID = id
	return nil
}

func (d *DB) PilotByID(ctx context.Context, id int64) (*Pilot, error) {
	return scanPilot(d.SQL.QueryRowContext(ctx, pilotSelect+` WHERE id=?`, id))
}

func (d *DB) PilotByCallsign(ctx context.Context, callsign string) (*Pilot, error) {
	return scanPilot(d.SQL.QueryRowContext(ctx, pilotSelect+` WHERE callsign=?`, strings.TrimSpace(callsign)))
}

func (d *DB) CallsignTaken(ctx context.Context, callsign string) (bool, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT callsign FROM pilots`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	want := strings.ToLower(strings.TrimSpace(callsign))
	for rows.Next() {
		var cs string
		if err := rows.Scan(&cs); err != nil {
			return false, err
		}
		if strings.ToLower(strings.TrimSpace(cs)) == want {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (d *DB) ListPilots(ctx context.Context, limit int) ([]Pilot, error) {
	rows, err := d.SQL.QueryContext(ctx, pilotSelect+` ORDER BY xp DESC, id ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectPilots(rows)
}

func (d *DB) UpdatePilot(ctx context.Context, p *Pilot) error {
	_, err := d.SQL.ExecContext(ctx, `
		UPDATE pilots SET display_name=?, pin_hash=?, accent=?, skin=?, xp=?, avatar_data=?,
			learning_language=?, interface_language=?, city=?, in_rating=?, auth_epoch=?
		WHERE id=?`,
		p.DisplayName, p.PINHash, p.Accent, p.Skin, p.XP, p.AvatarData,
		p.LearningLanguage, p.InterfaceLanguage, p.City, boolInt(p.InRating), p.AuthEpoch, p.ID)
	return err
}

func (d *DB) DeletePilot(ctx context.Context, id int64) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Номер стёртого пилота может достаться новому: стираем все его строки.
	tables, err := pilotTables(ctx, tx)
	if err != nil {
		return err
	}
	// «Эфир»: диалоги уходят целиком, из общих комнат — его сообщения и всё, что к ним прикреплено.
	const dms = `(SELECT m.room_id FROM comm_members m JOIN comm_rooms r ON r.id=m.room_id WHERE m.pilot_id=?1 AND r.kind='dm')`
	const said = `(SELECT id FROM comm_messages WHERE author_id=?1 OR room_id IN ` + dms + `)`
	qs := []string{`INSERT INTO comm_events(room_id, message_id, lang, at) SELECT room_id, id, '', strftime('%Y-%m-%d %H:%M:%f','now') FROM comm_messages WHERE author_id=?1 AND room_id NOT IN ` + dms,
		`DELETE FROM comm_reactions WHERE message_id IN ` + said, `DELETE FROM comm_translations WHERE message_id IN ` + said,
		`DELETE FROM comm_reports WHERE message_id IN ` + said, `DELETE FROM comm_files WHERE message_id IN ` + said + ` OR room_id IN ` + dms,
		`DELETE FROM comm_messages WHERE id IN ` + said, `DELETE FROM comm_events WHERE room_id IN ` + dms, `DELETE FROM comm_rooms WHERE id IN ` + dms,
		`DELETE FROM comm_members WHERE room_id NOT IN (SELECT id FROM comm_rooms)`, `DELETE FROM comm_blocks WHERE blocked_id=?1`,
		`DELETE FROM english_list_items WHERE list_id IN (SELECT id FROM english_lists WHERE pilot_id=?)`}
	for _, t := range tables {
		qs = append(qs, `DELETE FROM "`+t+`" WHERE pilot_id=?`)
	}
	qs = append(qs, `DELETE FROM pilots WHERE id=?`)
	for _, q := range qs {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) AddXP(ctx context.Context, pilotID int64, delta int) error {
	_, err := d.SQL.ExecContext(ctx, `UPDATE pilots SET xp = xp + ? WHERE id=?`, delta, pilotID)
	return err
}

const pilotSelect = `SELECT id, callsign, COALESCE(display_name,''), COALESCE(pin_hash,''), COALESCE(accent,'cyan'),
	COALESCE(skin,'spaceship'), COALESCE(xp,0), COALESCE(avatar_data,''), COALESCE(is_guest,0), COALESCE(is_teacher,0),
	COALESCE(learning_language,''), COALESCE(interface_language,'uk'), COALESCE(city,''), COALESCE(in_rating,0),
	COALESCE(auth_epoch,0), COALESCE(created_at, CURRENT_TIMESTAMP) FROM pilots`

func scanPilot(row *sql.Row) (*Pilot, error) {
	var p Pilot
	var guest, teacher, rating int
	var created string
	err := row.Scan(&p.ID, &p.Callsign, &p.DisplayName, &p.PINHash, &p.Accent, &p.Skin, &p.XP, &p.AvatarData,
		&guest, &teacher, &p.LearningLanguage, &p.InterfaceLanguage, &p.City, &rating, &p.AuthEpoch, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.IsGuest, p.IsTeacher, p.InRating = guest != 0, teacher != 0, rating != 0
	if t, e := time.Parse(time.RFC3339Nano, created); e == nil {
		p.CreatedAt = t
	} else if t, e := time.Parse("2006-01-02 15:04:05", created); e == nil {
		p.CreatedAt = t
	}
	return &p, nil
}

func collectPilots(rows *sql.Rows) ([]Pilot, error) {
	var out []Pilot
	for rows.Next() {
		var p Pilot
		var guest, teacher, rating int
		var created string
		if err := rows.Scan(&p.ID, &p.Callsign, &p.DisplayName, &p.PINHash, &p.Accent, &p.Skin, &p.XP, &p.AvatarData,
			&guest, &teacher, &p.LearningLanguage, &p.InterfaceLanguage, &p.City, &rating, &p.AuthEpoch, &created); err != nil {
			return nil, err
		}
		p.IsGuest, p.IsTeacher, p.InRating = guest != 0, teacher != 0, rating != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nullDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func pilotTables(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type='table' AND c.name='pilot_id'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
