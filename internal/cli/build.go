package cli

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pavelgj/pogo/app"
)

func runBuildCmd(args []string) error {
	fsFlags := flag.NewFlagSet("build", flag.ContinueOnError)
	dir := fsFlags.String("dir", ".", "project directory")
	outOverride := fsFlags.String("out", "", "output directory (overrides pogo.json)")
	compilerOverride := fsFlags.String("compiler", "", "wasm compiler: go or tinygo")
	analyze := fsFlags.Bool("analyze", false, "print per-package WASM size breakdown (TinyGo)")
	embedAssets := fsFlags.Bool("embed", false, "compile all assets into the server binary (single-file dist)")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(absDir)
	if err != nil {
		return err
	}
	if *outOverride != "" {
		cfg.Out = *outOverride
	}
	if *compilerOverride != "" {
		cfg.Compiler = *compilerOverride
	}
	if *embedAssets {
		cfg.Embed = true
	}
	if err := checkToolchain(cfg.Compiler); err != nil {
		return err
	}

	start := time.Now()
	if err := runBeforeBuild(absDir, cfg.BeforeBuild); err != nil {
		return err
	}
	printDepWarnings(absDir, cfg.Client)
	outDir := cfg.Out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(absDir, outDir)
	}
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	pogoAssetsDir := filepath.Join(outDir, "_pogo")
	if err := os.MkdirAll(pogoAssetsDir, 0o755); err != nil {
		return err
	}

	// 1. Build WASM client bundle.
	tmpWasm := filepath.Join(pogoAssetsDir, "app.tmp.wasm")
	if err := buildWASM(absDir, cfg, tmpWasm, true); err != nil {
		return err
	}
	wasmHash, wasmSize, err := hashFile(tmpWasm)
	if err != nil {
		return err
	}
	wasmFilename := fmt.Sprintf("app.%s.wasm", wasmHash)
	wasmFinal := filepath.Join(pogoAssetsDir, wasmFilename)
	if err := os.Rename(tmpWasm, wasmFinal); err != nil {
		return err
	}
	wasmGzSize, err := gzipFile(wasmFinal, wasmFinal+".gz")
	if err != nil {
		return err
	}
	if cfg.MaxWasmGzip != "" {
		// Checked before the server is linked: a failed budget must not leave a
		// runnable dist/server behind for Makefiles/CI to mistake for a fresh build.
		limit, err := parseSize(cfg.MaxWasmGzip)
		if err != nil {
			return err
		}
		if wasmGzSize > limit {
			if err := os.RemoveAll(outDir); err != nil {
				return err
			}
			if *analyze {
				if err := analyzeWASM(absDir, cfg); err != nil {
					fmt.Fprintf(os.Stderr, "analyze warning: %v\n", err)
				}
				fmt.Println()
			}
			return fmt.Errorf("client bundle is %s gzipped, over the maxWasmGzip budget of %s (run with --compiler tinygo --analyze to see what grew)", formatBytes(wasmGzSize), formatBytes(limit))
		}
	}
	wasmBrSize := brotliFileIfAvailable(wasmFinal, wasmFinal+".br")

	// 2. Copy and content-hash wasm_exec.js.
	wasmExecSrc, err := findWasmExec(cfg.Compiler)
	if err != nil {
		return err
	}
	execHash, execSize, err := hashFile(wasmExecSrc)
	if err != nil {
		return err
	}
	execFilename := fmt.Sprintf("wasm_exec.%s.js", execHash)
	if err := copyFile(wasmExecSrc, filepath.Join(pogoAssetsDir, execFilename)); err != nil {
		return err
	}

	// 3. Copy and content-hash public assets.
	manifest := app.Manifest{
		WasmPath:     "/_pogo/" + wasmFilename,
		WasmExecPath: "/_pogo/" + execFilename,
		AssetMap:     make(map[string]string),
	}
	pubSrc := cfg.Public
	if !filepath.IsAbs(pubSrc) {
		pubSrc = filepath.Join(absDir, pubSrc)
	}
	if info, err := os.Stat(pubSrc); err == nil && info.IsDir() {
		pubOut := filepath.Join(outDir, "public")
		if err := copyHashedPublic(pubSrc, pubOut, manifest.AssetMap); err != nil {
			return err
		}
	}

	// 4. Write manifest.json.
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return err
	}

	// 5. Build production server binary.
	serverOut := filepath.Join(outDir, "server")
	if cfg.Embed {
		if err := buildEmbeddedServer(absDir, cfg.Server, outDir, serverOut); err != nil {
			return err
		}
		// Everything now lives inside the binary; leave only it behind.
		for _, name := range []string{"_pogo", "public", "manifest.json"} {
			if err := os.RemoveAll(filepath.Join(outDir, name)); err != nil {
				return err
			}
		}
	} else if err := buildServer(absDir, cfg.Server, serverOut, true); err != nil {
		return err
	}
	serverInfo, err := os.Stat(serverOut)
	if err != nil {
		return err
	}

	fmt.Printf("pogo build complete in %s (compiler=%s)\n\n", time.Since(start).Round(time.Millisecond), cfg.Compiler)
	prefix := ""
	if cfg.Embed {
		prefix = "(embedded) "
	}
	if wasmBrSize > 0 {
		fmt.Printf("  %-34s %10s  (gzip: %s, brotli: %s)\n", prefix+"_pogo/"+wasmFilename, formatBytes(wasmSize), formatBytes(wasmGzSize), formatBytes(wasmBrSize))
	} else {
		fmt.Printf("  %-34s %10s  (gzip: %s)\n", prefix+"_pogo/"+wasmFilename, formatBytes(wasmSize), formatBytes(wasmGzSize))
	}
	fmt.Printf("  %-34s %10s\n", prefix+"_pogo/"+execFilename, formatBytes(execSize))
	fmt.Printf("  %-34s %10s\n", "server", formatBytes(serverInfo.Size()))
	for orig, hashed := range manifest.AssetMap {
		fmt.Printf("  %-34s -> %s\n", prefix+orig, hashed)
	}
	fmt.Printf("\nRun production server:\n  %s\n", serverOut)
	if *analyze {
		fmt.Println()
		if err := analyzeWASM(absDir, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "analyze warning: %v\n", err)
		}
	}
	return nil
}

// copyHashedPublic skips dotfiles and dot-directories (.DS_Store, .env, .git) so they
// are never shipped; .well-known is the one dot-directory that is meant to be public.
// Only regular files are copied.
func copyHashedPublic(srcRoot, dstRoot string, assetMap map[string]string) error {
	return filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != srcRoot && strings.HasPrefix(d.Name(), ".") && !(d.IsDir() && d.Name() == ".well-known") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Symlinks (and other non-regular files) are skipped: copying would follow a
		// link to wherever it points, shipping files from outside public/.
		if !d.Type().IsRegular() {
			fmt.Fprintf(os.Stderr, "warning: skipping non-regular file in public/: %s\n", path)
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		h, _, err := hashFile(path)
		if err != nil {
			return err
		}
		ext := filepath.Ext(rel)
		base := strings.TrimSuffix(rel, ext)
		hashedRel := fmt.Sprintf("%s.%s%s", base, h, ext)

		dstPath := filepath.Join(dstRoot, hashedRel)
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, dstPath); err != nil {
			return err
		}
		// Also keep the original name so hardcoded /public/... URLs keep working.
		if err := copyFile(path, filepath.Join(dstRoot, rel)); err != nil {
			return err
		}
		assetMap["/public/"+filepath.ToSlash(rel)] = "/public/" + filepath.ToSlash(hashedRel)
		return nil
	})
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil))[:10], n, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func gzipFile(src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	gw, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		out.Close()
		return 0, err
	}
	if _, err := io.Copy(gw, in); err != nil {
		gw.Close()
		out.Close()
		return 0, err
	}
	if err := gw.Close(); err != nil {
		out.Close()
		return 0, err
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	info, err := os.Stat(dst)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func brotliFileIfAvailable(src, dst string) int64 {
	brBin, err := exec.LookPath("brotli")
	if err != nil {
		return 0
	}
	cmd := exec.Command(brBin, "-q", "11", "-f", "-o", dst, src)
	if err := cmd.Run(); err != nil {
		_ = os.Remove(dst)
		return 0
	}
	info, err := os.Stat(dst)
	if err != nil {
		return 0
	}
	return info.Size()
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
