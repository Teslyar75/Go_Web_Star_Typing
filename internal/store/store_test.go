package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOwnerIsolationMigration(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	a := &Pilot{Callsign: "A", DisplayName: "A", Skin: "spaceship", Accent: "cyan", InterfaceLanguage: "uk"}
	b := &Pilot{Callsign: "B", DisplayName: "B", Skin: "spaceship", Accent: "amber", InterfaceLanguage: "uk"}
	if err := db.CreatePilot(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.CreatePilot(ctx, b); err != nil {
		t.Fatal(err)
	}
	doc, err := db.ImportMono(ctx, "Secret", "en", "upload", "Hello. World.", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.OwnerID != a.ID {
		t.Fatalf("owner_id=%d", doc.OwnerID)
	}
	ok, err := db.CanRead(ctx, a.ID, doc.ID)
	if err != nil || !ok {
		t.Fatal("owner cannot read")
	}
	ok, err = db.CanRead(ctx, b.ID, doc.ID)
	if err != nil || ok {
		t.Fatal("foreign pilot can read private text")
	}
	ok, err = db.CanWrite(ctx, b.ID, doc.ID)
	if err != nil || ok {
		t.Fatal("foreign write")
	}
}
