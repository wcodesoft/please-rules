package bundle

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"tools/please_ts/bunenv"
)

// Options holds configuration for bundling JavaScript/TypeScript assets with Bun.
type Options struct {
	Bun        string
	Out        string
	Main       string
	Srcs       []string
	Deps       []string
	ModuleName string
	Format     string // "esm" | "iife" | "cjs"
	Target     string // "browser" | "bun" | "node" (defaults to "browser" for iife)
	Minify     bool
	Sourcemap  bool
	Flags      []string
	ExtraPaths map[string]string
}

// Run bundles the source files and all staged dependencies into a single asset using `bun build`.
func Run(opts Options) error {
	if opts.Main == "" {
		return fmt.Errorf("main entry point must be specified for ts_bundle")
	}
	if opts.Out == "" {
		return fmt.Errorf("output bundle path must be specified for ts_bundle")
	}

	if err := os.MkdirAll(filepath.Dir(opts.Out), 0755); err != nil {
		return err
	}

	bunBin := opts.Bun
	if bunBin == "" {
		bunBin = "bun"
	}

	env, err := bunenv.Prepare(bunenv.Options{
		WorkDir:    ".",
		ModuleName: opts.ModuleName,
		Srcs:       opts.Srcs,
		Deps:       opts.Deps,
		ExtraPaths: opts.ExtraPaths,
	})
	if err != nil {
		return fmt.Errorf("failed preparing bundle environment: %w", err)
	}
	defer env.Cleanup()

	args := buildBunArgs(opts, env.TsConfigPath)
	cmd := exec.Command(bunBin, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("bun build failed: %w", err)
	}
	return nil
}

func buildBunArgs(opts Options, tsConfigPath string) []string {
	args := []string{
		"--tsconfig-override=" + tsConfigPath,
		"--no-install",
		"build",
		opts.Main,
		"--outfile=" + opts.Out,
	}
	if opts.Format != "" {
		args = append(args, "--format="+opts.Format)
	}
	target := opts.Target
	if target == "" && opts.Format == "iife" {
		target = "browser"
	}
	if target != "" {
		args = append(args, "--target="+target)
	}
	if opts.Minify {
		args = append(args, "--minify")
	}
	if opts.Sourcemap {
		args = append(args, "--sourcemap=linked")
	}
	args = append(args, opts.Flags...)
	return args
}
