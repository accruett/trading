package backtest

import "math"

// The broker's charges for NSE stocks, taxes included, as fractions of the
// traded value unless named otherwise. Its published rates on 2026-12-23.
const (
	exchangeRate = 0.0000307 // NSE transaction charge, buy and sell
	sebiRate     = 0.000001  // 10 rupees per crore, buy and sell
	gstRate      = 0.18      // on brokerage, exchange and SEBI charges

	// Intraday: bought and sold on the same day.
	brokerageRate     = 0.0003  // per order, at most maxBrokeragePaise
	maxBrokeragePaise = 2000    // 20 rupees
	intradaySTTRate   = 0.00025 // sell only
	intradayStampRate = 0.00003 // buy only

	// Delivery: held overnight. It has no brokerage.
	deliverySTTRate   = 0.001   // buy and sell
	deliveryStampRate = 0.00015 // buy only
	depositoryPaise   = 1534    // per sell, GST included
)

// chargesPaise is what the broker, the exchange and the government take
// together from a closed trade that bought for buyPaise and sold for sellPaise.
func chargesPaise(buyPaise, sellPaise int64, intraday bool) int64 {
	buy, sell := float64(buyPaise), float64(sellPaise)
	fees := (buy + sell) * (exchangeRate + sebiRate) // what GST is charged on

	var other float64
	if intraday {
		fees += min(buy*brokerageRate, maxBrokeragePaise) + min(sell*brokerageRate, maxBrokeragePaise)
		other = sell*intradaySTTRate + buy*intradayStampRate
	} else {
		other = (buy+sell)*deliverySTTRate + buy*deliveryStampRate + depositoryPaise
	}
	return int64(math.Round(fees*(1+gstRate) + other))
}
