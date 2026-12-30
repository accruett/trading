package macross_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/collection/macross"
	"github.com/accruett/trading/internal/strategy/indicator"
)

const id = 7

// at is 10:m:s on 2026-11-25, a Wednesday with a normal 09:15-15:30 session.
func at(m, s int) time.Time { return time.Date(2026, 11, 25, 10, m, s, 0, config.IST) }

// cacheWith returns a cache holding one 1m candle per close for instrument id,
// the first starting at 10:00.
func cacheWith(closes ...int64) *candle.Cache {
	c := candle.NewCache()
	for i, p := range closes {
		c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
			InstrumentID: id,
			StartAt:      at(i, 0),
			ClosePaise:   p,
		}})
	}
	return c
}

// TestInOut: a cross in the run's direction enters, SMAs on the
// other side exit that same side. An entry carries its stop, 10% from the newest close.
func TestInOut(t *testing.T) {
	// With fast 2 and slow 3, on the 10:04 candle:
	// up:   fast 90 < slow 93.3 on 10:03, then fast 110 > slow 103.3.
	// down: fast 110 > slow 106.7 on 10:03, then fast 90 < slow 96.7.
	up := []int64{100, 100, 90, 90, 130}
	down := []int64{100, 100, 110, 110, 70}
	closed := at(5, 0) // the 10:04 candle has ended
	enter := func(side strategy.Side, stop int64) []strategy.Signal {
		return []strategy.Signal{{InstrumentID: id, Action: strategy.Enter, Side: side, StopPaise: stop, Reason: "SMA cross"}}
	}
	exit := func(side strategy.Side) []strategy.Signal {
		return []strategy.Signal{{InstrumentID: id, Action: strategy.Exit, Side: side, Reason: "SMAs on the wrong side"}}
	}

	tests := []struct {
		name      string
		closes    []int64
		direction strategy.Side
		now       time.Time
		wantIn    []strategy.Signal
		wantOut   []strategy.Signal
	}{
		{"long enters on cross above", up, strategy.Long, closed, enter(strategy.Long, 117), nil},
		{"short enters on cross below", down, strategy.Short, closed, enter(strategy.Short, 77), nil},
		{"long exits on cross below", down, strategy.Long, closed, nil, exit(strategy.Long)},
		{"short exits on cross above", up, strategy.Short, closed, nil, exit(strategy.Short)},
		{"no cross", []int64{100, 100, 100, 100, 100}, strategy.Long, closed, nil, nil},
		{"entry cross on forming candle ignored", up, strategy.Long, at(4, 30), nil, exit(strategy.Long)},
		{"exit cross on forming candle ignored", down, strategy.Long, at(4, 30), nil, nil},
		{"closed newest candle with no newer tick", up, strategy.Long, at(30, 0), enter(strategy.Long, 117), nil},
		{"exit goes on after the cross", append(slices.Clone(down), 70), strategy.Long, at(6, 0), nil, exit(strategy.Long)},
		{"too few candles", up[2:], strategy.Long, closed, nil, nil},
		{"no candles", nil, strategy.Long, closed, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := macross.NewStrategy(macross.Params{
				Timeframe:   candle.TF1m,
				Fast:        2,
				Slow:        3,
				Source:      indicator.Close,
				Direction:   tt.direction,
				StopPercent: 10,
			}, []int64{id}, cacheWith(tt.closes...))
			if err != nil {
				t.Fatalf("NewStrategy() error = %v", err)
			}

			if got := s.In(tt.now, nil); !slices.Equal(got, tt.wantIn) {
				t.Errorf("In() = %v; want %v", got, tt.wantIn)
			}
			if got := s.Out(tt.now, []strategy.Trade{{InstrumentID: id}}); !slices.Equal(got, tt.wantOut) {
				t.Errorf("Out() = %v; want %v", got, tt.wantOut)
			}
		})
	}
}

// TestStopFromClose: the stop is measured from the close, also when the SMAs
// read another price.
func TestStopFromClose(t *testing.T) {
	cache := candle.NewCache()
	for i, open := range []int64{100, 100, 90, 90, 130} { // the opens cross above on the last one
		cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
			InstrumentID: id, StartAt: at(i, 0), OpenPaise: open, ClosePaise: 1000,
		}})
	}
	s, err := macross.NewStrategy(macross.Params{
		Timeframe: candle.TF1m, Fast: 2, Slow: 3, Source: indicator.Open, Direction: strategy.Long, StopPercent: 2,
	}, []int64{id}, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.In(at(5, 0), nil); len(got) != 1 || got[0].StopPaise != 980 {
		t.Errorf("In() = %v; want one signal with a stop of 980", got)
	}
}

// TestOncePerCandle: called every minute, a 5m run enters on a cross only when
// its candle closes: not again until the next close, nor the next morning. The
// exit is given on every call, so a missed one comes again.
func TestOncePerCandle(t *testing.T) {
	cache := candle.NewCache()
	first := time.Date(2026, 11, 25, 15, 5, 0, 0, config.IST)
	for i, p := range []int64{100, 100, 90, 90, 130} { // crosses above on the 15:25 candle
		cache.Set(candle.Message{TimeFrame: candle.TF5m, Candle: candle.Candle{
			InstrumentID: id,
			StartAt:      first.Add(time.Duration(i) * 5 * time.Minute),
			ClosePaise:   p,
		}})
	}
	params := macross.Params{Timeframe: candle.TF5m, Fast: 2, Slow: 3, Source: indicator.Close, Direction: strategy.Long, StopPercent: 2}
	long, err := macross.NewStrategy(params, []int64{id}, cache)
	if err != nil {
		t.Fatal(err)
	}
	params.Direction = strategy.Short // exits on the same SMAs
	short, err := macross.NewStrategy(params, []int64{id}, cache)
	if err != nil {
		t.Fatal(err)
	}
	check := func(now time.Time, wantIn int) {
		t.Helper()
		if got := len(long.In(now, nil)); got != wantIn {
			t.Errorf("In(%s) gave %d signals, want %d", now.Format(time.DateTime), got, wantIn)
		}
		if got := len(short.Out(now, []strategy.Trade{{InstrumentID: id}})); got != 1 {
			t.Errorf("Out(%s) gave %d signals, want 1", now.Format(time.DateTime), got)
		}
	}

	check(time.Date(2026, 11, 25, 15, 30, 0, 0, config.IST), 1)

	open := time.Date(2026, 11, 26, 9, 15, 0, 0, config.IST)
	cache.Set(candle.Message{TimeFrame: candle.TF5m, Candle: candle.Candle{InstrumentID: id, StartAt: open, ClosePaise: 130}})
	for m := 1; m <= 5; m++ {
		check(open.Add(time.Duration(m)*time.Minute), 0)
	}
}

// TestStopFromNewestPrice: the stop is measured from the newest price, where
// the entry fills, not from the close of the candle that crossed.
func TestStopFromNewestPrice(t *testing.T) {
	cache := cacheWith(10000, 10000, 9000, 9000, 13000, 12000) // crosses above on 10:04; 10:05 is forming
	s, err := macross.NewStrategy(macross.Params{
		Timeframe: candle.TF1m, Fast: 2, Slow: 3, Source: indicator.Close, Direction: strategy.Long, StopPercent: 2,
	}, []int64{id}, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.In(at(5, 10), nil); len(got) != 1 || got[0].StopPaise != 11760 {
		t.Errorf("In() = %v; want one signal with a stop of 11760, 2%% below 12000", got)
	}
}

// TestOncePerCross: a trade that came from the cross, open or closed, stops In
// from entering on it again; other trades do not.
func TestOncePerCross(t *testing.T) {
	crossAbove := cacheWith(100, 100, 90, 90, 130) // on the 10:04 candle
	s, err := macross.NewStrategy(macross.Params{
		Timeframe: candle.TF1m, Fast: 2, Slow: 3, Source: indicator.Close, Direction: strategy.Long, StopPercent: 2,
	}, []int64{id}, crossAbove)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		trades []strategy.Trade
		want   int
	}{
		{"no trades", nil, 1},
		{"open, from this cross", []strategy.Trade{{InstrumentID: id, SignalAt: at(5, 1)}}, 0},
		{"open, signal at the close", []strategy.Trade{{InstrumentID: id, SignalAt: at(5, 0)}}, 0},
		{"closed, from this cross", []strategy.Trade{{InstrumentID: id, SignalAt: at(5, 1), ExitedAt: at(5, 20)}}, 0},
		{"from the candle before", []strategy.Trade{{InstrumentID: id, SignalAt: at(4, 59), ExitedAt: at(4, 59)}}, 1},
		{"from an earlier day", []strategy.Trade{{InstrumentID: id, SignalAt: at(5, 1).AddDate(0, 0, -2), ExitedAt: at(1, 0)}}, 1}, // the 24th is a holiday
		{"of another instrument", []strategy.Trade{{InstrumentID: id + 1, SignalAt: at(5, 1)}}, 1},
	}
	for _, tt := range tests {
		if got := s.In(at(5, 30), tt.trades); len(got) != tt.want {
			t.Errorf("%s: In() = %v, want %d signals", tt.name, got, tt.want)
		}
	}
}

func TestValidate(t *testing.T) {
	valid := macross.Params{Fast: 2, Slow: 3, Direction: strategy.Long, StopPercent: 2}

	tests := []struct {
		name    string
		edit    func(*macross.Params)
		wantErr bool
	}{
		{"valid long", func(*macross.Params) {}, false},
		{"valid short", func(p *macross.Params) { p.Direction = strategy.Short }, false},
		{"fast zero", func(p *macross.Params) { p.Fast = 0 }, true},
		{"slow equal to fast", func(p *macross.Params) { p.Slow = 2 }, true},
		{"slow shorter than fast", func(p *macross.Params) { p.Fast, p.Slow = 3, 2 }, true},
		{"no direction", func(p *macross.Params) { p.Direction = "" }, true},
		{"unknown source", func(p *macross.Params) { p.Source = 99 }, true},
		{"negative source", func(p *macross.Params) { p.Source = -1 }, true},
		{"unknown direction", func(p *macross.Params) { p.Direction = "sideways" }, true},
		{"no stop", func(p *macross.Params) { p.StopPercent = 0 }, true},
		{"smallest stop", func(p *macross.Params) { p.StopPercent = 1 }, false},
		{"largest stop", func(p *macross.Params) { p.StopPercent = 50 }, false},
		{"stop too large", func(p *macross.Params) { p.StopPercent = 51 }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := valid
			tt.edit(&p)
			if err := p.Validate(); (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v; want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewStrategyRejectsInvalidParams(t *testing.T) {
	s, err := macross.NewStrategy(macross.Params{Fast: 3, Slow: 2, Direction: strategy.Long, StopPercent: 2}, []int64{id}, candle.NewCache())
	if err == nil || s != nil {
		t.Errorf("NewStrategy() = %v, %v; want nil and an error", s, err)
	}
}

func TestFactory(t *testing.T) {
	valid := macross.Params{
		Timeframe:   candle.TF1m,
		Fast:        2,
		Slow:        3,
		Source:      indicator.Close,
		Direction:   strategy.Long,
		StopPercent: 2,
	}
	invalid := valid
	invalid.Slow = valid.Fast

	tests := []struct {
		name    string
		params  json.RawMessage
		wantErr bool
	}{
		{"valid params", mustJSON(t, valid), false},
		{"invalid params", mustJSON(t, invalid), true},
		{"not JSON", json.RawMessage(`{`), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := macross.Factory(tt.params, []int64{id}, candle.NewCache())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Factory() error = %v; wantErr %v", err, tt.wantErr)
			}
			if _, ok := s.(*macross.Strategy); !tt.wantErr && !ok {
				t.Errorf("Factory() = %T; want *macross.Strategy", s)
			}
		})
	}
}

// TestOutTrades: Out exits only the open trades it is given.
func TestOutTrades(t *testing.T) {
	params := macross.Params{Timeframe: candle.TF1m, Fast: 2, Slow: 3, Source: indicator.Close, Direction: strategy.Long, StopPercent: 2}
	crossBelow := cacheWith(100, 100, 110, 110, 70)
	s, err := macross.NewStrategy(params, []int64{id}, crossBelow)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Out(at(5, 0), nil); got != nil {
		t.Errorf("Out(no trades) = %v; want none", got)
	}
	closed := strategy.Trade{InstrumentID: id, ExitedAt: at(4, 0)}
	if got := s.Out(at(5, 0), []strategy.Trade{closed}); got != nil {
		t.Errorf("Out(closed trade) = %v; want none", got)
	}
	if got := s.Out(at(5, 0), []strategy.Trade{closed, {InstrumentID: id + 1}, {InstrumentID: id}}); len(got) != 1 || got[0].InstrumentID != id {
		t.Errorf("Out() = %v; want one signal, for instrument %d", got, id)
	}
}

// TestFactoryInstruments: the strategy trades the instruments passed to
// Factory, never any named in the params JSON.
func TestFactoryInstruments(t *testing.T) {
	params := mustJSON(t, map[string]any{
		"InstrumentIDs": []int64{id + 1},
		"Timeframe":     candle.TF1m,
		"Fast":          2,
		"Slow":          3,
		"Source":        indicator.Close,
		"Direction":     strategy.Long,
		"StopPercent":   2,
	})
	crossAbove := cacheWith(100, 100, 90, 90, 130)

	s, err := macross.Factory(params, []int64{id}, crossAbove)
	if err != nil {
		t.Fatalf("Factory() error = %v", err)
	}
	if got := s.In(at(5, 0), nil); len(got) != 1 || got[0].InstrumentID != id {
		t.Errorf("In() = %v; want one signal, for instrument %d", got, id)
	}
}

// TestDefinition keeps the form fields and Params in step: every Params field
// has one form field, and the defaults alone make a valid strategy.
func TestDefinition(t *testing.T) {
	defaults := map[string]any{}
	for _, f := range macross.Definition.Fields {
		defaults[f.Name] = f.Default
		hasDefault := slices.ContainsFunc(f.Options, func(o strategy.Option) bool { return o.Value == f.Default })
		if f.Type == strategy.Select && !hasDefault {
			t.Errorf("field %s: default %v is not one of its options", f.Name, f.Default)
		}
	}

	params := reflect.TypeFor[macross.Params]()
	for i := range params.NumField() {
		if name := params.Field(i).Name; defaults[name] == nil {
			t.Errorf("Params.%s has no form field", name)
		}
	}

	raw := mustJSON(t, defaults)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&macross.Params{}); err != nil {
		t.Errorf("defaults do not fit Params: %v", err)
	}
	if _, err := macross.Definition.Factory(raw, []int64{id}, candle.NewCache()); err != nil {
		t.Errorf("Factory(defaults) error = %v", err)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return b
}

// TestGetBackdatedCandleCount: the longer SMA plus two, in the run's own
// timeframe only.
func TestGetBackdatedCandleCount(t *testing.T) {
	params := macross.Params{Timeframe: candle.TF1m, Fast: 2, Slow: 3, Source: indicator.Close, Direction: strategy.Long, StopPercent: 2}
	s, err := macross.NewStrategy(params, []int64{id}, candle.NewCache())
	if err != nil {
		t.Fatal(err)
	}
	got := s.GetBackdatedCandleCount()
	if len(got) != 1 || got[candle.TF1m] != 5 {
		t.Errorf("GetBackdatedCandleCount() = %v, want 5 candles of 1m only", got)
	}
}
