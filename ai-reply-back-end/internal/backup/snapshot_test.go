package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openSnapshotTestDB(t *testing.T, path, query string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", sqliteURI(path)+"?"+query)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSnapshotIncludesCommittedWALAndPreservesRowIDs(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source ?#%.db")
	destination := filepath.Join(t.TempDir(), "backup.sqlite3")
	db := openSnapshotTestDB(t, source, "mode=rwc&_journal_mode=WAL")
	// A multi-step backup with all changes still in WAL.
	if _, err := db.Exec(`
		PRAGMA wal_autocheckpoint=0;
		CREATE TABLE items (value TEXT, payload BLOB);
		INSERT INTO items(rowid, value, payload) VALUES (42, 'committed', zeroblob(2097152));
	`); err != nil {
		t.Fatal(err)
	}
	if wal, err := os.Stat(source + "-wal"); err != nil || wal.Size() == 0 {
		t.Fatal("expected an uncheckpointed WAL")
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE items SET value = 'pending'"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := snapshot(ctx, source, destination); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(destination); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("expected a private snapshot")
	}
	copyDB := openSnapshotTestDB(t, destination, "mode=ro&immutable=1")
	for connection, want := range map[*sql.DB]string{db: "pending", copyDB: "committed"} {
		var got string
		if err := connection.QueryRow("SELECT value FROM items WHERE rowid=42 AND length(payload)=2097152").Scan(&got); err != nil || got != want {
			t.Fatalf("got %q, err=%v, want %q", got, err, want)
		}
	}
}

func TestSnapshotNeverOverwritesFiles(t *testing.T) {
	dir := t.TempDir()
	source, existing := filepath.Join(dir, "live.db"), filepath.Join(dir, "previous.db")
	db := openSnapshotTestDB(t, source, "mode=rwc")
	if _, err := db.Exec("CREATE TABLE keep (value TEXT); INSERT INTO keep VALUES ('unchanged')"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{source, existing} {
		if err := snapshot(t.Context(), source, dest); err == nil {
			t.Fatal("accepted an existing destination")
		}
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "previous" {
		t.Fatal("previous file changed")
	}
	var value string
	if err := db.QueryRow("SELECT value FROM keep").Scan(&value); err != nil || value != "unchanged" {
		t.Fatal("source changed")
	}
}

func TestSnapshotRejectsInvalidSource(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	destination := filepath.Join(dir, "copy.db")
	if err := snapshot(t.Context(), source, destination); err == nil {
		t.Fatal("accepted missing database")
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("created missing database")
	}
	for _, contents := range []string{"", "not a database"} {
		if err := os.WriteFile(source, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := snapshot(t.Context(), source, destination); err == nil {
			t.Fatal("accepted invalid database")
		}
		if got, err := os.ReadFile(source); err != nil || string(got) != contents {
			t.Fatal("invalid source changed")
		}
	}
}

func TestSnapshotRejectsFailedCheckWithoutLeakingDetails(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	db := openSnapshotTestDB(t, source, "mode=rwc")
	// Deliberately break the synthetic fixture. It still opens and copies,
	// but quick_check reports the table name for the invalid row.
	if _, err := db.Exec(`
		CREATE TABLE private_table (value INTEGER);
		INSERT INTO private_table VALUES (NULL);
		PRAGMA writable_schema=ON;
		UPDATE sqlite_schema SET sql='CREATE TABLE private_table (value INTEGER NOT NULL)'
		WHERE name='private_table';
		PRAGMA writable_schema=RESET;
	`); err != nil {
		t.Fatal(err)
	}
	var detail string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&detail); err != nil || !strings.Contains(detail, "private_table") {
		t.Fatalf("expected a check violation in fixture, got %q, err=%v", detail, err)
	}
	err := snapshot(t.Context(), source, filepath.Join(dir, "copy.db"))
	if err == nil || strings.Contains(err.Error(), "private_table") {
		t.Fatalf("expected sanitized verification error, got %v", err)
	}
}

func TestSnapshotCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := snapshot(ctx, "missing", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("wanted context cancellation, got %v", err)
	}
}
