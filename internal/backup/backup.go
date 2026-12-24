// Package backup делает копии базы, проверяет каждую и умеет вернуть базу из копии.
package backup

import (
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

const prefix, suffix = "star-", ".db.gz"

type Keeper struct {
	DB      string // рабочая база
	Dir     string
	Keep    int
	Hour    int
	Command string // куда отправить копию: выполняется с путём к файлу последним аргументом
	last    atomic.Int64
}

// Open — SQLite только для чтения либо обычная.
func Open(path string, readonly bool) (*sql.DB, error) {
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()}
	q := url.Values{"_pragma": {"busy_timeout(30000)"}}
	if readonly {
		q.Set("mode", "ro")
	}
	u.RawQuery = q.Encode()
	return sql.Open("sqlite", u.String())
}

// Verify открывает копию и проверяет её целиком. Возвращает число пилотов.
func Verify(ctx context.Context, path string) (pilots int, err error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := Open(path, true)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var state string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&state); err != nil {
		return 0, err
	}
	if state != "ok" {
		return 0, fmt.Errorf("база повреждена: %s", state)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pilots").Scan(&pilots); err != nil {
		return 0, fmt.Errorf("это не база Star Typing: %w", err)
	}
	return pilots, nil
}

func copyDB(ctx context.Context, from, to string) error {
	db, err := Open(from, false) // VACUUM INTO не меняет источник, но в режиме WAL ему нужен файл -shm
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", to)
	return err
}

// Make: копия на ходу, проверка, сжатие, отправка, уборка старых.
func (k *Keeper) Make(ctx context.Context) (string, error) {
	if _, err := os.Stat(k.DB); err != nil {
		return "", err
	}
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return "", err
	}
	raw := filepath.Join(k.Dir, "new.tmp")
	_ = os.Remove(raw)
	defer os.Remove(raw)
	if err := copyDB(ctx, k.DB, raw); err != nil {
		return "", err
	}
	pilots, err := Verify(ctx, raw)
	if err != nil {
		return "", err
	}
	out := filepath.Join(k.Dir, prefix+time.Now().Format("2006-01-02-150405")+suffix)
	if err := pack(raw, out); err != nil {
		return "", err
	}
	slog.Info("копия базы готова и проверена", "file", out, "pilots", pilots)
	if k.Command != "" {
		args := append(strings.Fields(k.Command), out)
		if msg, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput(); err != nil {
			return out, fmt.Errorf("копия есть, но не отправлена: %w: %s", err, strings.TrimSpace(string(msg)))
		}
	}
	return out, k.tidy()
}

func pack(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".part"
	defer os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	_, err = io.Copy(z, in)
	if err = errors.Join(err, z.Close(), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

func (k *Keeper) list() []string { // от старых к новым; чужие файлы в папке не трогаем
	all, _ := filepath.Glob(filepath.Join(k.Dir, prefix+"????-??-??-??????"+suffix))
	slices.Sort(all)
	return all
}

func (k *Keeper) tidy() error {
	all := k.list()
	var bad error
	for len(all) > k.Keep {
		bad = errors.Join(bad, os.Remove(all[0]))
		all = all[1:]
	}
	return bad
}

// Age — сколько часов последней копии. Нет ни одной — считаем от запуска сервера.
func (k *Keeper) Age() float64 { return time.Since(time.Unix(k.last.Load(), 0)).Hours() }

func (k *Keeper) newest() time.Time {
	if all := k.list(); len(all) > 0 {
		if st, err := os.Stat(all[len(all)-1]); err == nil {
			return st.ModTime()
		}
	}
	return time.Time{}
}

func (k *Keeper) Mark() { // при запуске сервера
	t := k.newest()
	if t.IsZero() {
		t = time.Now()
	}
	k.last.Store(t.Unix())
}

// Run делает копию раз в сутки в назначенный час; пропущенную из-за выключенного сервера — вскоре после запуска.
func (k *Keeper) Run(ctx context.Context) {
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), k.Hour, 0, 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		if now.Sub(k.newest()) > 25*time.Hour {
			next = now.Add(10 * time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		file, err := k.Make(ctx)
		if err != nil {
			slog.Error("копия базы не удалась", "err", err)
		}
		if err == nil {
			k.last.Store(time.Now().Unix())
		} else if file == "" {
			select { // повтор через час, не чаще
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}
}

// Restore ставит базу из копии (.db.gz) или из обычного файла SQLite. Прежняя остаётся рядом. Сервер должен стоять.
func Restore(ctx context.Context, from, db string) (pilots int, old string, err error) {
	next := db + ".next"
	_ = os.Remove(next)
	defer os.Remove(next)
	if strings.HasSuffix(from, ".gz") {
		err = unpack(from, next)
	} else if _, err = Verify(ctx, from); err == nil {
		err = copyDB(ctx, from, next)
	}
	if err != nil {
		return 0, "", err
	}
	if pilots, err = Verify(ctx, next); err != nil {
		return 0, "", err
	}
	if _, err := os.Stat(db); err == nil {
		old = db + ".before-" + time.Now().Format("2006-01-02-150405.000")
		if err := copyDB(ctx, db, old); err != nil {
			return 0, "", fmt.Errorf("прежняя база не сохранена, ничего не изменено: %w", err)
		}
	}
	for _, x := range []string{db + "-wal", db + "-shm"} { // журнал прежней базы к новой не подходит
		if err := os.Remove(x); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, old, err
		}
	}
	return pilots, old, os.Rename(next, db)
}

func unpack(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, z)
	return errors.Join(err, z.Close(), f.Close())
}
