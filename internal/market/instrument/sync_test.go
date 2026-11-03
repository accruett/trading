package instrument

import (
	"context"
	"errors"
	"log/slog"
	"testing"
)

func fetchReturns(list []Instrument, err error) Fetcher {
	return func(context.Context) ([]Instrument, error) { return list, err }
}

var discard = slog.New(slog.DiscardHandler)

// TestRefresh covers the cases that stop before the store is touched, so the
// store is nil. Replace itself is covered by the integration test.
func TestRefresh(t *testing.T) {
	ctx := context.Background()
	errKite := errors.New("kite down")

	t.Run("fetch error leaves the table alone", func(t *testing.T) {
		if err := refresh(ctx, fetchReturns(nil, errKite), nil, discard); !errors.Is(err, errKite) {
			t.Errorf("err = %v, want it to wrap %v", err, errKite)
		}
	})

	t.Run("empty list leaves the table alone", func(t *testing.T) {
		if err := refresh(ctx, fetchReturns(nil, nil), nil, discard); !errors.Is(err, errEmpty) {
			t.Errorf("err = %v, want errEmpty", err)
		}
	})
}
