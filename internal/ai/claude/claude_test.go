package claude

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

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
