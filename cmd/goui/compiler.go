package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func buildWASM(dir, clientPkg, outPath, compiler string, prod bool) error {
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
			args = append(args, "-opt=z", "-no-debug", "-panic=trap")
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
