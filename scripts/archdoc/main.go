//go:build ignore

// Command archdoc regenerates the generated sections of docs/ARCHITECTURE.md
// (package dependency graph and package table) from the Go source.
//
//	go run scripts/archdoc/main.go          # rewrite the file
//	go run scripts/archdoc/main.go -check   # exit 1 if the file is stale
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

const (
	module   = "github.com/accruett/trading/"
	docPath  = "docs/ARCHITECTURE.md"
	beginTag = "<!-- BEGIN GENERATED:%s -->"
	endTag   = "<!-- END GENERATED:%s -->"
)

type pkg struct {
	ImportPath string
	Doc        string
	Imports    []string
}

func main() {
	check := flag.Bool("check", false, "fail if the file is out of date instead of rewriting it")
	flag.Parse()
	if err := run(*check); err != nil {
		fmt.Fprintln(os.Stderr, "archdoc:", err)
		os.Exit(1)
	}
}

func run(check bool) error {
	pkgs, err := listPackages()
	if err != nil {
		return err
	}
	src, err := os.ReadFile(docPath)
	if err != nil {
		return err
	}
	out := string(src)
	for name, body := range map[string]string{"graph": graph(pkgs), "table": table(pkgs)} {
		if out, err = replace(out, name, body); err != nil {
			return err
		}
	}
	if check {
		if out != string(src) {
			return fmt.Errorf("%s is stale; run `make arch` and commit the result", docPath)
		}
		return nil
	}
	return os.WriteFile(docPath, []byte(out), 0o644)
}

func listPackages() ([]pkg, error) {
	cmd := exec.Command("go", "list", "-json=ImportPath,Doc,Imports", "./cmd/...", "./internal/...")
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var pkgs []pkg
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		p.ImportPath = strings.TrimPrefix(p.ImportPath, module)
		pkgs = append(pkgs, p)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].ImportPath < pkgs[j].ImportPath })
	return pkgs, nil
}

func id(path string) string { return strings.NewReplacer("/", "_", ".", "_").Replace(path) }

func graph(pkgs []pkg) string {
	var b strings.Builder
	b.WriteString("```mermaid\nflowchart LR\n")
	var cmds, libs []pkg
	for _, p := range pkgs {
		if strings.HasPrefix(p.ImportPath, "cmd/") {
			cmds = append(cmds, p)
		} else {
			libs = append(libs, p)
		}
	}
	b.WriteString("  subgraph cmd\n")
	for _, p := range cmds {
		fmt.Fprintf(&b, "    %s[%q]\n", id(p.ImportPath), p.ImportPath)
	}
	b.WriteString("  end\n  subgraph internal\n")
	for _, p := range libs {
		fmt.Fprintf(&b, "    %s[%q]\n", id(p.ImportPath), strings.TrimPrefix(p.ImportPath, "internal/"))
	}
	b.WriteString("  end\n")
	known := map[string]bool{}
	for _, p := range pkgs {
		known[p.ImportPath] = true
	}
	for _, p := range pkgs {
		imps := append([]string(nil), p.Imports...)
		sort.Strings(imps)
		for _, imp := range imps {
			imp = strings.TrimPrefix(imp, module)
			if known[imp] {
				fmt.Fprintf(&b, "  %s --> %s\n", id(p.ImportPath), id(imp))
			}
		}
	}
	b.WriteString("```\n")
	return b.String()
}

func table(pkgs []pkg) string {
	var b strings.Builder
	b.WriteString("| Package | What it does |\n|---|---|\n")
	for _, p := range pkgs {
		doc := strings.TrimSpace(p.Doc)
		doc = strings.ReplaceAll(doc, "|", "\\|")
		fmt.Fprintf(&b, "| `%s` | %s |\n", p.ImportPath, doc)
	}
	return b.String()
}

func replace(doc, name, body string) (string, error) {
	begin, end := fmt.Sprintf(beginTag, name), fmt.Sprintf(endTag, name)
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		return "", fmt.Errorf("markers %q / %q not found in %s", begin, end, docPath)
	}
	return doc[:i+len(begin)] + "\n" + body + doc[j:], nil
}
