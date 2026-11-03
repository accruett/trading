package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
)

// UserLookup is the part of *db.Queries that RequireUser needs.
type UserLookup interface {
	GetSessionUser(ctx context.Context, tokenHash []byte) (db.GetSessionUserRow, error)
}

// RequireUser rejects requests without a valid session with 401
// {"error":"unauthorized"}. Expired sessions and disabled users are filtered
// out by the query itself.
func RequireUser(store UserLookup) gin.HandlerFunc {
	return RequireUserOr(store, func(c *gin.Context, err error) {
		if err != nil {
			// a DB outage is not a logout: answer 500 so the UI keeps its user
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check session"})
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	})
}

// RequireUserOr is RequireUser for browser navigations, where a JSON error
// would end up on screen: fail writes the response instead (e.g. a redirect).
// err is nil when there is no valid session and set when the lookup failed.
// The request is aborted after fail.
func RequireUserOr(store UserLookup, fail func(c *gin.Context, err error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(cookieName)
		if err != nil || raw == "" {
			fail(c, nil)
			c.Abort()
			return
		}
		row, err := store.GetSessionUser(c.Request.Context(), hashToken(raw))
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, nil)
			c.Abort()
			return
		}
		if err != nil {
			fail(c, err)
			c.Abort()
			return
		}
		c.Set(userKey, User{ID: row.ID, Email: row.Email, Name: row.Name})
		c.Next()
	}
}

// CurrentUser returns the user set by RequireUser. It panics if the route is
// not behind RequireUser, which is a wiring bug.
func CurrentUser(c *gin.Context) User {
	return c.MustGet(userKey).(User)
}

// CrossOrigin rejects cross-site state-changing requests (POST, PUT, DELETE,
// ...) with 403, using the browser's Sec-Fetch-Site / Origin headers. Together
// with the SameSite=Lax session cookie this is the CSRF defence.
func CrossOrigin() gin.HandlerFunc {
	cop := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if err := cop.Check(c.Request); err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-origin request rejected"})
			return
		}
		c.Next()
	}
}
