package ticker

import (
	"context"
	"testing"
	"time"
)

func TestSimulatedTicks(t *testing.T) {
	tokens := []uint32{408065, 256265}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	last := map[uint32]Tick{}
	counts := map[uint32]int{}
	onTick := func(tk Tick) { // runs on the stream's goroutine only
		if tk.LTPPaise < simTickPaise || tk.LTPPaise%simTickPaise != 0 {
			t.Errorf("token %d: price %d paise is not on the %d-paise grid", tk.Token, tk.LTPPaise, simTickPaise)
		}
		if prev, ok := last[tk.Token]; ok {
			if simIsIndex(tk.Token) {
				if tk.Volume != 0 {
					t.Errorf("index token %d: volume %d, want 0", tk.Token, tk.Volume)
				}
			} else if tk.Volume <= prev.Volume {
				t.Errorf("token %d: volume %d after %d, want it to grow", tk.Token, tk.Volume, prev.Volume)
			}
			// one rounding step on top of the largest move
			limit := float64(prev.LTPPaise)*simMaxMove + simTickPaise
			if d := float64(tk.LTPPaise - prev.LTPPaise); d > limit || d < -limit {
				t.Errorf("token %d: moved %v paise from %d, limit %v", tk.Token, d, prev.LTPPaise, limit)
			}
		}
		if tk.At.Location() != time.UTC {
			t.Errorf("At = %v, want UTC", tk.At)
		}
		last[tk.Token] = tk
		counts[tk.Token]++
		if counts[tokens[0]] >= 20 && counts[tokens[1]] >= 20 {
			cancel()
		}
	}

	done := make(chan error, 1)
	go func() { done <- Simulated(time.Millisecond)(ctx, tokens, onTick) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Simulated returned %v, want nil on cancel", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Simulated did not return after ctx was cancelled")
	}
}

func TestSimStep(t *testing.T) {
	tests := []struct {
		name  string
		price int64
		r     float64
		want  int64
	}{
		{"no move", 100_000, 0, 100_000},
		{"max up", 100_000, 1, 100_050},
		{"max down", 100_000, -1, 99_950},
		{"rounds to grid", 100_000, 0.3, 100_015},
		{"low price moves up", 1_000, 1, 1_005},
		{"low price moves down", 1_000, -1, 995},
		{"floor at one tick", 5, -1, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := simStep(tt.price, tt.r); got != tt.want {
				t.Errorf("simStep(%d, %v) = %d, want %d", tt.price, tt.r, got, tt.want)
			}
		})
	}
}

func TestSimStartPaise(t *testing.T) {
	for _, tok := range []uint32{0, 4900, 408065, 256265, ^uint32(0)} {
		if p := simStartPaise(tok); p < 10_000 || p > 500_000 {
			t.Errorf("simStartPaise(%d) = %d, want ₹100 to ₹5,000", tok, p)
		}
	}
}

func TestSimIsIndex(t *testing.T) {
	tests := []struct {
		token uint32
		want  bool
	}{
		{256265, true},  // NIFTY 50
		{260105, true},  // NIFTY BANK
		{265, true},     // SENSEX
		{408065, false}, // INFY (NSE equity)
	}
	for _, tt := range tests {
		if got := simIsIndex(tt.token); got != tt.want {
			t.Errorf("simIsIndex(%d) = %v, want %v", tt.token, got, tt.want)
		}
	}
}
