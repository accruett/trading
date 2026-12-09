# Assistant

**Trigger:** `trader ask "question"` on the command line. **Runs in:** trader
(CLI), only when `CLAUDE_API_KEY` is set.

## How it works

```mermaid
sequenceDiagram
  participant U as CLI
  participant A as runAsk (trader)
  participant C as claude.Client
  participant API as Anthropic API
  U->>A: trader ask "question"
  A->>C: Ask(ctx, userID, question)
  C->>API: Messages.New (model, max_tokens, effort medium)
  API-->>C: message, stop reason, token usage
  C-->>A: text of the answer (error unless end_turn)
  A-->>U: prints the answer
```

`ai/claude` is the only package that imports the Anthropic SDK; no SDK type
leaves it. The API key is passed to the SDK explicitly from `CLAUDE_API_KEY`,
never read from `ANTHROPIC_API_KEY`. Each reply logs the model, stop reason and
input and output tokens. Any stop reason other than `end_turn` is an error.
The question goes to Anthropic.

## Code path

**trader (CLI)**

| # | Function | File                                                        | What                                                          |
| - | -------- | ----------------------------------------------------------- | ------------------------------------------------------------- |
| 1 | `runAsk` | [`trader/ask.go`](../../../cmd/trader/ask.go)               | Checks the key, builds `claude.Client`, prints the answer.    |
| 2 | `Ask`    | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | One `Messages.New` call → log line → text blocks of the reply. |

## Data

None: nothing is read or saved yet.

## Config

- `CLAUDE_API_KEY`: Anthropic API key; empty turns the Assistant off.
- `CLAUDE_MODEL`: default `claude-opus-5-5`.

## Gaps

- No tools yet: the model answers from its own knowledge only.
- The CLI passes user ID 0.
