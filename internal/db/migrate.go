package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver for goose
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// The SQL migrations are compiled into the binary, so a deploy is just the binary.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// ErrSchemaOutdated means migrations are pending; run `trader migrate up`.
var ErrSchemaOutdated = errors.New("database schema is outdated: run `trader migrate up`")

// NewMigrator returns a goose migrator over the embedded migrations. It opens
// its own short-lived connection (separate from the app pool); the caller
// must Close it.
func NewMigrator(dbURL string) (*goose.Provider, error) {
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	conn, err := sql.Open("pgx", dbURL)
	if err != nil {
		return nil, fmt.Errorf("open migration db: %w", err)
	}
	// Postgres advisory lock: concurrent `migrate up` runs wait instead of racing.
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("create migration lock: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, conn, migrations, goose.WithSessionLocker(locker))
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("create migrator: %w", err)
	}
	return p, nil
}

// CheckSchema returns ErrSchemaOutdated if any migration is pending.
// marketd, engine and trader call it at startup: migrating is an explicit deploy step
// (`trader migrate up`), never a side effect of starting a server.
func CheckSchema(ctx context.Context, dbURL string) error {
	m, err := NewMigrator(dbURL)
	if err != nil {
		return err
	}
	defer m.Close()

	pending, err := m.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check pending migrations: %w", err)
	}
	if pending {
		return ErrSchemaOutdated
	}
	return nil
}
