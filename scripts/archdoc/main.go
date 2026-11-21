//go:build ignore

// Command archdoc regenerates the generated sections of docs/architecture/packages.md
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
	docPath  = "docs/architecture/packages.md"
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

// domain returns the domain of a feature package (internal/<domain>/<feature>),
// or "" for cmd/* and shared infrastructure (internal/<name>).
func domain(path string) string {
	parts := strings.Split(path, "/")
	if len(parts) == 3 && parts[0] == "internal" {
		return parts[1]
	}
	return ""
}

func isInfra(path string) bool {
	return strings.HasPrefix(path, "internal/") && domain(path) == ""
}

// graph draws feature packages grouped by domain, with only feature → feature
// imports. cmd/* (imports everything; wiring is in overview.md) and shared
// infrastructure (used by every feature) are left out to keep it readable.
func graph(pkgs []pkg) string {
	byDomain := map[string][]pkg{}
	var domains, infra []string
	for _, p := range pkgs {
		d := domain(p.ImportPath)
		switch {
		case d != "":
			if byDomain[d] == nil {
				domains = append(domains, d)
			}
			byDomain[d] = append(byDomain[d], p)
		case isInfra(p.ImportPath):
			infra = append(infra, "`"+strings.TrimPrefix(p.ImportPath, "internal/")+"`")
		}
	}
	sort.Strings(domains)

	var b strings.Builder
	b.WriteString("```mermaid\nflowchart LR\n")
	for _, d := range domains {
		fmt.Fprintf(&b, "  subgraph %s\n", d)
		for _, p := range byDomain[d] {
			fmt.Fprintf(&b, "    %s[%q]\n", id(p.ImportPath), strings.TrimPrefix(p.ImportPath, "internal/"))
		}
		b.WriteString("  end\n")
	}
	for _, d := range domains {
		for _, p := range byDomain[d] {
			imps := append([]string(nil), p.Imports...)
			sort.Strings(imps)
			for _, imp := range imps {
				imp = strings.TrimPrefix(imp, module)
				if domain(imp) != "" {
					fmt.Fprintf(&b, "  %s --> %s\n", id(p.ImportPath), id(imp))
				}
			}
		}
	}
	b.WriteString("```\n\n")
	fmt.Fprintf(&b, "Not drawn: `cmd/*` (wires everything) and the shared infrastructure every\nfeature may use: %s.\n", strings.Join(infra, ", "))
	return b.String()
}

// table lists packages grouped as Commands, one block per domain, then
// Infrastructure, each with its package synopsis minus the "Package x" prefix.
func table(pkgs []pkg) string {
	var cmds, infra []pkg
	byDomain := map[string][]pkg{}
	var domains []string
	for _, p := range pkgs {
		switch d := domain(p.ImportPath); {
		case strings.HasPrefix(p.ImportPath, "cmd/"):
			cmds = append(cmds, p)
		case d != "":
			if byDomain[d] == nil {
				domains = append(domains, d)
			}
			byDomain[d] = append(byDomain[d], p)
		default:
			infra = append(infra, p)
		}
	}
	sort.Strings(domains)

	var b strings.Builder
	b.WriteString("| Package | What it does |\n|---|---|\n")
	section := func(title string, list []pkg) {
		fmt.Fprintf(&b, "| **%s** | |\n", title)
		for _, p := range list {
			name := strings.TrimPrefix(p.ImportPath, "internal/")
			fmt.Fprintf(&b, "| `%s` | %s |\n", name, synopsis(p.Doc))
		}
	}
	section("Commands", cmds)
	for _, d := range domains {
		section(d, byDomain[d])
	}
	section("Infrastructure", infra)
	return b.String()
}

// synopsis turns "Package foo does x." / "Command foo does x." into "Does x."
// and "Package foo is the x." into "The x.".
func synopsis(doc string) string {
	doc = strings.TrimSpace(doc)
	if f := strings.Fields(doc); len(f) > 2 && (f[0] == "Package" || f[0] == "Command") {
		rest := strings.TrimPrefix(strings.Join(f[2:], " "), "is ") // "is the X" → "The X"
		doc = strings.ToUpper(rest[:1]) + rest[1:]
	}
	return strings.ReplaceAll(doc, "|", "\\|")
}

func replace(doc, name, body string) (string, error) {
	begin, end := fmt.Sprintf(beginTag, name), fmt.Sprintf(endTag, name)
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		return "", fmt.Errorf("markers %q / %q not found in %s", begin, end, docPath)
	}
	return doc[:i+len(begin)] + "\n" + body + doc[j:], nil
}
