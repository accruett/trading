// Package config loads typed config from env vars (and .env in dev). Importing
// it also makes IST the default timezone of the whole process.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"strings"
	"time"

	_ "time/tzdata" // embed the tz database so IST works even on hosts without tzdata

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// IST is the exchange timezone (NSE/BSE) and the default of the whole process
// and of DB sessions; Postgres stores timestamptz as UTC moments. Times parsed
// from text and date columns can still be UTC, so market-hour logic and day
// bucketing convert with In(IST) explicitly.
var IST = mustLoadLocation("Asia/Kolkata")

// Make IST the default for the whole process, whatever the machine's timezone.
func init() { time.Local = IST }

// SecretKey is the 32-byte key used to encrypt stored secrets (broker API
// secrets, access tokens). It is read from base64 and is never printed by
// fmt or slog.
type SecretKey [32]byte

// Secret is a string that never prints: logs and %v show [redacted].
type Secret string

// Common is shared by every binary.
type Common struct {
	Env        string `env:"APP_ENV" envDefault:"dev"` // dev | prod
	Log        Log
	DB         DB
	SecretsKey SecretKey `env:"SECRETS_KEY,required,notEmpty"`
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

// Natsd is the config for the NATS server binary.
type Natsd struct {
	Env      string `env:"APP_ENV" envDefault:"dev"` // dev | prod
	Log      Log
	Host     string `env:"NATS_HOST" envDefault:"127.0.0.1"`
	Port     int    `env:"NATS_PORT" envDefault:"4222"`
	HTTPPort int    `env:"NATS_HTTP_PORT" envDefault:"8222"`
	StoreDir string `env:"NATS_STORE_DIR" envDefault:"./data/nats"`
}

// Marketd is the config for the market-data binary.
type Marketd struct {
	Common
	HealthAddr string `env:"MARKETD_HEALTH_ADDR" envDefault:":8081"`
	NATSURL    string `env:"NATS_URL" envDefault:"nats://127.0.0.1:4222"` // NATS hosted by natsd
}

// Engine is the config for the engine binary.
type Engine struct {
	Common
	HealthAddr string `env:"ENGINE_HEALTH_ADDR" envDefault:":8082"`
	NATSURL    string `env:"NATS_URL" envDefault:"nats://127.0.0.1:4222"` // NATS hosted by natsd
}

// Trader is the config for the trader binary.
type Trader struct {
	Common
	HTTPAddr     string `env:"HTTP_ADDR" envDefault:":8080"`
	NATSURL      string `env:"NATS_URL" envDefault:"nats://127.0.0.1:4222"` // NATS hosted by natsd
	PublicURL    string `env:"PUBLIC_URL"`                                  // the URL browsers use, no trailing slash; empty turns OAuth off
	ClaudeAPIKey Secret `env:"CLAUDE_API_KEY"`                              // Anthropic API key; empty turns the Assistant off
	ClaudeModel  string `env:"CLAUDE_MODEL" envDefault:"claude-opus-5-5"`   // chosen by evals later
}

// LoadNatsd reads the natsd config from the environment.
func LoadNatsd() (Natsd, error) {
	var cfg Natsd
	if err := load(&cfg); err != nil {
		return cfg, err
	}
	if cfg.Env != "dev" && cfg.Env != "prod" {
		return cfg, fmt.Errorf("APP_ENV must be dev or prod, got %q", cfg.Env)
	}

	return cfg, nil
}

// LoadMarketd reads the marketd config from the environment.
func LoadMarketd() (Marketd, error) {
	var cfg Marketd
	if err := load(&cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}

// LoadEngine reads the engine config from the environment.
func LoadEngine() (Engine, error) {
	var cfg Engine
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
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if err := checkPublicURL(cfg.PublicURL, cfg.IsProd()); err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}

// checkPublicURL accepts an empty URL (OAuth off) or just a scheme and host:
// OAuth clients get URLs built from it, so a typo would only show up as a
// failing login. In prod it must be https, which also catches the localhost
// value copied from .env.example.
func checkPublicURL(s string, prod bool) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || s != u.Scheme+"://"+u.Host {
		return fmt.Errorf("PUBLIC_URL must look like https://trade.example.com (no path), got %q", s)
	}
	if prod && u.Scheme != "https" {
		return fmt.Errorf("PUBLIC_URL must be https when APP_ENV=prod, got %q", s)
	}
	return nil
}

// UnmarshalText decodes a base64 key of exactly 32 bytes. caarlos0/env calls
// it automatically because *SecretKey implements encoding.TextUnmarshaler.
func (k *SecretKey) UnmarshalText(text []byte) error {
	b, err := base64.StdEncoding.DecodeString(string(text))
	if err != nil {
		// Don't wrap err or include text: an error must never echo the key.
		return errors.New("secret key: invalid base64")
	}
	if len(b) != len(k) {
		return fmt.Errorf("secret key: want %d bytes, got %d", len(k), len(b))
	}
	copy(k[:], b)
	return nil
}

// Key returns the key in the form crypt.Encrypt/Decrypt take.
func (k *SecretKey) Key() *[32]byte { return (*[32]byte)(k) }

// String hides the key from fmt.
func (SecretKey) String() string { return "[redacted]" }

// GoString hides the key from %#v.
func (SecretKey) GoString() string { return "[redacted]" }

// LogValue hides the key from slog.
func (SecretKey) LogValue() slog.Value { return slog.StringValue("[redacted]") }

func (Secret) String() string { return "[redacted]" }

// GoString hides the value from %#v.
func (Secret) GoString() string { return "[redacted]" }

// LogValue hides the value from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue("[redacted]") }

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
