package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"tools/please_ts/binary"
	"tools/please_ts/bundle"
	"tools/please_ts/compile"
	"tools/please_ts/css"
	"tools/please_ts/dev"
	"tools/please_ts/testrunner"
	"tools/please_ts/unpack"
)

func handleCompile(args []string) error {
	cmd := flag.NewFlagSet("compile", flag.ContinueOnError)
	cmd.Usage = func() {
		fmt.Fprintf(cmd.Output(), "Usage:\n  please_ts compile [options] [-- sources...]\n\nOptions:\n")
		cmd.PrintDefaults()
	}
	out := cmd.String("out", "", "Output path/directory for the compiled library")
	srcsFlag := cmd.String("srcs", "", "Comma-separated sources")
	depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
	tsc := cmd.String("tsc", "tsc", "Path to tsc binary")
	moduleName := cmd.String("module-name", "", "Module name or package specifier alias")
	flags := cmd.String("flags", "", "Additional tsc flags")
	vitestDir := cmd.String("vitest-dir", "", "Path to hermetic Vitest toolchain directory")
	embedDeps := cmd.Bool("embed-deps", false, "Copy the transitive dependencies into the output, so a consumer that stages only this output finds them")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
	srcs = append(srcs, cmd.Args()...)

	deps := compile.ExpandCommaSeparated([]string{*depsFlag})

	var extraFlags []string
	if *flags != "" {
		extraFlags = strings.Fields(*flags)
	}

	opts := compile.Options{
		Tsc:        *tsc,
		Out:        *out,
		Srcs:       srcs,
		Deps:       deps,
		EmbedDeps:  *embedDeps,
		ModuleName: *moduleName,
		Flags:      extraFlags,
		VitestDir:  *vitestDir,
	}
	return compile.Run(opts)
}

func handleBundle(args []string) error {
	cmd := flag.NewFlagSet("bundle", flag.ContinueOnError)
	cmd.Usage = func() {
		fmt.Fprintf(cmd.Output(), "Usage:\n  please_ts bundle [options] [-- sources...]\n\nOptions:\n")
		cmd.PrintDefaults()
	}
	out := cmd.String("out", "", "Output bundle path")
	main := cmd.String("main", "", "Main entry point file")
	srcsFlag := cmd.String("srcs", "", "Comma-separated sources")
	depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
	bun := cmd.String("bun", "bun", "Path to bun binary")
	moduleName := cmd.String("module-name", "", "Module name alias")
	format := cmd.String("format", "esm", "Bundle format (esm, iife, or cjs)")
	target := cmd.String("target", "", "Bundle target (browser, bun, or node)")
	minify := cmd.Bool("minify", false, "Minify bundled output")
	sourcemap := cmd.Bool("sourcemap", false, "Generate source map")
	flags := cmd.String("flags", "", "Additional bun build flags")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
	srcs = append(srcs, cmd.Args()...)
	deps := compile.ExpandCommaSeparated([]string{*depsFlag})

	var extraFlags []string
	if *flags != "" {
		extraFlags = strings.Fields(*flags)
	}

	opts := bundle.Options{
		Bun:        *bun,
		Out:        *out,
		Main:       *main,
		Srcs:       srcs,
		Deps:       deps,
		ModuleName: *moduleName,
		Format:     *format,
		Target:     *target,
		Minify:     *minify,
		Sourcemap:  *sourcemap,
		Flags:      extraFlags,
	}
	return bundle.Run(opts)
}

func handleCSS(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("expected subcommand for 'please_ts css': 'compile' or 'bundle'")
	}
	switch args[0] {
	case "compile":
		cmd := flag.NewFlagSet("css compile", flag.ContinueOnError)
		name := cmd.String("name", "", "CSS library identifier")
		out := cmd.String("out", "", "Output directory for the compiled CSS library")
		srcsFlag := cmd.String("srcs", "", "Comma-separated CSS sources")
		depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
		if err := cmd.Parse(args[1:]); err != nil {
			return err
		}
		srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
		srcs = append(srcs, cmd.Args()...)
		deps := compile.ExpandCommaSeparated([]string{*depsFlag})
		return css.Compile(css.CompileOptions{
			Name: *name,
			Out:  *out,
			Srcs: srcs,
			Deps: deps,
		})
	case "bundle":
		cmd := flag.NewFlagSet("css bundle", flag.ContinueOnError)
		out := cmd.String("out", "", "Output CSS bundle path")
		srcsFlag := cmd.String("srcs", "", "Comma-separated CSS sources")
		depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
		minify := cmd.Bool("minify", true, "Minify bundled CSS")
		sourcemap := cmd.Bool("sourcemap", false, "Generate CSS source map")
		allowOverrides := cmd.Bool("allow-overrides", false, "Allow duplicate selectors or variables across CSS files")
		allowUndefinedVars := cmd.String("allow-undefined-vars", "", "Comma-separated custom properties (or prefixes ending in *) that are used with var() but set outside the stylesheets")
		bunBinary := cmd.String("bun", "", "Path to bun executable")
		flags := cmd.String("flags", "", "Additional bun build flags")
		if err := cmd.Parse(args[1:]); err != nil {
			return err
		}
		srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
		srcs = append(srcs, cmd.Args()...)
		deps := compile.ExpandCommaSeparated([]string{*depsFlag})
		var extraFlags []string
		if *flags != "" {
			extraFlags = strings.Fields(*flags)
		}
		return css.Bundle(css.BundleOptions{
			Out:                *out,
			Srcs:               srcs,
			Deps:               deps,
			Minify:             *minify,
			Sourcemap:          *sourcemap,
			AllowOverride:      *allowOverrides,
			AllowUndefinedVars: compile.ExpandCommaSeparated([]string{*allowUndefinedVars}),
			BunBinary:          *bunBinary,
			Flags:              extraFlags,
		})
	default:
		return fmt.Errorf("unknown subcommand %q for 'please_ts css' (want 'compile' or 'bundle')", args[0])
	}
}

func handleBinary(args []string) error {
	cmd := flag.NewFlagSet("binary", flag.ContinueOnError)
	cmd.Usage = func() {
		fmt.Fprintf(cmd.Output(), "Usage:\n  please_ts binary [options] [-- sources...]\n\nOptions:\n")
		cmd.PrintDefaults()
	}
	out := cmd.String("out", "", "Output binary executable path")
	main := cmd.String("main", "", "Main entry point file")
	srcsFlag := cmd.String("srcs", "", "Comma-separated sources")
	depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
	bun := cmd.String("bun", "bun", "Path to bun binary")
	moduleName := cmd.String("module-name", "", "Module name alias")
	trim := cmd.Bool("trim", true, "Pass --trim to bun build --compile to strip unused runtime APIs")
	flags := cmd.String("flags", "", "Additional bun build --compile flags")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
	srcs = append(srcs, cmd.Args()...)
	deps := compile.ExpandCommaSeparated([]string{*depsFlag})

	var extraFlags []string
	if *flags != "" {
		extraFlags = strings.Fields(*flags)
	}

	opts := binary.Options{
		Bun:        *bun,
		Out:        *out,
		Main:       *main,
		Srcs:       srcs,
		Deps:       deps,
		ModuleName: *moduleName,
		Trim:       *trim,
		Flags:      extraFlags,
	}
	return binary.Run(opts)
}

func handleTestRunner(args []string) error {
	cmd := flag.NewFlagSet("testrunner", flag.ContinueOnError)
	cmd.Usage = func() {
		fmt.Fprintf(cmd.Output(), "Usage:\n  please_ts testrunner [options] [-- sources...]\n\nOptions:\n")
		cmd.PrintDefaults()
	}
	bun := cmd.String("bun", "bun", "Path to bun binary")
	runner := cmd.String("runner", "vitest", "Test runner to use (vitest or browser)")
	srcsFlag := cmd.String("srcs", "", "Comma-separated sources")
	depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
	moduleName := cmd.String("module-name", "", "Module name alias")
	resultsFile := cmd.String("results-file", "test.results", "Path to write JUnit XML test results")
	coverageActive := cmd.Bool("coverage", false, "Whether coverage collection is enabled")
	coverageFile := cmd.String("coverage-file", "", "Path to write coverage output file")
	lcovFile := cmd.String("lcov-file", "", "Path to write the raw lcov report (functions and branches)")
	browser := cmd.String("browser", "", "Browser engine for browser tests (chromium, firefox, webkit)")
	browserBinary := cmd.String("browser-binary", "", "Path to hermetic browser executable")
	vitestDir := cmd.String("vitest-dir", "", "Path to hermetic Vitest toolchain directory")

	viewport := cmd.String("viewport", "", "Browser tests: emulated viewport as WIDTHxHEIGHT")
	snapshotsFlag := cmd.String("snapshots", "", "Browser tests: comma-separated golden JSON files for expectComputedStyles")
	snapshotsOut := cmd.String("snapshots-out", "", "Browser tests: directory that receives every recorded snapshot")

	screenshotsFlag := cmd.String("screenshots", "", "Browser tests: comma-separated golden PNG files for expectScreenshot")
	screenshotsOn := cmd.Bool("screenshots-enabled", false, "Browser tests: enable expectScreenshot and deterministic rendering flags")
	pixelChannel := cmd.Int("pixel-channel-tolerance", 0, "Screenshots: per-channel difference (0-255) tolerated for a pixel to match")
	maxDiffRatio := cmd.Float64("max-diff-ratio", 0, "Screenshots: share (0-1) of pixels allowed to differ")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
	srcs = append(srcs, cmd.Args()...)
	snapshots := compile.ExpandCommaSeparated([]string{*snapshotsFlag})
	deps := compile.ExpandCommaSeparated([]string{*depsFlag})

	opts := testrunner.RunOptions{
		Bun:           *bun,
		Runner:        *runner,
		Srcs:          srcs,
		Deps:          deps,
		ModuleName:    *moduleName,
		ResultsFile:   *resultsFile,
		Coverage:      *coverageActive,
		CoverageFile:  *coverageFile,
		LcovFile:      *lcovFile,
		Browser:       *browser,
		BrowserBinary: *browserBinary,
		VitestDir:     *vitestDir,
		Viewport:      *viewport,
		Snapshots:     snapshots,
		SnapshotsOut:  *snapshotsOut,
		Screenshots:   compile.ExpandCommaSeparated([]string{*screenshotsFlag}),
		ScreenshotsOn: *screenshotsOn,
		PixelChannel:  *pixelChannel,
		MaxDiffRatio:  *maxDiffRatio,
	}
	return testrunner.Run(opts)
}

func handleUnpack(args []string) error {
	cmd := flag.NewFlagSet("unpack", flag.ContinueOnError)
	tarball := cmd.String("tarball", "", "Path to npm tarball")
	archive := cmd.String("archive", "", "Path to tarball or zip archive")
	out := cmd.String("out", "", "Destination output directory")
	name := cmd.String("name", "", "Module/package name")
	binary := cmd.String("binary", "", "Binary executable to extract in toolchain mode")
	symlink := cmd.String("symlink", "", "Optional symlink name for extracted binary")
	resolveTransitive := cmd.Bool("resolve-transitive", false, "Recursively resolve and download transitive dependencies")
	registry := cmd.String("registry", "", "NPM registry base URL")
	npmCache := cmd.Bool("npm-cache", false, "Build an npm package slice from the tarball")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	archivePath := *archive
	if archivePath == "" {
		archivePath = *tarball
	}

	opts := unpack.Options{
		Archive:           archivePath,
		Tarball:           *tarball,
		Out:               *out,
		Name:              *name,
		Binary:            *binary,
		Symlink:           *symlink,
		ResolveTransitive: *resolveTransitive,
		Registry:          *registry,
		NpmCache:          *npmCache,
	}
	return unpack.Run(opts)
}

func handleDev(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("expected subcommand for 'please_ts dev': 'prepare', 'launcher', or 'run'")
	}
	switch args[0] {
	case "prepare":
		return handleDevPrepare(args[1:])
	case "launcher":
		return handleDevLauncher(args[1:])
	case "run":
		return handleDevRun(args[1:])
	default:
		return fmt.Errorf("unknown 'please_ts dev' subcommand %q: expected 'prepare', 'launcher', or 'run'", args[0])
	}
}

func handleDevPrepare(args []string) error {
	cmd := flag.NewFlagSet("dev prepare", flag.ContinueOnError)
	out := cmd.String("out", "", "Output directory for the prepared dev environment")
	mode := cmd.String("mode", dev.ModeBinary, "Dev mode ('binary' or 'bundle')")
	main := cmd.String("main", "", "Main TypeScript entry point")
	html := cmd.String("html", "", "Optional HTML entry point for bundle dev mode")
	port := cmd.Int("port", 0, "Optional default dev server port")
	srcsFlag := cmd.String("srcs", "", "Comma-separated sources")
	depsFlag := cmd.String("deps", "", "Comma-separated dependency paths")
	moduleName := cmd.String("module-name", "", "Module name alias")
	flags := cmd.String("flags", "", "Additional bun flags")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	srcs := compile.ExpandCommaSeparated([]string{*srcsFlag})
	srcs = append(srcs, cmd.Args()...)
	deps := compile.ExpandCommaSeparated([]string{*depsFlag})

	var extraFlags []string
	if *flags != "" {
		extraFlags = strings.Fields(*flags)
	}

	return dev.Prepare(dev.PrepareOptions{
		Out:        *out,
		Mode:       *mode,
		Main:       *main,
		HTML:       *html,
		Port:       *port,
		Srcs:       srcs,
		Deps:       deps,
		ModuleName: *moduleName,
		Flags:      extraFlags,
	})
}

func handleDevLauncher(args []string) error {
	cmd := flag.NewFlagSet("dev launcher", flag.ContinueOnError)
	out := cmd.String("out", "", "Output launcher script path")
	envDir := cmd.String("env", "", "Repo-relative path to prepared dev env directory")
	tool := cmd.String("tool", "", "Repo-relative path to please_ts binary")
	bun := cmd.String("bun", "bun", "Path to bun binary")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	return dev.WriteLauncher(dev.LauncherOptions{
		Out:      *out,
		EnvDir:   *envDir,
		ToolPath: *tool,
		BunPath:  *bun,
	})
}

func handleDevRun(args []string) error {
	cmd := flag.NewFlagSet("dev run", flag.ContinueOnError)
	envDir := cmd.String("env", "", "Path to prepared dev env directory")
	bun := cmd.String("bun", "bun", "Path to bun binary")
	root := cmd.String("root", "", "Workspace root directory")
	port := cmd.Int("port", 0, "Optional port override")

	if err := cmd.Parse(args); err != nil {
		return err
	}

	return dev.Run(dev.RunOptions{
		EnvDir: *envDir,
		Bun:    *bun,
		Root:   *root,
		Port:   *port,
		Args:   cmd.Args(),
	})
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, "please_ts - Orchestrator tool for Please TypeScript (Bun + tsc) rules\n\n")
	fmt.Fprintf(w, "Usage:\n")
	fmt.Fprintf(w, "  please_ts compile [options] [-- sources...]\n")
	fmt.Fprintf(w, "  please_ts bundle [options]\n")
	fmt.Fprintf(w, "  please_ts css compile|bundle [options]\n")
	fmt.Fprintf(w, "  please_ts binary [options]\n")
	fmt.Fprintf(w, "  please_ts dev prepare|launcher|run [options]\n")
	fmt.Fprintf(w, "  please_ts testrunner [options] [-- sources...]\n")
	fmt.Fprintf(w, "  please_ts unpack [options]\n")
}

func runCommand(args []string) error {
	if len(args) < 1 {
		printUsage(os.Stderr)
		return fmt.Errorf("no subcommand specified")
	}

	switch args[0] {
	case "compile":
		return handleCompile(args[1:])
	case "bundle":
		return handleBundle(args[1:])
	case "css":
		return handleCSS(args[1:])
	case "binary":
		return handleBinary(args[1:])
	case "dev":
		return handleDev(args[1:])
	case "testrunner":
		return handleTestRunner(args[1:])
	case "unpack":
		return handleUnpack(args[1:])
	case "help", "--help", "-h":
		printUsage(os.Stdout)
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}
