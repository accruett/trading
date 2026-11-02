package auth

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/password"
)

// handler holds what the auth endpoints need; each method is one endpoint.
type handler struct {
	sessions sessionStore
	users    userStore
	secure   bool // Secure cookie flag; true in prod (HTTPS)
	now      func() time.Time
}

// RegisterRoutes adds /auth/login, /auth/logout and /auth/me to the /api/v1
// group. secure sets the cookie's Secure flag; now is the clock for session
// expiry.
func RegisterRoutes(api *gin.RouterGroup, sessions sessionStore, users userStore, secure bool, now func() time.Time) {
	dummyHash() // pay the one-off bcrypt cost at startup, not on the first login
	h := &handler{sessions: sessions, users: users, secure: secure, now: now}
	g := api.Group("/auth")
	g.POST("/login", h.login)
	g.POST("/logout", RequireUser(sessions), h.logout)
	g.GET("/me", RequireUser(sessions), h.me)
}

// userResponse is the API shape of a user; db.User (with its password hash)
// is never serialised.
type userResponse struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// dummyHash is verified against when the email is unknown, so that case takes
// as long as a wrong password and doesn't reveal which emails exist.
var dummyHash = sync.OnceValue(func() string {
	h, err := password.Hash("dummy-password-for-timing")
	if err != nil {
		panic(err) // only fails for input over 72 bytes; this is a constant
	}
	return h
})

// login checks email and password and starts a new session.
// POST /api/v1/auth/login
func (h *handler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	ctx := c.Request.Context()
	email := strings.ToLower(strings.TrimSpace(req.Email))

	u, err := h.users.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_ = password.Verify(req.Password, dummyHash())
		invalidLogin(c)
		return
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "login failed"})
		return
	}

	// Verify before the disabled check so both take the same time.
	if err := password.Verify(req.Password, u.PasswordHash); err != nil {
		if errors.Is(err, password.ErrFormat) {
			_ = c.Error(err) // corrupt hash in the DB: log it, answer like any failure
		}
		invalidLogin(c)
		return
	}
	if u.DisabledAt != nil {
		invalidLogin(c)
		return
	}

	// Always a new token: never reuse one (session fixation).
	raw, hash := newToken()
	if err := h.sessions.CreateUserSession(ctx, db.CreateUserSessionParams{
		TokenHash: hash,
		UserID:    u.ID,
		ExpiresAt: h.now().Add(sessionTTL),
		Ip:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
	}); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "login failed"})
		return
	}
	h.setCookie(c, raw, int(sessionTTL.Seconds()))
	c.JSON(http.StatusOK, userResponse{ID: u.ID, Email: u.Email, Name: u.Name})
}

// logout deletes the current session and clears the cookie.
// POST /api/v1/auth/logout
func (h *handler) logout(c *gin.Context) {
	raw, _ := c.Cookie(cookieName) // RequireUser already checked it
	if err := h.sessions.DeleteUserSession(c.Request.Context(), hashToken(raw)); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "logout failed"})
		return
	}
	h.setCookie(c, "", -1)
	c.Status(http.StatusNoContent)
}

// me returns the logged-in user; the UI calls it on start.
// GET /api/v1/auth/me
func (h *handler) me(c *gin.Context) {
	c.JSON(http.StatusOK, userResponse(CurrentUser(c)))
}

func (h *handler) setCookie(c *gin.Context, value string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(cookieName, value, maxAge, "/", "", h.secure, true)
}

// invalidLogin is the single answer for every login failure, so unknown
// email, wrong password and disabled user are indistinguishable.
func invalidLogin(c *gin.Context) {
	c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
}
