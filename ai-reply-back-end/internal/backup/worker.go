// Package backup sends verified, standalone snapshots of the main SQLite database.
package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Worker struct {
	source string
	bot    *telegram
	log    *slog.Logger
}

func New(cfg Config, log *slog.Logger) *Worker {
	return &Worker{source: cfg.Source, bot: newTelegram(cfg), log: log}
}

// Check exercises all the read-only steps without publishing a document.
func (w *Worker) Check(ctx context.Context) error {
	return w.runOnce(ctx, false)
}

// Run takes a snapshot immediately and then every hour. The synchronous loop
// prevents overlapping snapshots, even during rate limiting or slow uploads.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	w.run(ctx, ticker.C)
}

func (w *Worker) run(ctx context.Context, ticks <-chan time.Time) {
	for ctx.Err() == nil {
		if err := w.runOnce(ctx, true); err != nil && ctx.Err() == nil {
			w.log.Error("SQLite backup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
	}
}

func (w *Worker) runOnce(parent context.Context, upload bool) error {
	ctx, cancel := context.WithTimeout(parent, 45*time.Minute)
	defer cancel()

	dir, err := os.MkdirTemp("", "aireply-backup-*")
	if err != nil {
		return errors.New("cannot create private snapshot directory")
	}
	// Only this run's private scratch directory, never the source volume.
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			w.log.Warn("cannot clear temporary snapshot directory")
		}
	}()

	ext := ".db"
	if strings.EqualFold(filepath.Ext(w.source), ".sqlite3") {
		ext = ".sqlite3"
	}
	start := time.Now().UTC()
	name := "aireply-" + start.Format("20060102T150405Z") + ext
	path := filepath.Join(dir, name)
	copyCtx, stopCopy := context.WithTimeout(ctx, 5*time.Minute)
	err = snapshot(copyCtx, w.source, path)
	stopCopy()
	if err != nil {
		return err
	}
	if !upload {
		return w.bot.checkChat(ctx)
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open verified snapshot")
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil || size == 0 {
		return errors.New("cannot read verified snapshot")
	}
	caption := fmt.Sprintf("AI Reply · Основная база · %s UTC\n%d байт\nSHA-256 %x",
		start.Format("02.01.2006 15:04:05"), size, hash.Sum(nil))
	fileID, err := w.bot.send(ctx, f, name, caption, size)
	if err != nil {
		return err
	}
	// Telegram's hosted getFile API only allows downloads up to 20 MB.
	verify := size <= 20_000_000 && fileID != ""
	if verify {
		if err := w.bot.verify(ctx, fileID, size, hash.Sum(nil)); err != nil {
			return fmt.Errorf("document delivered but download verification failed: %w", err)
		}
	}
	w.log.Info("SQLite backup delivered to Telegram", "file", name, "bytes", size, "download_verified", verify)
	return nil
}
