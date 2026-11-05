// Package quote keeps the latest live price of each instrument in trader's
// memory, fed by tick messages from NATS (see market/ticker.Subscribe).
// Quotes are never stored: after a restart the cache is empty until the next
// tick arrives.
package quote

import (
	"cmp"
	"slices"
	"sync"

	"github.com/accruett/trading/internal/market/ticker"
)

// Cache holds the latest Tick per instrument token. It is safe for concurrent
// use: the NATS subscription writes, HTTP handlers read.
type Cache struct {
	mu    sync.RWMutex
	ticks map[uint32]ticker.Tick
}

// NewCache returns an empty Cache.
func NewCache() *Cache {
	return &Cache{ticks: make(map[uint32]ticker.Tick)}
}

// Set records t as the latest quote for t.Token, replacing the previous one.
// Ticks arrive in order (one publisher, core NATS keeps per-subject order),
// so the last one set is the newest.
func (c *Cache) Set(t ticker.Tick) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ticks[t.Token] = t
}

// All returns a copy of every latest quote, sorted by token.
func (c *Cache) All() []ticker.Tick {
	c.mu.RLock()
	out := make([]ticker.Tick, 0, len(c.ticks))
	for _, t := range c.ticks {
		out = append(out, t)
	}
	c.mu.RUnlock()

	slices.SortFunc(out, func(a, b ticker.Tick) int { return cmp.Compare(a.Token, b.Token) })
	return out
}
