// Package eval runs the Assistant against fixed scenarios and checks its
// answers. A case freezes what every tool returns, so a run reads no database
// and the right answer never drifts.
package eval

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/accruett/trading/internal/ai/assistant"
	"github.com/accruett/trading/internal/ai/tools"
)

//go:embed cases/*.json
var caseFiles embed.FS

// Case is one scenario, from cases/<name>.json.
type Case struct {
	Name        string            `json:"-"`
	Question    string            `json:"question"`
	MustCall    []string          `json:"must_call"`    // tools the answer needs; extra calls are fine
	ToolResults map[string]string `json:"tool_results"` // tool name → the text it returns
}

// Names returns the name of every case, sorted.
func Names() ([]string, error) {
	files, err := fs.Glob(caseFiles, "cases/*.json")
	if err != nil {
		return nil, fmt.Errorf("list cases: %w", err)
	}

	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(path.Base(f), ".json")
	}
	return names, nil
}

// Load reads cases/<name>.json. Every tool it names must be one of aiTools.
func Load(name string, aiTools []tools.Tool) (Case, error) {
	raw, err := caseFiles.ReadFile("cases/" + name + ".json")
	if err != nil {
		return Case{}, fmt.Errorf("read case %s: %w", name, err)
	}

	c, err := parseCase(raw, aiTools)
	if err != nil {
		return Case{}, fmt.Errorf("case %s: %w", name, err)
	}
	c.Name = name
	return c, nil
}

// parseCase decodes a case and checks that it only names real tools: a model
// asking for get_ticker_status never sees a result keyed ticker_status.
func parseCase(raw []byte, aiTools []tools.Tool) (Case, error) {
	var c Case
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields() // a typo like "must_cal" would silently skip a check
	if err := dec.Decode(&c); err != nil {
		return Case{}, fmt.Errorf("parse: %w", err)
	}

	isTool := func(name string) bool {
		return slices.ContainsFunc(aiTools, func(t tools.Tool) bool { return t.Name == name })
	}
	for _, name := range c.MustCall {
		if !isTool(name) {
			return Case{}, fmt.Errorf("must_call: unknown tool %q", name)
		}
	}
	for name := range c.ToolResults {
		if !isTool(name) {
			return Case{}, fmt.Errorf("tool_results: unknown tool %q", name)
		}
	}
	return c, nil
}

// Call is one tool call the model made.
type Call struct {
	Tool string
	Args json.RawMessage
}

// fakeTools returns a copy of aiTools whose Run returns the case's result
// instead of reading the database, and appends every call to calls. Names,
// descriptions and schemas stay the real ones, so the model sees the same
// tools as in production. A tool without a result fails, which the model sees
// exactly like a real tool failure.
func fakeTools(aiTools []tools.Tool, results map[string]string, calls *[]Call) []tools.Tool {
	fake := make([]tools.Tool, len(aiTools))
	for i, t := range aiTools {
		result, ok := results[t.Name]
		t.Run = func(_ context.Context, _ int64, args json.RawMessage) (string, error) {
			*calls = append(*calls, Call{Tool: t.Name, Args: args})
			if !ok {
				return "", fmt.Errorf("case has no result for %s", t.Name)
			}
			return result, nil
		}
		fake[i] = t
	}
	return fake
}

// evalUserID is the user tools run for; fake tools ignore it.
const evalUserID int64 = 0

// NewProvider returns a provider whose agent loop uses aiTools. Run passes the
// fake tools through it, so this package never picks the provider itself.
type NewProvider func(aiTools []tools.Tool) (assistant.Provider, error)

// Result is one run of one case.
type Result struct {
	Case     string
	Answer   string
	Calls    []Call
	Failures []string // why the run failed; empty when it passed
}

// Passed reports whether the run passed every check.
func (r Result) Passed() bool { return len(r.Failures) == 0 }

// Run asks the case's question once, every tool answering from the case.
// aiTools give the real names, descriptions and schemas; their Run is never
// called. Nothing is saved: an eval run is not a conversation. A run with no
// answer (step cap, API error) fails the case; only a provider that cannot be
// built, or a cancelled ctx, is an error.
func Run(ctx context.Context, c Case, aiTools []tools.Tool, newProvider NewProvider) (Result, error) {
	var calls []Call
	provider, err := newProvider(fakeTools(aiTools, c.ToolResults, &calls))
	if err != nil {
		return Result{}, err
	}

	noSave := func(assistant.Message) error { return nil }
	answer, err := provider.Ask(ctx, evalUserID, c.Question, noSave)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}

	res := Result{Case: c.Name, Answer: answer, Calls: calls}
	if err != nil {
		res.Failures = []string{"no answer: " + err.Error()}
		return res, nil
	}
	res.Failures = check(c, calls)
	return res, nil
}

// check returns why the run failed, or nothing when it passed. Extra tool
// calls and their order don't matter.
func check(c Case, calls []Call) []string {
	var failures []string
	for _, tool := range c.MustCall {
		called := slices.ContainsFunc(calls, func(call Call) bool { return call.Tool == tool })
		if !called {
			failures = append(failures, "never called "+tool)
		}
	}
	return failures
}
