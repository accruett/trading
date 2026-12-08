package oauth

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
)

// authorizeRequest is the query a client sends the user's browser to
// /connect with; the page passes it on unchanged.
type authorizeRequest struct {
	ResponseType        string `form:"response_type"`
	ClientID            string `form:"client_id"`
	RedirectURI         string `form:"redirect_uri"`
	CodeChallenge       string `form:"code_challenge"`
	CodeChallengeMethod string `form:"code_challenge_method"`
	State               string `form:"state"`
}

// check returns the client the request is for, or why it is refused.
// The error text is ours and safe to show.
func (r authorizeRequest) check(clients []client) (client, error) {
	cl, ok := clientByID(clients, r.ClientID)
	if !ok {
		return client{}, errors.New("unknown app")
	}
	if !slices.Contains(cl.RedirectURIs, r.RedirectURI) {
		return client{}, errors.New("redirect URL does not belong to this app")
	}
	if r.ResponseType != "code" {
		return client{}, errors.New("response_type must be code")
	}
	// base64url SHA-256, no padding: decodes to exactly 32 bytes.
	if b, err := base64.RawURLEncoding.DecodeString(r.CodeChallenge); r.CodeChallengeMethod != "S256" || err != nil || len(b) != 32 {
		return client{}, errors.New("PKCE with S256 is required")
	}

	return cl, nil
}

// redirectWithCode is where the browser goes after approval: the client's
// redirect URL with the code and the client's own state added.
func (r authorizeRequest) redirectWithCode(code string) (string, error) {
	u, err := url.Parse(r.RedirectURI)
	if err != nil {
		return "", fmt.Errorf("parse redirect URL: %w", err)
	}
	q := u.Query()
	q.Set("code", code)
	if r.State != "" {
		q.Set("state", r.State)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
