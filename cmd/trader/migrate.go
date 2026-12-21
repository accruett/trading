package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

const migrateUsage = "usage: trader migrate up | down | status"

func runMigrate(ctx context.Context, cfg config.Trader, log *slog.Logger, args []string) error {
	if len(args) != 1 {
		return errors.New(migrateUsage)
	}

	m, err := db.NewMigrator(cfg.DB.URL)
	if err != nil {
		return err
	}
	defer m.Close()

	switch args[0] {
	case "up":
		results, err := m.Up(ctx)
		for _, r := range results {
			log.Info("migration applied", "version", r.Source.Version, "file", r.Source.Path, "duration", r.Duration)
		}
		if err != nil {
			return fmt.Errorf("migrate up: %w", err)
		}
		if len(results) == 0 {
			log.Info("schema already up to date")
		}
		return nil

	case "down":
		if cfg.IsProd() {
			return errors.New("migrate down is disabled when APP_ENV=prod")
		}
		r, err := m.Down(ctx)
		if err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		log.Info("migration rolled back", "version", r.Source.Version, "file", r.Source.Path)
		return nil

	case "status":
		statuses, err := m.Status(ctx)
		if err != nil {
			return fmt.Errorf("migrate status: %w", err)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "VERSION\tSTATE\tAPPLIED AT (IST)\tFILE")
		for _, s := range statuses {
			applied := "-"
			if !s.AppliedAt.IsZero() {
				applied = s.AppliedAt.In(config.IST).Format(time.DateTime)
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", s.Source.Version, s.State, applied, s.Source.Path)
		}
		return w.Flush()

	default:
		return errors.New(migrateUsage)
	}
}
