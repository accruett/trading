package eval

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/accruett/trading/internal/ai/assistant"
	"github.com/accruett/trading/internal/ai/tools"
)

// testTools are the real tools: names and schemas only, nil queries are never used.
var testTools = tools.All(nil, "zerodha")

// TestEveryCaseLoads keeps cases drafted by hand or by an AI honest at no API cost.
func TestEveryCaseLoads(t *testing.T) {
	names, err := Names()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(names, "feed-stale-market-hours") {
		t.Fatalf("names = %v, want feed-stale-market-hours among them", names)
	}

	for _, name := range names {
		c, err := Load(name, testTools)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c.Name != name || c.Question == "" || len(c.MustCall) == 0 || len(c.ToolResults) == 0 {
			t.Errorf("%s: want a name, question, must_call and tool_results, got %+v", name, c)
		}
	}
}

func TestLoadUnknownCase(t *testing.T) {
	if _, err := Load("no-such-case", testTools); err == nil {
		t.Error("want an error for a missing case")
	}
}

func TestParseCase(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		wantErr string // empty: no error
	}{
		{"valid", `{"question": "q", "must_call": ["get_ticker_status"], "tool_results": {"search_logs": "x"}}`, ""},
		{"typo in a field", `{"question": "q", "must_cal": ["get_ticker_status"]}`, "unknown field"},
		{"short tool name in must_call", `{"question": "q", "must_call": ["ticker_status"]}`, `unknown tool "ticker_status"`},
		{"short tool name in tool_results", `{"question": "q", "tool_results": {"system_status": "x"}}`, `unknown tool "system_status"`},
		{"not JSON", `question: q`, "parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCase([]byte(tt.json), testTools)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestFakeTools(t *testing.T) {
	results := map[string]string{"get_ticker_status": "state: streaming\n"}
	var calls []Call
	fake := fakeTools(testTools, results, &calls)

	ticker := toolNamed(fake, "get_ticker_status")
	logs := toolNamed(fake, "search_logs")

	out, err := ticker.Run(context.Background(), 0, json.RawMessage(`{}`))
	if err != nil || out != "state: streaming\n" {
		t.Errorf("get_ticker_status = %q, %v; want the case's result", out, err)
	}
	if _, err := logs.Run(context.Background(), 0, json.RawMessage(`{"query":"kite"}`)); err == nil {
		t.Error("search_logs has no result, want an error")
	}

	want := []Call{
		{Tool: "get_ticker_status", Args: json.RawMessage(`{}`)},
		{Tool: "search_logs", Args: json.RawMessage(`{"query":"kite"}`)},
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
	for i := range want {
		if calls[i].Tool != want[i].Tool || string(calls[i].Args) != string(want[i].Args) {
			t.Errorf("call %d = %s %s, want %s %s", i, calls[i].Tool, calls[i].Args, want[i].Tool, want[i].Args)
		}
	}

	if ticker.Description != toolNamed(testTools, "get_ticker_status").Description {
		t.Error("description changed, want the real one")
	}
}

func toolNamed(list []tools.Tool, name string) tools.Tool {
	return list[slices.IndexFunc(list, func(t tools.Tool) bool { return t.Name == name })]
}

// scriptedProvider calls the named tools in order and answers with what they
// returned: a stand-in for the model that needs no API key.
type scriptedProvider struct {
	aiTools []tools.Tool
	call    []string
	err     error // returned instead of an answer
}

func (p scriptedProvider) Name() string { return "scripted" }

func (p scriptedProvider) Ask(ctx context.Context, userID int64, _ string, _ func(assistant.Message) error) (string, error) {
	if p.err != nil {
		return "", p.err
	}
	var answer string
	for _, name := range p.call {
		out, _ := toolNamed(p.aiTools, name).Run(ctx, userID, json.RawMessage(`{}`))
		answer += out
	}
	return answer, nil
}

func TestRun(t *testing.T) {
	c, err := Load("feed-stale-market-hours", testTools)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		call         []string
		wantFailures []string
	}{
		{"calls the required tool among others", []string{"get_system_status", "get_ticker_status"}, nil},
		{"skips the required tool", []string{"get_system_status"}, []string{"never called get_ticker_status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			newProvider := func(fake []tools.Tool) (assistant.Provider, error) {
				return scriptedProvider{aiTools: fake, call: tt.call}, nil
			}

			res, err := Run(context.Background(), c, testTools, newProvider)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.Failures, tt.wantFailures) {
				t.Errorf("failures = %v, want %v", res.Failures, tt.wantFailures)
			}
			if res.Passed() != (len(tt.wantFailures) == 0) {
				t.Errorf("passed = %t with failures %v", res.Passed(), res.Failures)
			}
			if len(res.Calls) != len(tt.call) {
				t.Errorf("recorded %d calls, want %d", len(res.Calls), len(tt.call))
			}
			var want string
			for _, name := range tt.call {
				want += c.ToolResults[name]
			}
			if res.Answer != want {
				t.Errorf("answer = %q, want the case's tool results", res.Answer)
			}
		})
	}
}

func TestRunNoAnswerFailsTheCase(t *testing.T) {
	c, err := Load("feed-stale-market-hours", testTools)
	if err != nil {
		t.Fatal(err)
	}
	newProvider := func([]tools.Tool) (assistant.Provider, error) {
		return scriptedProvider{err: errors.New("claude: no answer after 10 steps")}, nil
	}

	res, err := Run(context.Background(), c, testTools, newProvider)
	if err != nil {
		t.Fatalf("want a failed case, not an error: %v", err)
	}
	want := []string{"no answer: claude: no answer after 10 steps"}
	if !slices.Equal(res.Failures, want) {
		t.Errorf("failures = %v, want %v", res.Failures, want)
	}
}

func TestRunCancelled(t *testing.T) {
	c, err := Load("feed-stale-market-hours", testTools)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	newProvider := func([]tools.Tool) (assistant.Provider, error) {
		return scriptedProvider{err: ctx.Err()}, nil
	}

	if _, err := Run(ctx, c, testTools, newProvider); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}
