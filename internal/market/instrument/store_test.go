package instrument

import (
	"testing"
	"time"
)

func TestDedup(t *testing.T) {
	exp := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	a := Instrument{BrokerToken: "1", Segment: SegmentNseEq, ExchangeToken: 10}
	aAgain := Instrument{BrokerToken: "2", Segment: SegmentNseEq, ExchangeToken: 10}
	bse := Instrument{BrokerToken: "3", Segment: SegmentBseEq, ExchangeToken: 10}              // other segment
	fut := Instrument{BrokerToken: "4", Segment: SegmentNseFo, ExchangeToken: 10, Expiry: exp} // has expiry
	futNext := Instrument{BrokerToken: "5", Segment: SegmentNseFo, ExchangeToken: 10, Expiry: exp.AddDate(0, 1, 0)}

	kept, dups := dedup([]Instrument{a, aAgain, bse, fut, futNext})

	wantKept := []string{"1", "3", "4", "5"}
	if len(kept) != len(wantKept) {
		t.Fatalf("kept %d, want %d: %+v", len(kept), len(wantKept), kept)
	}
	for i, tok := range wantKept {
		if kept[i].BrokerToken != tok {
			t.Errorf("kept[%d] = %s, want %s", i, kept[i].BrokerToken, tok)
		}
	}
	if len(dups) != 1 || dups[0].BrokerToken != "2" {
		t.Errorf("dups = %+v, want only token 2", dups)
	}
}
