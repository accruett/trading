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
// store is nil. Sync itself is covered by the integration test.
func TestRefresh(t *testing.T) {
	ctx := context.Background()
	errKite := errors.New("kite down")

	t.Run("fetch error leaves the tables alone", func(t *testing.T) {
		if err := refresh(ctx, "zerodha", fetchReturns(nil, errKite), nil, discard); !errors.Is(err, errKite) {
			t.Errorf("err = %v, want it to wrap %v", err, errKite)
		}
	})

	t.Run("empty list leaves the tables alone", func(t *testing.T) {
		if err := refresh(ctx, "zerodha", fetchReturns(nil, nil), nil, discard); !errors.Is(err, errEmpty) {
			t.Errorf("err = %v, want errEmpty", err)
		}
	})

	t.Run("nothing kept leaves the tables alone", func(t *testing.T) {
		list := []Instrument{{BrokerToken: "1", Segment: SegmentBseEq}}
		if err := refresh(ctx, "zerodha", fetchReturns(list, nil), nil, discard); !errors.Is(err, errEmpty) {
			t.Errorf("err = %v, want errEmpty", err)
		}
	})
}

func TestKeep(t *testing.T) {
	list := []Instrument{
		{BrokerToken: "1", Segment: SegmentNseEq},
		{BrokerToken: "2", Segment: SegmentBseEq},
		{BrokerToken: "3", Segment: SegmentNseIndex},
		{BrokerToken: "4", Segment: SegmentNseFo},
		{BrokerToken: "5", Segment: SegmentBseIndex},
		{BrokerToken: "6", Segment: SegmentBseFo},
	}
	got := keep(list)
	if len(got) != 2 || got[0].BrokerToken != "1" || got[1].BrokerToken != "3" {
		t.Errorf("keep = %+v, want tokens 1 and 3 (NSE EQ and NSE index)", got)
	}
}
