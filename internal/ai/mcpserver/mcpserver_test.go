package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/accruett/trading/internal/ai/tools"
)

// TestHandler connects a real MCP client over HTTP.
func TestHandler(t *testing.T) {
	tool := func(name, out string, err error) tools.Tool {
		return tools.Tool{
			Name:        name,
			Description: "test tool",
			InputSchema: &jsonschema.Schema{Type: "object"},
			Run: func(context.Context, int64, json.RawMessage) (string, error) {
				return out, err
			},
		}
	}
	srv := httptest.NewServer(Handler([]tools.Tool{
		tool("good", "all fine", nil),
		tool("bad", "", errors.New("password=secret")),
	}, slog.New(slog.DiscardHandler)))
	defer srv.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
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
