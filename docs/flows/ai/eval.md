# Assistant evals

**Trigger:** `trader eval [case...]` on the command line (`make eval
[case=name]`). **Runs in:** trader (CLI), with `CLAUDE_API_KEY` set. Calls the
model, so every run is billed; never part of `make check`.

## How it works

```mermaid
sequenceDiagram
  participant U as CLI
  participant R as runEval (trader)
  participant E as eval
  participant C as claude.Client (assistant.Provider)
  participant API as Anthropic API
  U->>R: trader eval [case...]
  R->>E: Names (no case given) → Load each case
  Note over E: cases/<name>.json, embedded; unknown field or tool name → error, before any model call
  loop each case
    R->>E: Run(case, tools.All, newProvider)
    E->>E: fakeTools: real tools, Run swapped for the case's result
    E->>C: newProvider(fake tools) → Provider.Ask(question), nothing saved
    loop agent loop, as in trader ask
      C->>API: Messages.New
      C->>E: fake Run: records the call, returns tool_results[tool]
    end
    C-->>E: answer
    E->>E: check: every must_call tool was called (no answer → FAIL)
    E-->>R: Result (answer, calls, failures)
    R-->>U: calls, answer, PASS / FAIL
  end
  R-->>U: "n/m passed (model ...)"; exit 1 if any failed
```

A case is one scenario frozen in one JSON file,
`internal/ai/eval/cases/<name>.json`:

```json
{
  "question": "Is market data flowing right now?",
  "must_call": ["get_ticker_status"],
  "tool_results": {
    "get_ticker_status": "now: Wed 2026-12-09 11:20:05 IST\nstate: streaming\nlast tick: ...\n",
    "get_system_status": "...",
    "search_logs": "..."
  }
}
```

- `question`: what the Assistant is asked.
- `must_call`: tools the run must call. Extra calls and their order don't
  matter.
- `tool_results`: tool name → the exact text the real tool would return,
  including its `now:` line, which fixes the time of the scenario. Keys are
  the real tool names; `Load` refuses anything else.

The fake tools keep each real tool's name, description and schema, so the
model sees the same tool list as `trader ask` and the same Claude loop runs.
Only `Run` changes: it returns the case's text whatever the arguments, and
records the call. A tool the case has no result for fails, which Claude sees
exactly like a real tool failure. So a case gives a result for every tool a
careful assistant would call, and leaves one out only to test that failure.

A run with no answer (the loop's step cap, an API error) fails that case and
the next case runs; only a provider that cannot be built (no
`CLAUDE_API_KEY`) or Ctrl+C stops the command. A tool with no result still
logs `ai tool failed` at Error level, between the cases' output.

No database or NATS is read: `tools.All` gets nil queries, never used.
Nothing is saved to `ai_conversations`: `Run` calls `Provider.Ask` directly,
not `assistant.Assistant`.

## Code path

**trader (CLI)**

| #   | Function      | File                                            | What                                                                                           |
| --- | ------------- | ----------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| 1   | `runEval`     | [`trader/eval.go`](../../../cmd/trader/eval.go) | `tools.All(nil, ...)`, `eval.Names` or the given names, `eval.Load` all, then `eval.Run` each. |
| 1a  | `newProvider` | [`trader/ask.go`](../../../cmd/trader/ask.go)   | Same provider as `trader ask`, built with the fake tools.                                      |
| 2   | `printResult` | [`trader/eval.go`](../../../cmd/trader/eval.go) | Tools called, answer, PASS or FAIL with the reasons.                                           |

**eval**

| #   | Function    | File                                                | What                                                                             |
| --- | ----------- | --------------------------------------------------- | -------------------------------------------------------------------------------- |
| 3   | `Load`      | [`eval/eval.go`](../../../internal/ai/eval/eval.go) | Reads the embedded JSON; `parseCase` rejects unknown fields and tool names.      |
| 4   | `Run`       | [`eval/eval.go`](../../../internal/ai/eval/eval.go) | `fakeTools` → `newProvider` → `Provider.Ask` → `check`; no answer → one failure. |
| 5   | `fakeTools` | [`eval/eval.go`](../../../internal/ai/eval/eval.go) | Copies the tools, swaps `Run` for the case's result, records each call.          |
| 6   | `check`     | [`eval/eval.go`](../../../internal/ai/eval/eval.go) | One failure per `must_call` tool never called.                                   |

## Data

- Reads only the embedded case files. No database, no NATS.
- Sends the question and the case's tool results to Anthropic.

## Config

- `CLAUDE_API_KEY`: needed; without it the command stops with `CLAUDE_API_KEY is not set`.
- `DB_URL`, `SECRETS_KEY`: trader's config requires them, though no connection is made.
- `CLAUDE_MODEL`: the model under test.

## Gaps

- Only `must_call` is checked; the answer text is printed, not graded.
- One run per case, one model per command.
