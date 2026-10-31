package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadTraderDefaults(t *testing.T) {
	t.Setenv("DB_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", "dev")

	cfg, err := LoadTrader()
	if err != nil {
		t.Fatalf("LoadTrader: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.DB.MaxConns != 20 {
		t.Errorf("DB.MaxConns = %d, want 20", cfg.DB.MaxConns)
	}
}

func TestLoadMarketdDefaults(t *testing.T) {
	t.Setenv("DB_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", "dev")

	cfg, err := LoadMarketd()
	if err != nil {
		t.Fatalf("LoadMarketd: %v", err)
	}
	if cfg.NATS.Port != 4222 {
		t.Errorf("NATS.Port = %d, want 4222", cfg.NATS.Port)
	}
}

func TestLoadRequiresDBURL(t *testing.T) {
	t.Setenv("DB_URL", "")
	if _, err := LoadTrader(); err == nil || !strings.Contains(err.Error(), "DB_URL") {
		t.Fatalf("err = %v, want an error about DB_URL", err)
	}
}

func TestLoadRejectsBadEnv(t *testing.T) {
	t.Setenv("DB_URL", "postgres://x")
	t.Setenv("APP_ENV", "staging")
	if _, err := LoadTrader(); err == nil || !strings.Contains(err.Error(), "APP_ENV") {
		t.Fatalf("err = %v, want an error about APP_ENV", err)
	}
}

func TestLoadRejectsZeroMaxConns(t *testing.T) {
	t.Setenv("DB_URL", "postgres://x")
	t.Setenv("APP_ENV", "dev")
	t.Setenv("DB_MAX_CONNS", "0")
	if _, err := LoadTrader(); err == nil || !strings.Contains(err.Error(), "DB_MAX_CONNS") {
		t.Fatalf("err = %v, want an error about DB_MAX_CONNS", err)
	}
}

func TestIST(t *testing.T) {
	_, off := time.Date(2026, 1, 1, 9, 15, 0, 0, IST).Zone()
	if off != 5*3600+30*60 {
		t.Errorf("IST offset = %d, want 19800", off)
	}
}
