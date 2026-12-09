# Assistant

**Trigger:** `trader ask "question"` on the command line. **Runs in:** trader
(CLI), only when `CLAUDE_API_KEY` is set.

## How it works

```mermaid
sequenceDiagram
  participant U as CLI
  participant A as runAsk (trader)
  participant C as claude.Client (assistant.Provider)
  participant API as Anthropic API
  participant T as tools.Tool
  participant D as Postgres
  U->>A: trader ask "question"
  A->>C: newProvider → claude.New(tools.All): our tools → Claude tool definitions
  A->>C: Ask(ctx, userID, question)
  loop until end_turn, at most 10 calls
    C->>API: Messages.New (history, tools, effort medium)
    API-->>C: reply, stop reason, token usage
    C->>T: tool_use: Call(userID, input), 10 s timeout
    T->>D: read-only query
    T-->>C: short text (or error)
    Note over C: whole reply + all tool results go into the history
  end
  C-->>A: text of the final reply
  A-->>U: prints the answer
```

`ai/assistant` declares `Provider`, the interface for a whole agent loop on one
AI provider; `ai/claude` implements it, as `broker/zerodha` implements
`session.Authenticator`. `trader ask` sees only the interface; `newProvider`
is the one place that picks the provider (Claude is the only one).
`ai/claude` is the only package that imports the Anthropic SDK; no SDK type
leaves it. The API key is passed to the SDK explicitly from `CLAUDE_API_KEY`,
never read from `ANTHROPIC_API_KEY`. The question and the tool results go to
Anthropic.

`toolParams` turns each `tools.Tool` into Claude's tool definition. The input
schema goes through JSON into the SDK's schema type, so keywords the SDK has
no field for (`additionalProperties`) still reach the API. Claude gets the same
tools as the [MCP server](mcp.md).

`Ask` is the agent loop. Each reply is appended to the history whole, thinking
and tool calls included (Claude needs its thinking blocks back unchanged). The
stop reason decides the next step: `tool_use` runs the tools, `end_turn`
returns the text, anything else (`max_tokens`, `refusal`) is an error. The
tools of one reply run in order and all their results go back in one message.
A failing or unknown tool becomes an error result (`is_error`), never an error
of `Ask`: as with MCP, Claude only learns that the tool failed, and the real
error goes to the trader log. After `maxSteps` (10) API calls without a final
answer, `Ask` gives up. Each API call logs the model, stop reason and input and
output tokens.

## Code path

**trader (CLI)**

| # | Function     | File                                                        | What                                                                             |
| - | ------------ | ----------------------------------------------------------- | -------------------------------------------------------------------------------- |
| 1 | `runAsk`     | [`trader/ask.go`](../../../cmd/trader/ask.go)               | Connects the DB, `tools.All` → `newProvider` → `Provider.Ask`, prints the answer. |
| 1a | `newProvider` | [`trader/ask.go`](../../../cmd/trader/ask.go)             | Checks `CLAUDE_API_KEY`, returns `claude.New` as an `assistant.Provider`.         |
| 2 | `New`        | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | `toolParams`: each tool → `anthropic.ToolParam`; tools by name for the loop.     |
| 3 | `Ask`        | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | The loop: `Messages.New` → log line → stop reason decides.                       |
| 4 | `runTools`   | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | One `runTool` per `tool_use` block → one user message of results.               |
| 5 | `runTool`    | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | `Tool.Call` → result block; failure or unknown tool → `is_error` result.         |
| 6 | `answerText` | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | Joins the text blocks of the final reply.                                        |

## Data

- Reads what the tools read: see the [MCP server](mcp.md#data).
- Nothing is saved yet.

## Config

- `CLAUDE_API_KEY`: Anthropic API key; empty turns the Assistant off.
- `CLAUDE_MODEL`: default `claude-opus-5-5`.

## Gaps

- Conversations are not saved; token usage is only in the log, per API call.
- Tools read with trader's own database role, not a read-only one.
- The CLI passes user ID 0.
