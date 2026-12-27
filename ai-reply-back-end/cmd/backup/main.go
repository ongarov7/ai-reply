// Command backup runs independently of the API and never initializes or migrates a database.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/aireply/ai-reply-back-end/internal/backup"
)

func main() {
	check := flag.Bool("check", false, "verify the private Telegram destination and create a test snapshot without uploading it")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	cfg, err := backup.FromEnv()
	if err != nil {
		slog.Error("invalid backup configuration", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	worker := backup.New(cfg, slog.Default())
	if *check {
		if err := worker.Check(ctx); err != nil {
			slog.Error("backup check failed", "error", err)
			os.Exit(1)
		}
		slog.Info("private Telegram destination and SQLite snapshot verified, nothing sent")
		return
	}
	worker.Run(ctx)
}
