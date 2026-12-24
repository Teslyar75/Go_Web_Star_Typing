package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func base(t *testing.T, path string, pilots int) {
	t.Helper()
	db, err := Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{"PRAGMA journal_mode=WAL", "CREATE TABLE IF NOT EXISTS pilots(id INTEGER PRIMARY KEY)"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for range pilots {
		if _, err := db.Exec("INSERT INTO pilots DEFAULT VALUES"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	db := filepath.Join(dir, "папка с пробелом", "a.db")
	_ = os.MkdirAll(filepath.Dir(db), 0o700)
	base(t, db, 3)
	k := Keeper{DB: db, Dir: filepath.Join(dir, "копии"), Keep: 2}
	file, err := k.Make(ctx)
	if err != nil {
		t.Fatal(err)
	}
	base(t, db, 2)
	n, old, err := Restore(ctx, file, db)
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if n, err := Verify(ctx, old); n != 5 || err != nil {
		t.Error("прежняя база должна остаться", n, err)
	}
	if n, err := Verify(ctx, db); n != 3 || err != nil {
		t.Error(n, err)
	}
	if n, _, err := Restore(ctx, old, db); n != 5 || err != nil { // обычный файл .db тоже годится
		t.Error(n, err)
	}
}

func TestBadFileChangesNothing(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	db, bad := filepath.Join(dir, "a.db"), filepath.Join(dir, "bad.db")
	base(t, db, 1)
	_ = os.WriteFile(bad, []byte("это не база"), 0o600)
	if _, _, err := Restore(ctx, bad, db); err == nil {
		t.Fatal("испорченный файл принят")
	}
	if n, err := Verify(ctx, db); n != 1 || err != nil {
		t.Error(n, err)
	}
}

func TestOldCopiesAreRemovedAndOthersKept(t *testing.T) {
	dir := t.TempDir()
	k := Keeper{Dir: dir, Keep: 2}
	for _, n := range []string{"star-2026-01-01-040000.db.gz", "star-2026-01-02-040000.db.gz", "star-2026-01-03-040000.db.gz", "моё.db.gz"} {
		_ = os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	if err := k.tidy(); err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadDir(dir)
	if len(all) != 3 || len(k.list()) != 2 || filepath.Base(k.list()[0]) != "star-2026-01-02-040000.db.gz" {
		t.Error(all)
	}
}
