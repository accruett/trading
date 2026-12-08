package oauth

import "testing"

const claudeRedirect = "https://claude.ai/api/mcp/auth_callback"

func TestKnownClients(t *testing.T) {
	const inspector = "http://localhost:6274/oauth/callback"
	if _, ok := clientByRedirect(knownClients(true), inspector); ok {
		t.Error("MCP Inspector is a known client in prod")
	}
	if _, ok := clientByRedirect(knownClients(false), inspector); !ok {
		t.Error("MCP Inspector is not a known client in dev")
	}
	for _, uri := range []string{claudeRedirect, "https://claude.com/api/mcp/auth_callback"} {
		if c, ok := clientByRedirect(knownClients(true), uri); !ok || c.ID != "claude" {
			t.Errorf("%s: got %+v, %t", uri, c, ok)
		}
	}
}

// The redirect URL is matched exactly: a near miss is an unknown client.
func TestClientByRedirectExact(t *testing.T) {
	for _, uri := range []string{
		claudeRedirect + "/",
		claudeRedirect + "?x=1",
		"https://CLAUDE.ai/api/mcp/auth_callback",
		"http://claude.ai/api/mcp/auth_callback",
		"https://claude.ai.evil.example/api/mcp/auth_callback",
		"",
	} {
		if c, ok := clientByRedirect(knownClients(false), uri); ok {
			t.Errorf("%q matched %s", uri, c.ID)
		}
	}
}
