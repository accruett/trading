package oauth

import "slices"

// client is an app allowed to ask for tokens for a user who approves it.
// Clients are listed in code, never stored.
type client struct {
	ID           string
	Name         string   // shown on the consent page
	RedirectURIs []string // the only URLs codes are sent to; matched exactly
}

// knownClients returns the apps that may connect. MCP Inspector is listed
// outside prod only, to test the login locally.
func knownClients(prod bool) []client {
	clients := []client{{
		ID:   "claude",
		Name: "Claude",
		// claude.com is listed too: Anthropic may move the callback there.
		RedirectURIs: []string{
			"https://claude.ai/api/mcp/auth_callback",
			"https://claude.com/api/mcp/auth_callback",
		},
	}}
	if !prod {
		clients = append(clients, client{
			ID:   "mcp-inspector",
			Name: "MCP Inspector",
			RedirectURIs: []string{
				"http://localhost:6274/oauth/callback",
				"http://localhost:6274/oauth/callback/debug", // its guided flow
			},
		})
	}
	return clients
}

// clientByRedirect finds the client that owns redirectURI.
func clientByRedirect(clients []client, redirectURI string) (client, bool) {
	for _, c := range clients {
		if slices.Contains(c.RedirectURIs, redirectURI) {
			return c, true
		}
	}
	return client{}, false
}

// clientByID finds the client with id.
func clientByID(clients []client, id string) (client, bool) {
	for _, c := range clients {
		if c.ID == id {
			return c, true
		}
	}
	return client{}, false
}
