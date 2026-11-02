package auth

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// RequireUser rejects requests without a valid session with 401
// {"error":"unauthorized"}. Expired sessions and disabled users are filtered
// out by the query itself.
func RequireUser(store sessionStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(cookieName)
		if err != nil || raw == "" {
			abortUnauthorized(c)
			return
		}
		row, err := store.GetSessionUser(c.Request.Context(), hashToken(raw))
		if errors.Is(err, pgx.ErrNoRows) {
			abortUnauthorized(c)
			return
		}
		if err != nil {
			// a DB outage is not a logout: answer 500 so the UI keeps its user
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to check session"})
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

func abortUnauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
}
