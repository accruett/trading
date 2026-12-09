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
  A->>C: claude.New(tools.All): our tools → Claude tool definitions
  A->>C: Ask(ctx, userID, question)
  C->>API: Messages.New (model, max_tokens, effort medium, tools)
  API-->>C: message, stop reason, token usage
  C-->>A: text of the answer (error unless end_turn)
  A-->>U: prints the answer
```

`ai/claude` is the only package that imports the Anthropic SDK; no SDK type
leaves it. The API key is passed to the SDK explicitly from `CLAUDE_API_KEY`,
never read from `ANTHROPIC_API_KEY`. Each reply logs the model, stop reason and
input and output tokens. Any stop reason other than `end_turn` is an error.
The question goes to Anthropic.

`toolParams` turns each `tools.Tool` into Claude's tool definition. The input
schema goes through JSON into the SDK's schema type, so keywords the SDK has
no field for (`additionalProperties`) still reach the API. Claude sees the same
tools as the [MCP server](mcp.md), but they are not run yet: a reply that asks
for one stops with `tool_use`, which is an error for now.

## Code path

**trader (CLI)**

| # | Function     | File                                                        | What                                                                |
| - | ------------ | ----------------------------------------------------------- | ------------------------------------------------------------------- |
| 1 | `runAsk`     | [`trader/ask.go`](../../../cmd/trader/ask.go)               | Checks the key, connects the DB, `tools.All` → `claude.New`, prints the answer. |
| 2 | `New`        | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | `toolParams`: each tool → `anthropic.ToolParam`.                    |
| 3 | `Ask`        | [`claude/claude.go`](../../../internal/ai/claude/claude.go) | One `Messages.New` call with the tools → log line → text of the reply. |

## Data

None yet: the tools are offered but not run, and nothing is saved.

## Config

- `CLAUDE_API_KEY`: Anthropic API key; empty turns the Assistant off.
- `CLAUDE_MODEL`: default `claude-opus-5-5`.

## Gaps

- Tools are offered but not run: a question that needs one fails with `tool_use`.
- The CLI passes user ID 0.
