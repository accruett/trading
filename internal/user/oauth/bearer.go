package oauth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/accruett/trading/internal/db"
)

// RequireToken wraps the MCP endpoint: a request needs a valid access token,
// and its user is put in the request's TokenInfo.UserID (read it with UserID). Without one the 401 points
// the client to the metadata, which starts the login.
func RequireToken(queries *db.Queries, publicURL string, log *slog.Logger) func(http.Handler) http.Handler {
	return mcpauth.RequireBearerToken(verifier(queries, log), &mcpauth.RequireBearerTokenOptions{
		ResourceMetadataURL: publicURL + "/.well-known/oauth-protected-resource" + mcpPath,
	})
}

// verifier looks an access token up by its hash. The SDK sends the error's
// text to the client, so errors are generic and the real cause is logged here.
func verifier(queries *db.Queries, log *slog.Logger) mcpauth.TokenVerifier {
	return func(ctx context.Context, token string, _ *http.Request) (*mcpauth.TokenInfo, error) {
		row, err := queries.GetOAuthAccessUser(ctx, hashSecret(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, mcpauth.ErrInvalidToken // unknown, expired or user disabled: 401
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) { // the client went away: not an error
				log.ErrorContext(ctx, "check MCP access token", "err", err)
			}
			return nil, errors.New("token check failed") // 500, so the client keeps its tokens
		}
		return &mcpauth.TokenInfo{
			UserID:     strconv.FormatInt(row.UserID, 10),
			Expiration: row.AccessExpiresAt,
		}, nil
	}
}

// UserID returns the user of a request that passed RequireToken.
func UserID(info *mcpauth.TokenInfo) (int64, error) {
	if info == nil {
		return 0, errors.New("no token info: route not behind RequireToken")
	}
	id, err := strconv.ParseInt(info.UserID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("token user id %q: %w", info.UserID, err)
	}
	return id, nil
}
