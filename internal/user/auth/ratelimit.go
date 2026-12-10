package auth

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const (
	// loginBurst attempts are allowed at once from one IP, then one more
	// every loginEvery.
	loginBurst = 5
	loginEvery = 12 * time.Second

	// pruneEvery is how often allow drops the IPs whose limiter has refilled.
	pruneEvery = 10 * time.Minute
)

// loginLimiter caps login attempts per client IP, in memory: a restart
// forgets the counts, which is fine for slowing down password guessing.
type loginLimiter struct {
	mu         sync.Mutex
	byIP       map[string]*rate.Limiter
	lastPruned time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{byIP: make(map[string]*rate.Limiter), lastPruned: time.Now()}
}

// allow reports whether ip may try to log in at now, using up one attempt.
func (l *loginLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastPruned) >= pruneEvery {
		l.prune(now)
	}
	lim, ok := l.byIP[ip]
	if !ok {
		lim = rate.NewLimiter(rate.Every(loginEvery), loginBurst)
		l.byIP[ip] = lim
	}
	return lim.AllowN(now, 1)
}

// prune drops every IP whose limiter has refilled to a full burst: a new
// limiter would be the same, so forgetting it changes nothing. l.mu is held.
func (l *loginLimiter) prune(now time.Time) {
	for ip, lim := range l.byIP {
		if lim.TokensAt(now) >= loginBurst {
			delete(l.byIP, ip)
		}
	}
	l.lastPruned = now
}

// middleware answers 429 when the client's IP has used up its attempts.
func (l *loginLimiter) middleware(c *gin.Context) {
	if !l.allow(c.ClientIP(), time.Now()) {
		c.Header("Retry-After", "12") // seconds: loginEvery
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts, try again shortly"})
		return
	}
	c.Next()
}
