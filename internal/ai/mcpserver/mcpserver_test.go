package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/accruett/trading/internal/ai/tools"
)

// TestHandler connects a real MCP client over HTTP, with every request
// authenticated as user 7.
func TestHandler(t *testing.T) {
	tool := func(name, out string, err error) tools.Tool {
		return tools.Tool{
			Name:        name,
			Description: "test tool",
			InputSchema: &jsonschema.Schema{Type: "object"},
			Run: func(_ context.Context, userID int64, _ json.RawMessage) (string, error) {
				if userID != 7 {
					t.Errorf("%s: userID = %d, want 7", name, userID)
				}
				return out, err
			},
		}
	}
	asUser7 := mcpauth.RequireBearerToken(func(context.Context, string, *http.Request) (*mcpauth.TokenInfo, error) {
		return &mcpauth.TokenInfo{UserID: "7", Expiration: time.Now().Add(time.Hour)}, nil
	}, nil)
	srv := httptest.NewServer(asUser7(Handler([]tools.Tool{
		tool("good", "all fine", nil),
		tool("bad", "", errors.New("password=secret")),
	}, slog.New(slog.DiscardHandler))))
	defer srv.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   srv.URL,
		HTTPClient: &http.Client{Transport: bearer{}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	list, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 2 {
		t.Fatalf("got %d tools, want 2", len(list.Tools))
	}
	for _, tl := range list.Tools {
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not marked read-only", tl.Name)
		}
	}

	if text, isError := call(t, session, "good"); text != "all fine" || isError {
		t.Errorf("good = %q, isError %t", text, isError)
	}
	// The model learns that the tool failed, never why.
	if text, isError := call(t, session, "bad"); !isError || strings.Contains(text, "secret") {
		t.Errorf("bad = %q, isError %t", text, isError)
	}
}

// Caddy connects over loopback and passes the public Host on: the SDK's
// localhost protection would answer 403.
func TestHandlerBehindProxy(t *testing.T) {
	srv := httptest.NewServer(Handler(nil, slog.New(slog.DiscardHandler)))
	defer srv.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "trading.example.com"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", res.StatusCode)
	}
}

// bearer sends every request with a token.
type bearer struct{}

func (bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer test")
	return http.DefaultTransport.RoundTrip(req)
}

func call(t *testing.T, session *mcp.ClientSession, name string) (text string, isError bool) {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: got %d content blocks, want 1", name, len(res.Content))
	}
	content, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: content is %T, want text", name, res.Content[0])
	}
	return content.Text, res.IsError
}
