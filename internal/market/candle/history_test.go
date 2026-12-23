package candle

import (
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

// TestDayParts: parts reach the size and go on to the end of their day.
func TestDayParts(t *testing.T) {
	days := func(perDay ...int) (out []Message) {
		for i, n := range perDay {
			open := time.Date(2026, 12, 1+i, 9, 15, 0, 0, config.IST)
			for m := range n {
				out = append(out, Message{Candle: Candle{StartAt: open.Add(time.Duration(m) * time.Minute)}})
			}
		}
		return out
	}
	tests := []struct {
		name     string
		messages []Message
		want     []int // sizes of the parts of at least 4
	}{
		{"none", nil, nil},
		{"less than one part", days(2, 1), []int{3}},
		{"a day longer than a part", days(6, 2), []int{6, 2}},
		{"several days in a part", days(3, 3, 3), []int{6, 3}},
		{"exactly a part", days(4, 4), []int{4, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []int
			var joined []Message
			for _, part := range dayParts(tt.messages, 4) {
				got = append(got, len(part))
				joined = append(joined, part...)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("part sizes = %v, want %v", got, tt.want)
			}
			if !slices.Equal(joined, tt.messages) {
				t.Error("the parts together are not the messages")
			}
		})
	}
}
