package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type pkgSize struct {
	pkg   string
	code  int64
	data  int64
	total int64
}

func analyzeWASM(dir string, cfg Config) error {
	clientPkg, compiler := cfg.Client, cfg.Compiler
	if compiler != "tinygo" {
		fmt.Println("Bundle analysis: re-run with --compiler=tinygo --analyze for per-package WASM size breakdown.")
		return nil
	}

	tmpOut := filepath.Join(os.TempDir(), fmt.Sprintf("pogo-analyze-%d.wasm", os.Getpid()))
	defer os.Remove(tmpOut)

	args := append([]string{"build", "-target", "wasm", "-opt=z"}, tinygoPanicArgs(cfg)...)
	args = append(args, "-size=full", "-o", tmpOut, clientPkg)
	cmd := exec.Command("tinygo", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tinygo -size=full failed: %s", strings.TrimSpace(out.String()))
	}

	var rows []pkgSize
	var grandTotal int64
	var warnings []string

	for _, line := range strings.Split(out.String(), "\n") {
		fields := strings.Fields(line)
		// Expected table row: <code> <rodata> <data> <bss> | <flash> <ram> | <package...>
		pipeIdx := -1
		pipeCount := 0
		for i, f := range fields {
			if f == "|" {
				pipeCount++
				if pipeCount == 2 {
					pipeIdx = i
					break
				}
			}
		}
		if pipeIdx < 0 || pipeIdx+1 >= len(fields) || len(fields) < 8 {
			continue
		}
		pkg := strings.Join(fields[pipeIdx+1:], " ")
		if pkg == "package" || pkg == "total" || pkg == "(padding)" {
			if pkg == "total" && len(fields) >= 6 {
				if t, err := strconv.ParseInt(fields[5], 10, 64); err == nil {
					grandTotal = t
				}
			}
			continue
		}
		code, err1 := strconv.ParseInt(fields[0], 10, 64)
		data, err2 := strconv.ParseInt(fields[2], 10, 64)
		flash, err3 := strconv.ParseInt(fields[5], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || flash == 0 {
			continue
		}
		rows = append(rows, pkgSize{pkg: pkg, code: code, data: data, total: flash})
		if pkg == "encoding/json" || pkg == "encoding/json/v2" || pkg == "net/http" || pkg == "regexp" {
			warnings = append(warnings, fmt.Sprintf("heavy client import detected: %s (%s)", pkg, formatBytes(flash)))
		}
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].total > rows[j].total })
	if grandTotal == 0 {
		for _, r := range rows {
			grandTotal += r.total
		}
	}

	fmt.Println("Top packages in TinyGo WASM (pre-wasm-opt flash size):")
	limit := min(15, len(rows))
	for _, r := range rows[:limit] {
		pct := 0.0
		if grandTotal > 0 {
			pct = float64(r.total) * 100 / float64(grandTotal)
		}
		fmt.Printf("  %-42s %9s  (%4.1f%%)\n", r.pkg, formatBytes(r.total), pct)
	}
	if len(warnings) > 0 {
		fmt.Println("\nSize warnings:")
		for _, w := range warnings {
			fmt.Println("  ! " + w)
		}
	}
	return nil
}
