// Package mcpserver serves the AI tools over MCP (streamable HTTP).
package mcpserver

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/accruett/trading/internal/ai/tools"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/user/oauth"
)

// Handler returns the MCP endpoint.
func Handler(toolset []tools.Tool, log *slog.Logger) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "accruett-trading", Version: buildinfo.Version}, nil)

	for _, t := range toolset {
		server.AddTool(&mcp.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		}, toolHandler(t, log))
	}

	return mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			// Behind Caddy requests arrive on loopback with the public Host,
			// which the SDK would refuse. The access token protects the route.
			DisableLocalhostProtection: true,
		},
	)
}

func toolHandler(t tools.Tool, log *slog.Logger) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		userID, err := oauth.UserID(req.Extra.TokenInfo)
		if err != nil {
			return nil, err // the route is wired without RequireToken
		}
		out, err := t.Call(ctx, log, userID, req.Params.Arguments)
		if err != nil {
			// Call logged the real error; the model only learns that it failed.
			out = t.Name + " failed, see the trader log"
		}
		return &mcp.CallToolResult{
			IsError: err != nil,
			Content: []mcp.Content{&mcp.TextContent{Text: out}},
		}, nil
	}
}
