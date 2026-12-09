# Assistant

**Trigger:** `trader ask "question"` on the command line. **Runs in:** trader
(CLI), only when `CLAUDE_API_KEY` is set.

## How it works

```mermaid
sequenceDiagram
  participant U as CLI
  participant A as runAsk (trader)
  participant S as assistant.Assistant
  participant C as claude.Client (assistant.Provider)
  participant API as Anthropic API
  participant T as tools.Tool
  participant D as Postgres
  U->>A: trader ask "question"
  A->>C: newProvider → claude.New(tools.All): our tools → Claude tool definitions
  A->>S: Ask(ctx, userID, question)
  S->>D: CreateAIConversation (user NULL from the CLI)
  S->>C: Provider.Ask(ctx, userID, question, save)
  loop until end_turn, at most 10 calls
    C->>API: Messages.New (history, tools, effort medium)
    API-->>C: reply, stop reason, token usage
    C->>T: tool_use: Call(userID, input), 10 s timeout
    T->>D: read-only query
    T-->>C: short text (or error)
    Note over C: whole reply + all tool results go into the history
    C->>S: save(Message) for the question, each reply, each set of results
    S->>D: AddAIMessage (seq 1, 2, 3 ...)
  end
  C-->>S: text of the final reply (or error → SetAIConversationError)
  S-->>A: answer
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

`assistant.Assistant` saves every conversation as it happens, for debugging:
one `ai_conversations` row per question, then one `ai_messages` row per API
message in `seq` order. The provider hands each message to `save` as soon as
it is sent or received, in its own API format (`Message.Content`, raw JSON);
`assistant` never reads inside it. For Claude that is the whole
`MessageParam`, thinking signature included, so a saved conversation decodes
back into the messages the API saw. A save that fails stops the run, so a
saved conversation has no gaps. When the run fails (API error, step cap,
Ctrl+C), the conversation's `error` says why; it is written even after the
context is cancelled. Each run logs one `assistant finished` line with the
conversation id and its total input and output tokens.

## Code path

**trader (CLI)**

| #   | Function      | File                                                                    | What                                                                                                            |
| --- | ------------- | ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| 1   | `runAsk`      | [`trader/ask.go`](../../../cmd/trader/ask.go)                           | Connects the DB, `tools.All` → `newProvider` → `assistant.New(...).Ask`, prints the answer.                     |
| 1a  | `newProvider` | [`trader/ask.go`](../../../cmd/trader/ask.go)                           | Checks `CLAUDE_API_KEY`, returns `claude.New` as an `assistant.Provider`.                                       |
| 2   | `Ask`         | [`assistant/assistant.go`](../../../internal/ai/assistant/assistant.go) | `CreateAIConversation` → `Provider.Ask` with a `save` that runs `AddAIMessage` (`toRow`); on error `saveError`. |
| 3   | `New`         | [`claude/claude.go`](../../../internal/ai/claude/claude.go)             | `toolParams`: each tool → `anthropic.ToolParam`; tools by name for the loop.                                    |
| 4   | `Ask`         | [`claude/claude.go`](../../../internal/ai/claude/claude.go)             | The loop: `add` (history + `toMessage` + `save`) → `Messages.New` → log line → stop reason decides.             |
| 5   | `runTools`    | [`claude/claude.go`](../../../internal/ai/claude/claude.go)             | One `runTool` per `tool_use` block → one user message of results.                                               |
| 6   | `runTool`     | [`claude/claude.go`](../../../internal/ai/claude/claude.go)             | `Tool.Call` → result block; failure or unknown tool → `is_error` result.                                        |
| 7   | `answerText`  | [`claude/claude.go`](../../../internal/ai/claude/claude.go)             | Joins the text blocks of the final reply.                                                                       |

## Data

- Reads what the tools read: see the [MCP server](mcp.md#data).
- Writes `ai_conversations` and `ai_messages` (columns in
  [reference](../../architecture/reference.md#tables-internaldbmigrations)).
  Read them with SQL.

## Config

- `CLAUDE_API_KEY`: Anthropic API key; empty turns the Assistant off.
- `CLAUDE_MODEL`: default `claude-opus-5-5`.

## Gaps

- No way to continue a saved conversation yet: each `trader ask` starts a new one.
- Tools read with trader's own database role, not a read-only one.
- The CLI passes user ID 0.
