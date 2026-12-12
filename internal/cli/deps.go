package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// heavyClientPkgs are std packages that bloat TinyGo bundles or have pogo-native
// replacements. Third-party code reaching them through shared/ is the usual culprit,
// so we report the import chain rather than just the package.
var heavyClientPkgs = map[string]string{
	"encoding/json": "use github.com/pavelgj/pogo/wire",
	"encoding/xml":  "large reflection-based codec",
	"net/http":      "use github.com/pavelgj/pogo/rpc for calls",
	"net/url":       "use app.ParseQuery / app.SplitURL",
	"regexp":        "large in TinyGo; prefer strings-based parsing",
	"text/template": "large; render with ui builders instead",
	"html/template": "large; render with ui builders instead",
}

type depWarning struct {
	Pkg   string
	Hint  string
	Chain []string // client package first, heavy package last
}

func (w depWarning) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "client bundle imports %s (%s)\n", w.Pkg, w.Hint)
	for i, p := range w.Chain {
		if i == 0 {
			fmt.Fprintf(&b, "    %s\n", p)
		} else {
			fmt.Fprintf(&b, "    -> %s\n", p)
		}
	}
	return b.String()
}

// checkClientDeps lists the client's GOOS=js dependency graph (no compilation, ~100ms)
// and returns the shortest import chain to every heavy package it reaches.
func checkClientDeps(dir, clientPkg string) ([]depWarning, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=ImportPath,Imports", clientPkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s: %s", clientPkg, strings.TrimSpace(stderr.String()))
	}

	type listed struct {
		ImportPath string
		Imports    []string
	}
	graph := map[string][]string{}
	var root string
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listed
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("parse go list output: %w", err)
		}
		graph[p.ImportPath] = p.Imports
		root = p.ImportPath // -deps lists dependencies first, the named package last
	}

	// BFS gives the shortest chain, which is the most readable one to report.
	parent := map[string]string{root: ""}
	queue := []string{root}
	var warnings []depWarning
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if hint, heavy := heavyClientPkgs[cur]; heavy {
			var chain []string
			for p := cur; p != ""; p = parent[p] {
				chain = append([]string{p}, chain...)
			}
			warnings = append(warnings, depWarning{Pkg: cur, Hint: hint, Chain: chain})
			continue // don't report heavy packages only reachable through another one
		}
		for _, imp := range graph[cur] {
			if _, seen := parent[imp]; !seen {
				parent[imp] = cur
				queue = append(queue, imp)
			}
		}
	}
	return warnings, nil
}

// printDepWarnings runs the dependency check and prints any findings to stderr.
// It never fails the caller: a broken package will surface in the real build.
func printDepWarnings(dir, clientPkg string) {
	warnings, err := checkClientDeps(dir, clientPkg)
	if err != nil {
		return
	}
	for _, w := range warnings {
		fmt.Fprint(os.Stderr, "warning: "+w.String())
	}
}

// runCheckCmd is a CI-friendly gate: it exits non-zero when the client reaches a heavy package.
func runCheckCmd(args []string) error {
	fsFlags := flag.NewFlagSet("check", flag.ContinueOnError)
	dir := fsFlags.String("dir", ".", "project directory")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(*dir)
	if err != nil {
		return err
	}
	warnings, err := checkClientDeps(*dir, cfg.Client)
	if err != nil {
		return err
	}
	if len(warnings) == 0 {
		fmt.Printf("ok: %s has no heavy client imports\n", cfg.Client)
		return nil
	}
	for _, w := range warnings {
		fmt.Fprint(os.Stderr, w.String())
	}
	return fmt.Errorf("%d heavy client import(s) found", len(warnings))
}

// parseSize parses "250KB", "1.5MB", or a plain byte count (1 KB = 1024 bytes).
func parseSize(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	mult := float64(1)
	switch {
	case strings.HasSuffix(s, "MB"):
		mult, s = 1<<20, strings.TrimSuffix(s, "MB")
	case strings.HasSuffix(s, "KB"):
		mult, s = 1<<10, strings.TrimSuffix(s, "KB")
	case strings.HasSuffix(s, "B"):
		s = strings.TrimSuffix(s, "B")
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q (expected e.g. \"250KB\")", s)
	}
	return int64(n * mult), nil
}
