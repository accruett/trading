package assistant

import (
	"encoding/json"
	"testing"
)

func TestToRowReply(t *testing.T) {
	m := Message{Role: "assistant", Content: json.RawMessage(`{"role":"assistant"}`),
		Model: "claude-x", StopReason: "end_turn", InputTokens: 100, OutputTokens: 20}
	row := toRow(7, 3, m)
	if row.ConversationID != 7 || row.Seq != 3 || row.Role != "assistant" || string(row.Content) != `{"role":"assistant"}` {
		t.Errorf("row = %+v", row)
	}
	if row.Model == nil || *row.Model != "claude-x" || row.StopReason == nil || *row.StopReason != "end_turn" ||
		row.InputTokens == nil || *row.InputTokens != 100 || row.OutputTokens == nil || *row.OutputTokens != 20 {
		t.Errorf("reply fields not saved: %+v", row)
	}
}

func TestToRowSent(t *testing.T) {
	row := toRow(7, 1, Message{Role: "user", Content: json.RawMessage(`{"role":"user"}`)})
	if row.Model != nil || row.StopReason != nil || row.InputTokens != nil || row.OutputTokens != nil {
		t.Errorf("sent message has reply fields: %+v", row)
	}
}
