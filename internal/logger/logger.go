// Package logger builds the process-wide slog logger.
package logger

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/accruett/trading/internal/config"
)

// New creates the logger, sets it as slog's default and tags every record
// with the service name and build version.
func New(cfg config.Log, service string, version string) (*slog.Logger, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Level)); err != nil {
		return nil, fmt.Errorf("invalid LOG_LEVEL %q: %w", cfg.Level, err)
	}

	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: timeInIST}

	var h slog.Handler
	switch cfg.Format {
	case "json":
		h = slog.NewJSONHandler(os.Stdout, opts)
	case "text":
		h = slog.NewTextHandler(os.Stdout, opts)
	default:
		return nil, fmt.Errorf("invalid LOG_FORMAT %q", cfg.Format)
	}

	l := slog.New(h).With("service", service, "version", version)
	slog.SetDefault(l)
	return l, nil
}

// timeInIST prints each record's timestamp in IST so logs read in exchange
// time. The offset (+05:30) is kept, so the instant stays unambiguous.
func timeInIST(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.TimeValue(a.Value.Time().In(config.IST))
	}
	return a
}
