package strategy

import "testing"

func TestFillPaise(t *testing.T) {
	tests := []struct {
		name       string
		price, bps int64
		buy        bool
		want       int64
	}{
		{"buy pays more", 100000, 5, true, 100050},
		{"sell gets less", 100000, 5, false, 99950},
		{"a fraction rounds against the buyer", 100100, 5, true, 100151}, // 50.05
		{"and against the seller", 100100, 5, false, 100049},
		{"none", 100100, 0, true, 100100},
		{"a sell never gets nothing", 1, 5, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FillPaise(tt.price, tt.bps, tt.buy); got != tt.want {
				t.Errorf("FillPaise() = %d, want %d", got, tt.want)
			}
		})
	}
}
