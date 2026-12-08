package oauth

import (
	"net/url"
	"testing"
)

func TestRedirectWithCode(t *testing.T) {
	cases := []struct{ redirect, state, want string }{
		{claudeRedirect, "abc", claudeRedirect + "?code=CODE&state=abc"},
		{claudeRedirect, "", claudeRedirect + "?code=CODE"},
		// The client's own query is kept; state is escaped, not trusted.
		{"http://localhost:6274/oauth/callback?x=1", "a&b=c", "http://localhost:6274/oauth/callback?code=CODE&state=a%26b%3Dc&x=1"},
	}
	for _, tc := range cases {
		got, err := authorizeRequest{RedirectURI: tc.redirect, State: tc.state}.redirectWithCode("CODE")
		if err != nil || got != tc.want {
			t.Errorf("%s, state %q: got %q, %v; want %q", tc.redirect, tc.state, got, err, tc.want)
		}
	}

	if _, err := (authorizeRequest{RedirectURI: "http://[::1"}).redirectWithCode("CODE"); err == nil {
		t.Error("bad redirect URL: no error")
	}
}

func TestNewSecret(t *testing.T) {
	raw1, hash1 := newSecret()
	raw2, _ := newSecret()
	if raw1 == raw2 {
		t.Error("two secrets are equal")
	}
	if len(raw1) != 43 { // 32 bytes, base64url without padding
		t.Errorf("len = %d, want 43", len(raw1))
	}
	if _, err := url.QueryUnescape(raw1); err != nil || url.QueryEscape(raw1) != raw1 {
		t.Errorf("%q is not URL-safe", raw1)
	}
	if string(hash1) != string(hashSecret(raw1)) {
		t.Error("hash does not match hashSecret(raw)")
	}
}
