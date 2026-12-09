//go:build integration

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// fakeProvider sends the messages it is given, then answers or fails.
type fakeProvider struct {
	messages []Message
	err      error
}

func (fakeProvider) Name() string { return "fake" }

func (f fakeProvider) Ask(_ context.Context, _ int64, _ string, save func(Message) error) (string, error) {
	for _, m := range f.messages {
		if err := save(m); err != nil {
			return "", err
		}
	}
	if f.err != nil {
		return "", f.err
	}
	return "answer", nil
}

func TestAskSavesConversation(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM ai_conversations WHERE provider = 'fake'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	question := Message{Role: "user", Content: json.RawMessage(`{"role":"user","content":"q"}`)}
	reply := Message{Role: "assistant", Content: json.RawMessage(`{"role":"assistant","content":"a"}`),
		Model: "m", StopReason: "end_turn", InputTokens: 10, OutputTokens: 2}
	log := slog.New(slog.DiscardHandler)

	t.Run("answer", func(t *testing.T) {
		a := New(fakeProvider{messages: []Message{question, reply}}, db.New(pool), log)
		answer, err := a.Ask(ctx, 0, "q")
		if err != nil || answer != "answer" {
			t.Fatalf("Ask = %q, %v", answer, err)
		}

		var convID int64
		var userID *int64
		var convErr *string
		if err := pool.QueryRow(ctx, `SELECT id, user_id, error FROM ai_conversations
			WHERE provider = 'fake' ORDER BY id DESC LIMIT 1`).Scan(&convID, &userID, &convErr); err != nil {
			t.Fatal(err)
		}
		if userID != nil || convErr != nil {
			t.Errorf("user_id = %v, error = %v; want both NULL", userID, convErr)
		}

		rows, err := pool.Query(ctx, `SELECT seq, role, stop_reason, input_tokens FROM ai_messages
			WHERE conversation_id = $1 ORDER BY seq`, convID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		type row struct {
			seq        int32
			role       string
			stopReason *string
			tokens     *int64
		}
		var got []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.seq, &r.role, &r.stopReason, &r.tokens); err != nil {
				t.Fatal(err)
			}
			got = append(got, r)
		}
		if len(got) != 2 || got[0].seq != 1 || got[0].role != "user" || got[0].stopReason != nil ||
			got[1].seq != 2 || got[1].role != "assistant" || got[1].tokens == nil || *got[1].tokens != 10 {
			t.Errorf("messages = %+v", got)
		}
	})

	t.Run("failure keeps the messages and the error", func(t *testing.T) {
		a := New(fakeProvider{messages: []Message{question}, err: errors.New("api down")}, db.New(pool), log)
		if _, err := a.Ask(ctx, 0, "q"); err == nil {
			t.Fatal("Ask: no error")
		}
		var convErr *string
		var count int
		if err := pool.QueryRow(ctx, `SELECT c.error, count(m.id) FROM ai_conversations c
			LEFT JOIN ai_messages m ON m.conversation_id = c.id
			WHERE c.provider = 'fake' GROUP BY c.id ORDER BY c.id DESC LIMIT 1`).Scan(&convErr, &count); err != nil {
			t.Fatal(err)
		}
		if convErr == nil || *convErr != "api down" || count != 1 {
			t.Errorf("error = %v, messages = %d; want api down, 1", convErr, count)
		}
	})
}
