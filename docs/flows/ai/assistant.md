# Assistant

**Trigger:** `trader ask "question"`, or `POST /api/v1/ai/ask` from the UI's
Assistant panel (Ctrl+K). **Runs in:** trader, only when `CLAUDE_API_KEY` is set.

The Assistant answers questions with the same read-only tools as the
[MCP server](mcp.md), through our own agent loop on Claude. `ai/assistant`
declares `Provider`, an interface for a whole loop on one AI provider;
`ai/claude` implements it and is the only package that imports the Anthropic
SDK, so no SDK type leaves it. `newProvider` in `cmd/trader` is the one place
that picks the provider. The key comes from `CLAUDE_API_KEY`, never
`ANTHROPIC_API_KEY`. Questions and tool results go to Anthropic.

The loop sends the history and tools to Claude, runs any tool calls, sends all
their results back in one message, and repeats until Claude ends its turn or
the step cap is reached. Each reply goes into the history whole, thinking
included. A failing tool becomes an error result, never an error of the loop.
Any other stop reason (`max_tokens`, `refusal`) is an error.

Every conversation is saved as it happens, for debugging: one
`ai_conversations` row per question and one `ai_messages` row per API message,
in the provider's own format. A failed or cancelled run keeps its error on the
conversation.

```mermaid
sequenceDiagram
  participant U as CLI or UI panel
  participant S as assistant.Assistant
  participant C as claude (Provider)
  participant API as Anthropic API
  participant T as tools
  participant D as Postgres
  U->>S: Ask(question)
  S->>D: new conversation
  loop until end_turn or step cap
    C->>API: history + tools
    API-->>C: reply
    C->>T: tool calls
    T-->>C: results
    C->>D: save each message
  end
  S-->>U: answer
```

The UI panel (`layout/assistant`) opens on any page and is loaded lazily the
first time. Answers are rendered as markdown and sanitized by Angular. Each
question is its own conversation on the server; closing the panel cancels a
running question.

## Code path

1. `cmd/trader`: `runAsk` (CLI) and `registerRoutes()` (HTTP) build one `Assistant` from `newProvider`.
2. `assistant` handler `ask`: checks the body, asks as the logged-in user.
3. `assistant.Ask`: creates the conversation, runs `Provider.Ask` with a `save` callback.
4. `claude.New` (tools → Claude tool definitions), `claude.Ask` (the loop), `runTools`.
5. UI `layout/shell` (Ctrl+K), `layout/assistant` (panel), `core/assistant` (API call), `ui/markdown` (pipe).

## Data

Writes `ai_conversations`, `ai_messages`; reads what the tools read.

## Gaps

- No way to continue a saved conversation: each question starts a new one.
- The answer arrives only when the whole loop is done; nothing streams.
- Tools read with trader's own database role, not a read-only one.
- The CLI asks as user 0 and saves with no user.
