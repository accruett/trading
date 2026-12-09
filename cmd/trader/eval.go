package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/accruett/trading/internal/ai/assistant"
	"github.com/accruett/trading/internal/ai/eval"
	"github.com/accruett/trading/internal/ai/tools"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
)

// runEval runs Assistant eval cases against the configured model: the named
// ones, or every case. It reads no database: tools answer from the case.
func runEval(ctx context.Context, cfg config.Trader, log *slog.Logger, names []string) error {
	// Real names, descriptions and schemas; nil queries are never used.
	aiTools := tools.All(nil, zerodha.BrokerName)

	if len(names) == 0 {
		var err error
		if names, err = eval.Names(); err != nil {
			return err
		}
	}

	// Load every case first: a broken one fails before any model call is paid for.
	cases := make([]eval.Case, len(names))
	for i, name := range names {
		c, err := eval.Load(name, aiTools)
		if err != nil {
			return err
		}
		cases[i] = c
	}

	withTools := func(fake []tools.Tool) (assistant.Provider, error) {
		return newProvider(cfg, fake, log.With("component", "claude"))
	}

	failed := 0
	for _, c := range cases {
		res, err := eval.Run(ctx, c, aiTools, withTools)
		if err != nil {
			return err
		}
		printResult(res)
		if !res.Passed() {
			failed++
		}
	}

	fmt.Printf("%d/%d passed (model %s)\n", len(cases)-failed, len(cases), cfg.ClaudeModel)
	if failed > 0 {
		return fmt.Errorf("%d eval cases failed", failed)
	}
	return nil
}

// printResult prints one case: the tools called, the answer and the verdict.
func printResult(res eval.Result) {
	called := make([]string, len(res.Calls))
	for i, call := range res.Calls {
		called[i] = call.Tool
	}

	fmt.Printf("=== %s\n", res.Case)
	fmt.Printf("calls: %s\n", strings.Join(called, ", "))
	fmt.Printf("answer:\n%s\n", strings.TrimSpace(res.Answer))
	if res.Passed() {
		fmt.Print("PASS\n\n")
		return
	}
	fmt.Printf("FAIL: %s\n\n", strings.Join(res.Failures, "; "))
}
