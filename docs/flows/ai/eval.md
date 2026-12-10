# Assistant evals

**Trigger:** `trader eval [case...]` (`make eval [case=name]`).
**Runs in:** trader CLI, with `CLAUDE_API_KEY` set. Calls the model, so every
run is billed; never part of `make check`.

An eval case freezes one scenario: a question, the exact text each tool would
return, and the tools the Assistant must call. The run uses the real tools'
names, descriptions and schemas, so the model sees the same tool list and the
same Claude loop runs as in `trader ask`; only each tool's `Run` is swapped for
the case's text. A tool the case has no result for fails like a real tool
failure. No database or NATS is touched and nothing is saved.

```json
{
  "question": "Is market data flowing right now?",
  "must_call": ["get_ticker_status"],
  "tool_results": {
    "get_ticker_status": "now: Wed 2026-12-09 11:20:05 IST\nstate: streaming\n...",
    "get_system_status": "..."
  }
}
```

Each tool result starts with its `now:` line, which fixes the time of the
scenario. Cases live in `internal/ai/eval/cases/<name>.json` and are embedded;
an unknown field or tool name fails before any model call. A case passes when
every `must_call` tool was called; extra calls and their order don't matter.

```mermaid
sequenceDiagram
  participant R as trader eval
  participant E as eval
  participant C as claude (Provider)
  R->>E: Load cases
  loop each case
    R->>E: Run(case)
    E->>C: Provider.Ask with fake tools
    C->>E: tool calls → the case's text, recorded
    C-->>E: answer
    E-->>R: PASS / FAIL (missing must_call tools)
  end
```

## Code path

1. `cmd/trader`: `runEval`: loads the cases, runs each, prints calls, answer and PASS/FAIL; exit 1 if any failed.
2. `eval.Load`: reads and checks a case.
3. `eval.Run`: `fakeTools` → `newProvider` → `Provider.Ask` → `check`.

## Data

Only the embedded case files. The question and tool results go to Anthropic.

## Gaps

- Only `must_call` is checked; the answer text is printed, not graded.
- One run per case, one model per command.
