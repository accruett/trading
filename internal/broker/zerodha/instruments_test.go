package zerodha

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/accruett/trading/internal/market/instrument"
)

// Same header and quoting as the real file. CDS and MCX rows (MCX's index
// included) and NSE rows with a series suffix must be dropped.
const testInstrumentsCSV = `instrument_token,exchange_token,tradingsymbol,name,last_price,expiry,strike,tick_size,lot_size,instrument_type,segment,exchange
  408065,1594,INFY,"INFOSYS",0,,0,0.1,1,EQ,NSE,NSE
  4267265,16669,BAJAJ-AUTO,"BAJAJ AUTO",0,,0,0.5,1,EQ,NSE,NSE
  2928385,11439,656KA30-SG,"SDL KA 6.56% 2030",0,,0,0.01,1,EQ,NSE,NSE
  5116929,19988,FELIX-SM,"FELIX INDUSTRIES",0,,0,0.05,1,EQ,NSE,NSE
  256265,1001,NIFTY 50,"NIFTY 50",0,,0,0,0,EQ,INDICES,NSE
  12345678,48225,NIFTY26NOV24500CE,"NIFTY",0,2026-11-26,24500,0.05,75,CE,NFO-OPT,NFO
  1234567,4823,USDINR26NOVFUT,"USDINR",0,2026-11-26,0,0.0025,1,FUT,CDS-FUT,CDS
  7654321,29880,CRUDEOIL26NOVFUT,"CRUDEOIL",0,2026-11-19,0,1,100,FUT,MCX-FUT,MCX
  294913,1152,MCXCOMPDEX,"MCXCOMPDEX",0,,0,0,0,EQ,INDICES,MCX`

// fakeKiteFile serves body with code for every request.
func fakeKiteFile(t *testing.T, code int, contentType, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchInstruments(t *testing.T) {
	got, err := fetchInstruments(fakeKiteFile(t, http.StatusOK, "text/csv", testInstrumentsCSV))
	if err != nil {
		t.Fatalf("fetchInstruments: %v", err)
	}
	want := []instrument.Instrument{
		{
			BrokerToken: "408065", ExchangeToken: 1594, BrokerSymbol: "INFY", Name: "INFOSYS",
			Segment: instrument.SegmentNseEq, Type: instrument.TypeEq, TickSizePaise: 10, LotSize: 1,
		},
		{
			BrokerToken: "4267265", ExchangeToken: 16669, BrokerSymbol: "BAJAJ-AUTO", Name: "BAJAJ AUTO",
			Segment: instrument.SegmentNseEq, Type: instrument.TypeEq, TickSizePaise: 50, LotSize: 1,
		},
		{
			BrokerToken: "256265", ExchangeToken: 1001, BrokerSymbol: "NIFTY 50", Name: "NIFTY 50",
			Segment: instrument.SegmentNseIndex, Type: instrument.TypeIndex,
		},
		{
			BrokerToken: "12345678", ExchangeToken: 48225, BrokerSymbol: "NIFTY26NOV24500CE", Name: "NIFTY",
			Segment: instrument.SegmentNseFo, Type: instrument.TypeCE, Expiry: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC),
			StrikePaise: 2450000, TickSizePaise: 5, LotSize: 75,
		},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d instruments, want %d (only NSE EQ, the NSE index and NFO): %+v", len(got), len(want), got)
	}
	for i := range want {
		if !got[i].Expiry.Equal(want[i].Expiry) {
			t.Errorf("instrument %d expiry = %s, want %s", i, got[i].Expiry, want[i].Expiry)
		}
		got[i].Expiry = want[i].Expiry // compared above
		if got[i] != want[i] {
			t.Errorf("instrument %d =\n %+v\nwant\n %+v", i, got[i], want[i])
		}
	}
}

func TestFetchInstrumentsError(t *testing.T) {
	body := `{"status":"error","message":"down for maintenance","error_type":"GeneralException"}`
	if _, err := fetchInstruments(fakeKiteFile(t, http.StatusServiceUnavailable, "application/json", body)); err == nil {
		t.Error("fetchInstruments: err = nil, want an error for a 503")
	}
}

func TestHasSeries(t *testing.T) {
	tests := []struct {
		symbol string
		want   bool
	}{
		{"INFY", false},
		{"BAJAJ-AUTO", false},
		{"NAM-INDIA", false},
		{"FELIX-SM", true},
		{"BANKA-BE", true},
		{"656KA30-SG", true},
		{"965SCL25C-N0", true},
	}
	for _, tt := range tests {
		if got := hasSeries(tt.symbol); got != tt.want {
			t.Errorf("hasSeries(%q) = %v, want %v", tt.symbol, got, tt.want)
		}
	}
}

func TestToPaise(t *testing.T) {
	tests := []struct {
		rupees float64
		want   int64
	}{
		{0, 0},
		{0.05, 5},
		{0.1, 10},
		{0.29, 29}, // 28.999999999999996 before rounding
		{1234.5, 123450},
		{24500, 2450000},
	}
	for _, tt := range tests {
		if got := toPaise(tt.rupees); got != tt.want {
			t.Errorf("toPaise(%v) = %d, want %d", tt.rupees, got, tt.want)
		}
	}
}
