package backup

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/mattn/go-sqlite3"
)

// snapshot writes a new standalone SQLite file in the caller's private directory.
// The caller owns that directory even on failure.
func snapshot(ctx context.Context, source, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("backup source missing or empty")
	}
	if err := copySnapshot(ctx, source, destination); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}

	// Reopen only the finished file. No WAL or shared memory will be consulted.
	db, err := sql.Open("sqlite3", sqliteURI(destination)+"?mode=ro&immutable=1")
	if err != nil {
		return errors.New("cannot open snapshot for verification")
	}
	defer db.Close()
	var result string
	err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || result != "ok" {
		// SQLite diagnostics can contain schema names and row data.
		return errors.New("snapshot failed SQLite integrity check")
	}
	return nil
}

func sqliteURI(path string) string {
	return "file:" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
}

func copySnapshot(ctx context.Context, source, destination string) (err error) {
	driver := &sqlite3.SQLiteDriver{}
	src, err := driver.Open(sqliteURI(source) + "?mode=ro&_busy_timeout=250")
	if err != nil {
		return errors.New("cannot open backup source")
	}
	defer src.Close()

	// Pin one WAL snapshot until src.Close. Otherwise concurrent commits can
	// restart an incremental backup on every step.
	reader := src.(*sqlite3.SQLiteConn)
	if _, err := reader.ExecContext(ctx, "BEGIN; SELECT 1 FROM sqlite_schema LIMIT 1", nil); err != nil {
		return errors.New("cannot read backup source")
	}
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil || f.Close() != nil {
		return errors.New("cannot create new snapshot file")
	}
	dst, err := driver.Open(sqliteURI(destination) + "?mode=rw&_busy_timeout=250")
	if err != nil {
		return errors.New("cannot open snapshot for writing")
	}
	defer dst.Close()
	b, err := dst.(*sqlite3.SQLiteConn).Backup("main", reader, "main")
	if err != nil {
		return errors.New("cannot start SQLite backup")
	}
	defer func() {
		if finishErr := b.Finish(); finishErr != nil && err == nil {
			err = errors.New("cannot finish SQLite backup")
		}
	}()
	for stalls := 0; stalls < 10; {
		if err := ctx.Err(); err != nil {
			return err
		}
		before := b.Remaining()
		done, err := b.Step(256)
		if err != nil {
			return errors.New("cannot copy SQLite pages")
		}
		if done {
			return nil
		}
		// go-sqlite3 also returns (false, nil) on SQLITE_BUSY/SQLITE_LOCKED.
		if b.Remaining() != before {
			stalls = 0
			continue
		}
		stalls++
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	return errors.New("SQLite backup remained busy")
}
