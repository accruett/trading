package config

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

// testKeyBytes is a recognisable pattern: 32 × 0xAB.
var testKeyBytes = bytes.Repeat([]byte{0xAB}, 32)

var testKey = base64.StdEncoding.EncodeToString(testKeyBytes)

// setRequiredEnv sets every variable Load* requires, so each test only
// overrides what it is testing. t.Setenv restores the old values afterwards.
func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DB_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SECRETS_KEY", testKey)
}

func TestLoadTraderDefaults(t *testing.T) {
	setRequiredEnv(t)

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
	setRequiredEnv(t)
	// make test-integration exports .env; unset it to see the default.
	// t.Setenv first so the old value is restored afterwards.
	for _, k := range []string{"MARKETD_TICKER_USER_ID", "MARKETD_TICKER_SOURCE"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}

	cfg, err := LoadMarketd()
	if err != nil {
		t.Fatalf("LoadMarketd: %v", err)
	}
	if cfg.NATS.Port != 4222 {
		t.Errorf("NATS.Port = %d, want 4222", cfg.NATS.Port)
	}
	if cfg.TickerUserID != 0 {
		t.Errorf("TickerUserID = %d, want 0 (ticker off)", cfg.TickerUserID)
	}
	if cfg.TickerSource != TickerKite {
		t.Errorf("TickerSource = %q, want %q", cfg.TickerSource, TickerKite)
	}
}

func TestLoadMarketdTickerSource(t *testing.T) {
	tests := []struct {
		env, source string
		wantErr     bool
	}{
		{"dev", "sim", false},
		{"dev", "kite", false},
		{"prod", "kite", false},
		{"prod", "sim", true},
		{"dev", "fake", true},
	}
	for _, tt := range tests {
		t.Run(tt.env+"/"+tt.source, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("APP_ENV", tt.env)
			t.Setenv("MARKETD_TICKER_SOURCE", tt.source)

			cfg, err := LoadMarketd()
			if (err != nil) != tt.wantErr {
				t.Fatalf("LoadMarketd: err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && cfg.TickerSource != tt.source {
				t.Errorf("TickerSource = %q, want %q", cfg.TickerSource, tt.source)
			}
		})
	}
}

func TestLoadMarketdUserID(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("MARKETD_TICKER_USER_ID", "42")

	cfg, err := LoadMarketd()
	if err != nil {
		t.Fatalf("LoadMarketd: %v", err)
	}
	if cfg.TickerUserID != 42 {
		t.Errorf("TickerUserID = %d, want 42", cfg.TickerUserID)
	}
}

func TestLoadMarketdRejectsNegativeUserID(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("MARKETD_TICKER_USER_ID", "-1")

	if _, err := LoadMarketd(); err == nil {
		t.Error("LoadMarketd with MARKETD_TICKER_USER_ID=-1: no error")
	}
}

func TestLoadRequiresDBURL(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("DB_URL", "")
	if _, err := LoadTrader(); err == nil || !strings.Contains(err.Error(), "DB_URL") {
		t.Fatalf("err = %v, want an error about DB_URL", err)
	}
}

func TestLoadRejectsBadEnv(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("APP_ENV", "staging")
	if _, err := LoadTrader(); err == nil || !strings.Contains(err.Error(), "APP_ENV") {
		t.Fatalf("err = %v, want an error about APP_ENV", err)
	}
}

func TestLoadRejectsZeroMaxConns(t *testing.T) {
	setRequiredEnv(t)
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

func TestSecretsKey(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr string // "" = success
	}{
		{"valid", testKey, ""},
		{"bad base64", "not base64!!", "SecretsKey"},
		{"too short", base64.StdEncoding.EncodeToString(make([]byte, 16)), "SecretsKey"},
		{"too long", base64.StdEncoding.EncodeToString(make([]byte, 33)), "SecretsKey"},
		{"empty", "", "SECRETS_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("SECRETS_KEY", tt.value)

			cfg, err := LoadTrader()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				if tt.value != "" && strings.Contains(err.Error(), tt.value) {
					t.Errorf("err echoes the input value: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadTrader: %v", err)
			}
			if !bytes.Equal(cfg.SecretsKey.Key()[:], testKeyBytes) {
				t.Errorf("Key() = %x, want %x", cfg.SecretsKey.Key()[:], testKeyBytes)
			}
		})
	}
}

func TestSecretsKeyRequired(t *testing.T) {
	setRequiredEnv(t)
	// t.Setenv in the helper restores the variable after the test.
	if err := os.Unsetenv("SECRETS_KEY"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMarketd(); err == nil || !strings.Contains(err.Error(), "SECRETS_KEY") {
		t.Fatalf("err = %v, want an error about SECRETS_KEY", err)
	}
}

func TestSecretsKeyRedacted(t *testing.T) {
	setRequiredEnv(t)
	cfg, err := LoadTrader()
	if err != nil {
		t.Fatalf("LoadTrader: %v", err)
	}

	var buf bytes.Buffer
	// Drop the timestamp: its milliseconds could contain "171" and make the test flaky.
	noTime := func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: noTime}))
	log.Info("cfg", "key", cfg.SecretsKey, "cfg", cfg)

	outputs := map[string]string{
		"Sprint":    fmt.Sprint(cfg.SecretsKey),
		"%#v":       fmt.Sprintf("%#v", cfg.SecretsKey),
		"%+v cfg":   fmt.Sprintf("%+v", cfg),
		"slog text": buf.String(),
	}
	for name, out := range outputs {
		// 0xAB prints as "171" in decimal and "ab" in hex.
		for _, leak := range []string{"171", "abab", "ABAB", testKey} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaks the key (%q): %s", name, leak, out)
			}
		}
		if !strings.Contains(out, "[redacted]") {
			t.Errorf("%s: want [redacted], got %s", name, out)
		}
	}

	// %x hex-encodes String()'s result, so it can't contain "[redacted]";
	// it must be the hex of "[redacted]", not of the key.
	if got, want := fmt.Sprintf("%x", cfg.SecretsKey), fmt.Sprintf("%x", "[redacted]"); got != want {
		t.Errorf("%%x = %s, want %s", got, want)
	}
}
