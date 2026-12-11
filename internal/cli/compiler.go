package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func checkToolchain(compiler string) error {
	out, err := exec.Command("go", "version").Output()
	if err != nil {
		return fmt.Errorf("go not found in PATH (pogo requires Go 1.27+)")
	}
	if maj, min, ok := parseGoVersion(string(out)); ok {
		if maj < 1 || (maj == 1 && min < 27) {
			return fmt.Errorf("pogo requires Go 1.27+ for generic methods (found go%d.%d)", maj, min)
		}
	}

	if compiler == "tinygo" {
		tout, err := exec.Command("tinygo", "version").Output()
		if err != nil {
			return fmt.Errorf("tinygo not found in PATH (install TinyGo 0.42+ or use --compiler=go)")
		}
		if maj, min, ok := parseTinyGoVersion(string(tout)); ok {
			if maj == 0 && min < 42 {
				return fmt.Errorf("pogo requires TinyGo 0.42+ for Go 1.27 generic methods (found tinygo %d.%d)", maj, min)
			}
		}
	}
	return nil
}

func parseGoVersion(s string) (int, int, bool) {
	for _, field := range strings.Fields(s) {
		if v, ok := strings.CutPrefix(field, "go"); ok {
			parts := strings.Split(v, ".")
			if len(parts) >= 2 {
				maj, err1 := strconv.Atoi(parts[0])
				min, err2 := strconv.Atoi(parts[1])
				if err1 == nil && err2 == nil {
					return maj, min, true
				}
			}
		}
	}
	return 0, 0, false
}

func parseTinyGoVersion(s string) (int, int, bool) {
	fields := strings.Fields(s)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "version" {
			parts := strings.Split(fields[i+1], ".")
			if len(parts) >= 2 {
				maj, err1 := strconv.Atoi(parts[0])
				min, err2 := strconv.Atoi(parts[1])
				if err1 == nil && err2 == nil {
					return maj, min, true
				}
			}
		}
	}
	return 0, 0, false
}

func buildWASM(dir string, cfg Config, outPath string, prod bool) error {
	clientPkg, compiler := cfg.Client, cfg.Compiler
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}

	var cmd *exec.Cmd
	switch compiler {
	case "", "go":
		args := []string{"build"}
		if prod {
			args = append(args, "-ldflags=-s -w")
		}
		args = append(args, "-o", outPath, clientPkg)
		cmd = exec.Command("go", args...)
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	case "tinygo":
		if _, err := exec.LookPath("tinygo"); err != nil {
			return fmt.Errorf("tinygo not found in PATH (install tinygo or use --compiler=go)")
		}
		args := []string{"build", "-target", "wasm"}
		if prod {
			args = append(args, "-opt=z", "-no-debug")
			args = append(args, tinygoPanicArgs(cfg)...)
		} else {
			args = append(args, "-opt=1")
		}
		args = append(args, "-o", outPath, clientPkg)
		cmd = exec.Command("tinygo", args...)
	default:
		return fmt.Errorf("unsupported compiler %q (expected go or tinygo)", compiler)
	}

	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("client wasm build failed:\n%s", strings.TrimSpace(out.String()))
	}
	// Run Binaryen's wasm-opt -Oz on TinyGo prod bundles when installed.
	// Only enable browser-universal WASM features (avoid --all-features, which can emit
	// experimental opcodes rejected by V8/browsers).
	if prod && compiler == "tinygo" {
		if wasmOpt, err := exec.LookPath("wasm-opt"); err == nil {
			optOut := outPath + ".opt"
			optCmd := exec.Command(wasmOpt, "-Oz",
				"--enable-bulk-memory",
				"--enable-sign-ext",
				"--enable-mutable-globals",
				"--enable-nontrapping-float-to-int",
				outPath, "-o", optOut,
			)
			var optBuf bytes.Buffer
			optCmd.Stdout = &optBuf
			optCmd.Stderr = &optBuf
			if err := optCmd.Run(); err == nil {
				_ = os.Rename(optOut, outPath)
			} else {
				_ = os.Remove(optOut)
			}
		}
	}
	return nil
}

// tinygoPanicArgs returns the -panic flag for prod TinyGo builds. Trap mode turns
// every panic into a wasm `unreachable`, so recover() (and ErrorBoundary) stop
// working; it is opt-in via pogo.json.
func tinygoPanicArgs(cfg Config) []string {
	if cfg.Panic == "trap" {
		return []string{"-panic=trap"}
	}
	return nil
}

func buildServer(dir, serverPkg, outPath string, prod bool) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	args := []string{"build"}
	if prod {
		args = append(args, "-ldflags=-s -w")
	}
	args = append(args, "-o", outPath, serverPkg)
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("server build failed:\n%s", strings.TrimSpace(out.String()))
	}
	return nil
}

func findWasmExec(compiler string) (string, error) {
	switch compiler {
	case "", "go":
		out, err := exec.Command("go", "env", "GOROOT").Output()
		if err != nil {
			return "", fmt.Errorf("go env GOROOT: %w", err)
		}
		goroot := strings.TrimSpace(string(out))
		// Go 1.24+ moved wasm_exec.js from misc/wasm to lib/wasm.
		candidates := []string{
			filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"),
			filepath.Join(goroot, "misc", "wasm", "wasm_exec.js"),
		}
		for _, p := range candidates {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
		return "", fmt.Errorf("wasm_exec.js not found under GOROOT %q", goroot)

	case "tinygo":
		out, err := exec.Command("tinygo", "env", "TINYGOROOT").Output()
		if err != nil {
			return "", fmt.Errorf("tinygo env TINYGOROOT: %w", err)
		}
		root := strings.TrimSpace(string(out))
		p := filepath.Join(root, "targets", "wasm_exec.js")
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("tinygo wasm_exec.js not found at %q", p)
		}
		return p, nil

	default:
		return "", fmt.Errorf("unsupported compiler %q", compiler)
	}
}
