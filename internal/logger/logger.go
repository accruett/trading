// Package logger builds the process-wide slog logger: every record goes to
// stdout and, once a NATS connection is attached, to the LOGS stream.
package logger

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/accruett/trading/internal/config"
)

// New creates the logger, sets it as slog's default and tags every record
// with the service name and build version.
//
// Records go to stdout in cfg.Format, and to the returned NATSSink always as
// JSON (the format trader reads). The sink buffers records until Attach.
func New(cfg config.Log, service string, version string) (*slog.Logger, *NATSSink, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Level)); err != nil {
		return nil, nil, fmt.Errorf("invalid LOG_LEVEL %q: %w", cfg.Level, err)
	}

	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: timeInIST}

	var stdout slog.Handler
	switch cfg.Format {
	case "json":
		stdout = slog.NewJSONHandler(os.Stdout, opts)
	case "text":
		stdout = slog.NewTextHandler(os.Stdout, opts)
	default:
		return nil, nil, fmt.Errorf("invalid LOG_FORMAT %q", cfg.Format)
	}

	sink := newNATSSink(service, sinkBuffer)
	h := slog.NewMultiHandler(stdout, slog.NewJSONHandler(sink, opts))

	l := slog.New(h).With("service", service, "version", version)
	slog.SetDefault(l)
	return l, sink, nil
}

// timeInIST prints each record's timestamp in IST so logs read in exchange
// time. The offset (+05:30) is kept, so the instant stays unambiguous.
func timeInIST(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.TimeValue(a.Value.Time().In(config.IST))
	}
	return a
}
