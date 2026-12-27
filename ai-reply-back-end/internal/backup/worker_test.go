package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWorkerVerifiesDocumentAndLeavesOriginalFiles(t *testing.T) {
	dir, scratch := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", scratch)
	src := filepath.Join(dir, "main.sqlite3")
	db := openSnapshotTestDB(t, src, "mode=rwc&_journal_mode=WAL")
	if _, err := db.Exec("CREATE TABLE records(value TEXT); INSERT INTO records VALUES ('from-wal')"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "previous.db")
	if err := os.WriteFile(old, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var posted []byte
	var downloads int
	w := New(Config{Source: src}, slog.New(slog.DiscardHandler))
	w.bot = localBot(t, func(out http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/getChat":
			io.WriteString(out, privateChatResponse)
		case "/sendDocument":
			file, header, err := r.FormFile("document")
			if err != nil {
				t.Error(err)
				out.WriteHeader(400)
				return
			}
			defer file.Close()
			posted, err = io.ReadAll(file)
			if err != nil || !strings.HasSuffix(header.Filename, ".sqlite3") || !strings.Contains(r.FormValue("caption"), fmt.Sprintf("SHA-256 %x", sha256.Sum256(posted))) {
				t.Error("wrong document or hash")
			}
			fmt.Fprintf(out, `{"ok":true,"result":{"chat":{"id":-123456},"document":{"file_id":"fixture","file_size":%d}}}`, len(posted))
		case "/getFile":
			if r.FormValue("file_id") != "fixture" {
				t.Error("missing attachment ID")
			}
			io.WriteString(out, `{"ok":true,"result":{"file_path":"documents/snapshot.db"}}`)
		case "/download/documents/snapshot.db":
			downloads++
			out.Write(posted)
		default:
			t.Error("unexpected request")
			out.WriteHeader(400)
		}
	})
	if err := w.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	dryRunUploaded := len(posted) > 0
	mu.Unlock()
	if dryRunUploaded {
		t.Fatal("check uploaded a database")
	}
	if err := w.runOnce(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if downloads != 1 {
		t.Fatalf("downloaded %d times", downloads)
	}
	if entries, err := os.ReadDir(scratch); err != nil || len(entries) > 0 {
		t.Fatal("left a temporary copy")
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "keep" {
		t.Fatal("changed old backup")
	}
	received := filepath.Join(dir, "received.db")
	if err := os.WriteFile(received, posted, 0600); err != nil {
		t.Fatal(err)
	}
	for _, conn := range []string{src, received} {
		copyDB := openSnapshotTestDB(t, conn, "mode=ro")
		var value string
		if err := copyDB.QueryRow("SELECT value FROM records").Scan(&value); err != nil || value != "from-wal" {
			t.Fatalf("record missing: %v", err)
		}
	}
}

func TestWorkerRunsImmediatelyAndOnNextTickAfterFailure(t *testing.T) {
	src := filepath.Join(t.TempDir(), "main.db")
	db := openSnapshotTestDB(t, src, "mode=rwc")
	if _, err := db.Exec("CREATE TABLE records(value INTEGER)"); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	w := New(Config{Source: src}, slog.New(slog.NewTextHandler(&logs, nil)))
	attempts := make(chan struct{}, 2)
	w.bot = localBot(t, func(out http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getChat" {
			t.Error("unexpected upload")
		}
		out.WriteHeader(http.StatusForbidden)
		attempts <- struct{}{}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticks := make(chan time.Time, 1)
	done := make(chan struct{})
	go func() { defer close(done); w.run(ctx, ticks) }()
	for i := 0; i < 2; i++ {
		if i > 0 {
			ticks <- time.Now()
		}
		select {
		case <-attempts:
		case <-ctx.Done():
			t.Fatal("missed attempt")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop")
	}
	if !strings.Contains(logs.String(), "SQLite backup failed") || strings.Contains(logs.String(), testBackupToken) {
		t.Error("failure logging")
	}
}

func TestDownloadVerificationRejectsModifiedContent(t *testing.T) {
	bot := localBot(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/getFile" {
			io.WriteString(w, `{"ok":true,"result":{"file_path":"documents/fixture.db"}}`)
			return
		}
		io.WriteString(w, "xyz")
	})
	sum := sha256.Sum256([]byte("abc"))
	if err := bot.verify(t.Context(), "test", 3, sum[:]); err == nil {
		t.Fatal("accepted mismatched download")
	}
}
