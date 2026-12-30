package strategy

// FillPaise is the price a simulated order gets when the market is at
// pricePaise: worse by slippageBps, rounded up to a whole paisa. A buy pays
// more, a sell gets less.
func FillPaise(pricePaise, slippageBps int64, buy bool) int64 {
	// 10000 basis points are 100%, so the slippage is price * bps / 10000. Go drops
	// the fraction when it divides; adding 9999 first rounds up instead.
	// Example: 100100 paise at 5 bps is 50.05, so (500500 + 9999) / 10000 = 51.
	slippage := (pricePaise*slippageBps + 9999) / 10000
	if buy {
		return pricePaise + slippage
	}
	return max(1, pricePaise-slippage) // never free
}
