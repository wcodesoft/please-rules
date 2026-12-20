package binary

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"tools/please_ts/bunenv"
)

// Options holds configuration for compiling a standalone executable via `bun build --compile`.
type Options struct {
	Bun        string
	Out        string
	Main       string
	Srcs       []string
	Deps       []string
	ModuleName string
	Trim       bool
	Flags      []string
}

// Run compiles the TypeScript program into a standalone native executable offline.
func Run(opts Options) error {
	if opts.Main == "" {
		return fmt.Errorf("main entry point must be specified for ts_binary")
	}
	if opts.Out == "" {
		return fmt.Errorf("output binary path must be specified for ts_binary")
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
	})
	if err != nil {
		return fmt.Errorf("failed preparing binary environment: %w", err)
	}
	defer env.Cleanup()

	if err := os.MkdirAll(filepath.Dir(opts.Out), 0755); err != nil {
		return err
	}

	args := buildCompileArgs(opts, env.TsConfigPath)
	cmd := exec.Command(bunBin, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("bun build --compile failed: %w", err)
	}
	return nil
}

func buildCompileArgs(opts Options, tsConfigPath string) []string {
	args := []string{
		"--tsconfig-override=" + tsConfigPath,
		"--no-install",
		"build",
		"--compile",
	}
	if opts.Trim {
		args = append(args, "--trim")
	}
	args = append(args, opts.Main, "--outfile="+opts.Out)
	args = append(args, opts.Flags...)
	return args
}
