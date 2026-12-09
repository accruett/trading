package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/accruett/trading/internal/ai/tools"
)

func TestToolParams(t *testing.T) {
	all := tools.All(nil, "zerodha")
	params, err := toolParams(all)
	if err != nil {
		t.Fatalf("toolParams: %v", err)
	}
	if len(params) != len(all) {
		t.Fatalf("got %d params, want %d", len(params), len(all))
	}
	for i, p := range params {
		tool := p.OfTool
		if tool == nil {
			t.Fatalf("param %d is not a custom tool", i)
		}
		if tool.Name != all[i].Name {
			t.Errorf("param %d name = %q, want %q", i, tool.Name, all[i].Name)
		}
		if tool.Description.Value != all[i].Description {
			t.Errorf("%s: description changed", tool.Name)
		}
		if tool.Name == "get_candles" && !slices.Equal(tool.InputSchema.Required, []string{"symbol"}) {
			t.Errorf("get_candles required = %v, want [symbol]", tool.InputSchema.Required)
		}
	}
}

// TestToolParamsKeepsKeywords checks that schema keywords the SDK has no field
// for still reach the API (strict tools will need additionalProperties).
func TestToolParamsKeepsKeywords(t *testing.T) {
	tool := tools.Tool{Name: "t", Description: "d", InputSchema: &jsonschema.Schema{
		Type:                 "object",
		Properties:           map[string]*jsonschema.Schema{"a": {Type: "string"}},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}}
	params, err := toolParams([]tools.Tool{tool})
	if err != nil {
		t.Fatalf("toolParams: %v", err)
	}
	body, err := json.Marshal(params[0].OfTool.InputSchema)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"type":"object"`, `"a":{"type":"string"}`, `"additionalProperties":false`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("schema %s lacks %s", body, want)
		}
	}
}

// reply builds a Claude reply from its API JSON, the way the SDK decodes it.
func reply(t *testing.T, content string) *anthropic.Message {
	t.Helper()
	var msg anthropic.Message
	body := `{"id":"msg_1","type":"message","role":"assistant","model":"m","stop_reason":"tool_use","content":` + content + `}`
	if err := json.Unmarshal([]byte(body), &msg); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	return &msg
}

// result returns a tool result block's tool_use_id, text and error flag.
func result(t *testing.T, block anthropic.ContentBlockParamUnion) (id, text string, isError bool) {
	t.Helper()
	res := block.OfToolResult
	if res == nil || len(res.Content) != 1 || res.Content[0].OfText == nil {
		t.Fatalf("not a tool result with one text block: %+v", block)
	}
	return res.ToolUseID, res.Content[0].OfText.Text, res.IsError.Value
}

func testClient(aiTools ...tools.Tool) *Client {
	byName := make(map[string]tools.Tool, len(aiTools))
	for _, tool := range aiTools {
		byName[tool.Name] = tool
	}
	return &Client{byName: byName, log: slog.New(slog.DiscardHandler)}
}

func TestRunTool(t *testing.T) {
	echo := tools.Tool{Name: "echo", Run: func(_ context.Context, userID int64, args json.RawMessage) (string, error) {
		return fmt.Sprintf("user %d: %s", userID, args), nil
	}}
	broken := tools.Tool{Name: "broken", Run: func(context.Context, int64, json.RawMessage) (string, error) {
		return "", errors.New("db down: secret detail")
	}}
	c := testClient(echo, broken)

	tests := []struct {
		name, use string
		wantText  string
		wantError bool
	}{
		{"runs the tool", `{"type":"tool_use","id":"tu_1","name":"echo","input":{"a":1}}`, `user 7: {"a":1}`, false},
		{"failure hides the cause", `{"type":"tool_use","id":"tu_1","name":"broken","input":{}}`, "broken failed, see the trader log", true},
		{"unknown tool", `{"type":"tool_use","id":"tu_1","name":"nope","input":{}}`, "unknown tool: nope", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			use, ok := reply(t, "["+tt.use+"]").Content[0].AsAny().(anthropic.ToolUseBlock)
			if !ok {
				t.Fatal("not a tool_use block")
			}
			id, text, isError := result(t, c.runTool(t.Context(), 7, use))
			if id != "tu_1" || text != tt.wantText || isError != tt.wantError {
				t.Errorf("got (%q, %q, %v), want (tu_1, %q, %v)", id, text, isError, tt.wantText, tt.wantError)
			}
		})
	}
}

func TestRunToolsOneResultPerCall(t *testing.T) {
	ok := tools.Tool{Name: "ok", Run: func(context.Context, int64, json.RawMessage) (string, error) { return "fine", nil }}
	resp := reply(t, `[
		{"type":"text","text":"Checking two things."},
		{"type":"tool_use","id":"tu_1","name":"ok","input":{}},
		{"type":"tool_use","id":"tu_2","name":"ok","input":{}}
	]`)

	results := testClient(ok).runTools(t.Context(), 1, resp)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	for i, want := range []string{"tu_1", "tu_2"} {
		if id, _, _ := result(t, results[i]); id != want {
			t.Errorf("result %d answers %q, want %q", i, id, want)
		}
	}
}

func TestAnswerText(t *testing.T) {
	resp := reply(t, `[
		{"type":"thinking","thinking":"","signature":"sig"},
		{"type":"text","text":"The feed is "},
		{"type":"text","text":"up."}
	]`)
	if got := answerText(resp); got != "The feed is up." {
		t.Errorf("answerText = %q", got)
	}
}

// TestToMessageRoundTrip checks that a saved reply decodes back into the same
// API message, thinking signature included, so a saved conversation can be
// sent again.
func TestToMessageRoundTrip(t *testing.T) {
	resp := reply(t, `[
		{"type":"thinking","thinking":"","signature":"sig123"},
		{"type":"text","text":"Checking."},
		{"type":"tool_use","id":"tu_1","name":"ok","input":{"a":1}}
	]`)
	resp.Usage.InputTokens, resp.Usage.OutputTokens = 120, 30

	msg, err := toMessage(resp.ToParam(), resp)
	if err != nil {
		t.Fatalf("toMessage: %v", err)
	}
	if msg.Role != "assistant" || msg.StopReason != "tool_use" || msg.Model != "m" ||
		msg.InputTokens != 120 || msg.OutputTokens != 30 {
		t.Errorf("reply fields = %+v", msg)
	}

	var back anthropic.MessageParam
	if err := json.Unmarshal(msg.Content, &back); err != nil {
		t.Fatalf("decode saved content: %v", err)
	}
	again, err := json.Marshal(back)
	if err != nil {
		t.Fatalf("encode again: %v", err)
	}
	if string(again) != string(msg.Content) {
		t.Errorf("round trip changed the message:\n saved %s\n again %s", msg.Content, again)
	}
	if !strings.Contains(string(again), `"signature":"sig123"`) {
		t.Errorf("thinking signature lost: %s", again)
	}
}

func TestToMessageSent(t *testing.T) {
	msg, err := toMessage(anthropic.NewUserMessage(anthropic.NewToolResultBlock("tu_1", "fine", false)), nil)
	if err != nil {
		t.Fatalf("toMessage: %v", err)
	}
	if msg.Role != "user" || msg.StopReason != "" || msg.InputTokens != 0 {
		t.Errorf("sent message fields = %+v", msg)
	}
	if !strings.Contains(string(msg.Content), `"tool_use_id":"tu_1"`) {
		t.Errorf("content = %s", msg.Content)
	}
}
