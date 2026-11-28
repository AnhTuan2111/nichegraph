// Command nichegraph is the program that runs on the person's machine (issue #1). For now it opens, and if needed
// creates and migrates, the local database; the web app and Runs are added by the issues that build them.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AnhTuan2111/nichegraph/internal/store"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		slog.Error("nichegraph stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	defaultPath, err := store.DefaultPath()
	if err != nil {
		return err
	}

	flags := flag.NewFlagSet("nichegraph", flag.ContinueOnError)
	dbPath := flags.String("db", defaultPath, "path of the SQLite database")

	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("reading the command line: %w", err)
	}

	path, err := filepath.Abs(*dbPath)
	if err != nil {
		return fmt.Errorf("resolving the database path: %w", err)
	}

	s, err := store.Open(ctx, path)
	if err != nil {
		return err
	}

	slog.Info("database ready", slog.String("path", path))

	return s.Close()
}
