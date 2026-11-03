package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
)

// lookupFunc adapts a function to UserLookup.
type lookupFunc func() (db.GetSessionUserRow, error)

func (f lookupFunc) GetSessionUser(context.Context, []byte) (db.GetSessionUserRow, error) { return f() }

func TestRequireUserOr(t *testing.T) {
	dbErr := errors.New("pg: connection refused")
	tests := []struct {
		name     string
		cookie   bool
		lookup   lookupFunc
		wantFail bool
		wantErr  error
	}{
		{"no cookie", false, nil, true, nil},
		{"unknown session", true, func() (db.GetSessionUserRow, error) { return db.GetSessionUserRow{}, pgx.ErrNoRows }, true, nil},
		{"lookup error", true, func() (db.GetSessionUserRow, error) { return db.GetSessionUserRow{}, dbErr }, true, dbErr},
		{"valid", true, func() (db.GetSessionUserRow, error) { return db.GetSessionUserRow{ID: 3}, nil }, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var failed bool
			var gotErr error
			r := gin.New()
			r.GET("/page", RequireUserOr(tt.lookup, func(c *gin.Context, err error) {
				failed, gotErr = true, err
				c.Redirect(http.StatusFound, "/elsewhere")
			}), func(c *gin.Context) { c.String(http.StatusOK, "user %d", CurrentUser(c).ID) })

			var opts []reqOpt
			if tt.cookie {
				opts = append(opts, withCookie(rawCookie("any-token")))
			}
			rec := do(r, http.MethodGet, "/page", "", opts...)
			if failed != tt.wantFail || !errors.Is(gotErr, tt.wantErr) || (tt.wantErr == nil && gotErr != nil) {
				t.Fatalf("fail called = %v with %v, want %v with %v", failed, gotErr, tt.wantFail, tt.wantErr)
			}
			if tt.wantFail && (rec.Code != http.StatusFound || rec.Header().Get("Location") != "/elsewhere" ||
				strings.Contains(rec.Body.String(), "user")) {
				t.Errorf("got %d %q, want only fail's redirect (handler not run)", rec.Code, rec.Body)
			}
			if !tt.wantFail && (rec.Code != http.StatusOK || rec.Body.String() != "user 3") {
				t.Errorf("got %d %q, want the handler to run for user 3", rec.Code, rec.Body)
			}
		})
	}
}
