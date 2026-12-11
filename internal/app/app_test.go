package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"2L1nk/internal/config"
	"2L1nk/internal/gate"
	"2L1nk/internal/utils"
)

// After Stop the DB files must be released, so --tempserver can wipe them
// (on Windows a file still open by SQLite cannot be deleted).
func TestStopReleasesDBForWipe(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t.db")
	g, err := gate.New(0)
	if err != nil {
		t.Fatal(err)
	}
	a := New(&config.Config{Port: 0, DBPath: dbPath}, g, "", true)
	go a.Start()
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	for _, p := range []string{dbPath, dbPath + "-shm", dbPath + "-wal"} {
		if err := utils.SecureDelete(p); err != nil {
			t.Fatalf("wipe %s: %v", p, err)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", p)
		}
	}
}
