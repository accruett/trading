// Package config loads typed configuration from environment variables
// (and an optional .env file for local development).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	_ "time/tzdata" // embed the tz database so IST works even on hosts without tzdata

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// IST is the exchange timezone (NSE/BSE). Storage is always UTC; use IST for
// market-hour logic and scheduling only.
var IST = mustLoadLocation("Asia/Kolkata")

// Common is shared by every binary.
type Common struct {
	Env string `env:"APP_ENV" envDefault:"dev"` // dev | prod
	Log Log
	DB  DB
}

// Log configures the slog logger.
type Log struct {
	Level  string `env:"LOG_LEVEL" envDefault:"info"`  // debug | info | warn | error
	Format string `env:"LOG_FORMAT" envDefault:"json"` // json | text
}

// DB configures the Postgres connection pool.
type DB struct {
	URL      string `env:"DB_URL,required,notEmpty"`
	MaxConns int32  `env:"DB_MAX_CONNS" envDefault:"20"`
}

// NATSServer configures the NATS server embedded in marketd.
type NATSServer struct {
	Host     string `env:"NATS_HOST" envDefault:"127.0.0.1"`
	Port     int    `env:"NATS_PORT" envDefault:"4222"`
	StoreDir string `env:"NATS_STORE_DIR" envDefault:"./data/nats"`
}

// Marketd is the config for the market-data binary.
type Marketd struct {
	Common
	HealthAddr string `env:"MARKETD_HEALTH_ADDR" envDefault:":8081"`
	NATS       NATSServer
}

// Trader is the config for the trader binary.
type Trader struct {
	Common
	HTTPAddr string `env:"HTTP_ADDR" envDefault:":8080"`
	NATSURL  string `env:"NATS_URL" envDefault:"nats://127.0.0.1:4222"` // NATS hosted by marketd
}

// LoadMarketd reads the marketd config from the environment.
func LoadMarketd() (Marketd, error) {
	var cfg Marketd
	if err := load(&cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}

// LoadTrader reads the trader config from the environment.
func LoadTrader() (Trader, error) {
	var cfg Trader
	if err := load(&cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}

// IsProd reports whether APP_ENV is prod.
func (c Common) IsProd() bool {
	return c.Env == "prod"
}

// validate checks values that env tags cannot express.
// (LOG_LEVEL and LOG_FORMAT are checked by logger.New.)
func (c Common) validate() error {
	if c.Env != "dev" && c.Env != "prod" {
		return fmt.Errorf("APP_ENV must be dev or prod, got %q", c.Env)
	}
	if c.DB.MaxConns < 1 {
		return fmt.Errorf("DB_MAX_CONNS must be >= 1, got %d", c.DB.MaxConns)
	}
	return nil
}

// load reads .env (if present) and parses the environment into cfg (a pointer).
func load(cfg any) error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}
	if err := env.Parse(cfg); err != nil {
		return fmt.Errorf("parse env: %w", err)
	}
	return nil
}

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("load location %s: %v", name, err))
	}
	return loc
}
