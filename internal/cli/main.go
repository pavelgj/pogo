package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type Config struct {
	Server string `json:"server"`
	Client string `json:"client"`
	Public string `json:"public"`
	Out    string `json:"out"`
	// Addr is the `pogo dev` listen address. A bare ":port" binds to
	// loopback; use "0.0.0.0:port" to expose the dev server on the network.
	Addr     string `json:"addr"`
	Compiler string `json:"compiler"`
	// Panic selects TinyGo's panic strategy for production builds. The default
	// ("print") keeps recover() working, which ui.ErrorBoundary relies on.
	// "trap" aborts on any panic but saves roughly 30 KB brotli.
	Panic string `json:"panic"`
	// Embed compiles all build assets into the server binary (same as `pogo build --embed`).
	Embed bool `json:"embed"`
	// MaxWasmGzip fails `pogo build` when the gzipped client bundle exceeds it (e.g. "250KB").
	// gzip rather than brotli because pogo always produces it, so the check is reproducible.
	MaxWasmGzip string `json:"maxWasmGzip"`
	// BeforeBuild shell commands run in order at the start of `pogo build`, before
	// public assets are hashed (e.g. generating CSS). A failure aborts the build.
	BeforeBuild []string `json:"beforeBuild"`
	// DevProcesses are long-running shell commands started alongside `pogo dev` and
	// stopped with it (e.g. `tailwindcss --watch`). Their output lands in watched
	// files, so the dev server reloads on its own.
	DevProcesses []string `json:"devProcesses"`
}

func loadConfig(dir string) (Config, error) {
	cfg := Config{
		Server:   "./cmd/server",
		Client:   "./cmd/client",
		Public:   "./public",
		Out:      "./dist",
		Addr:     "127.0.0.1:3000",
		Compiler: "go",
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pogo.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse pogo.json: %w", err)
	}
	switch cfg.Panic {
	case "", "print", "trap":
	default:
		return cfg, fmt.Errorf("pogo.json: panic must be \"print\" or \"trap\", got %q", cfg.Panic)
	}
	if cfg.MaxWasmGzip != "" {
		if _, err := parseSize(cfg.MaxWasmGzip); err != nil {
			return cfg, fmt.Errorf("pogo.json: maxWasmGzip: %w", err)
		}
	}
	for _, c := range append(slices.Clone(cfg.BeforeBuild), cfg.DevProcesses...) {
		if strings.TrimSpace(c) == "" {
			return cfg, fmt.Errorf("pogo.json: beforeBuild/devProcesses entries must be non-empty commands")
		}
	}
	return cfg, nil
}

// Main runs the pogo CLI using os.Args.
func Main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "new":
		err = runNewCmd(args)
	case "dev":
		err = runDevCmd(args)
	case "build":
		err = runBuildCmd(args)
	case "test":
		err = runTestCmd(args)
	case "check":
		err = runCheckCmd(args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}

	if errors.Is(err, flag.ErrHelp) {
		// The flag package already printed the subcommand's usage.
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "pogo %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`pogo - 100% Go full-stack framework CLI

Usage:
  pogo new   <dir> [--module name] [--pogo-dir path]
  pogo dev   [--dir .] [--addr 127.0.0.1:3000] [--compiler go|tinygo]
  pogo build [--dir .] [--out ./dist] [--compiler go|tinygo] [--embed] [--analyze]
  pogo test  [--dir .] [go test args...]
  pogo check [--dir .]   (fails if the client imports heavy packages; prints the import chain)`)
}

func runTestCmd(args []string) error {
	dir := "."
	var pass []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "--help" || a == "-help" {
			// Intercept so users see pogo's flags; `go help testflag` covers the rest.
			fmt.Println("Usage: pogo test [--dir .] [go test args...]\n\nRuns `go test` in --dir (default ./...). See `go help testflag` for test flags.")
			return nil
		}
		if a == "--dir" || a == "-dir" {
			if i+1 >= len(args) {
				return fmt.Errorf("--dir requires a path")
			}
			dir = args[i+1]
			i++
			continue
		}
		if v, ok := strings.CutPrefix(a, "--dir="); ok {
			dir = v
			continue
		}
		if v, ok := strings.CutPrefix(a, "-dir="); ok {
			dir = v
			continue
		}
		pass = append(pass, a)
	}
	testArgs := append([]string{"test"}, pass...)
	if len(pass) == 0 {
		testArgs = append(testArgs, "./...")
	}
	cmd := exec.Command("go", testArgs...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
