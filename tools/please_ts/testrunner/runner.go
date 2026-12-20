package testrunner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RunOptions configures test execution.
type RunOptions struct {
	Bun           string
	Runner        string // "vitest" | "browser"
	Srcs          []string
	Deps          []string
	ModuleName    string
	ResultsFile   string
	Coverage      bool
	CoverageFile  string
	LcovFile      string // raw lcov export (functions and branches), written empty without coverage
	Browser       string
	BrowserBinary string
	VitestDir     string
	EsbuildBinary string   // pinned esbuild, to bundle npm packages for browser tests
	Viewport      string   // browser tests: "WIDTHxHEIGHT" emulated viewport, empty for the browser default
	Snapshots     []string // browser tests: golden JSON files for expectComputedStyles
	SnapshotsOut  string   // browser tests: directory receiving every recorded snapshot and screenshot
	Screenshots   []string // browser tests: golden PNG files for expectScreenshot
	ScreenshotsOn bool     // browser tests: enable expectScreenshot and the deterministic rendering flags
	PixelChannel  int      // screenshots: per-channel difference (0-255) tolerated for a pixel to match
	MaxDiffRatio  float64  // screenshots: share (0-1) of pixels allowed to differ
	ExtraArgs     []string
}

// Run executes the tests and generates JUnit XML and optional coverage reports.
func Run(opts RunOptions) error {
	return opts.Run()
}

// Run dispatches test execution to the appropriate runner based on options.
func (opts RunOptions) Run() error {
	if len(opts.Srcs) == 0 {
		return fmt.Errorf("no test source files specified")
	}

	resultsFile, err := opts.prepareOutputs()
	if err != nil {
		return err
	}

	if opts.Browser != "" && opts.Runner != "vitest" {
		return opts.runBrowserTest(resultsFile)
	}
	if opts.Runner != "" && opts.Runner != "vitest" {
		return fmt.Errorf("unsupported test runner %q: only \"vitest\" is supported for ts_test", opts.Runner)
	}
	return opts.runVitest(resultsFile)
}

func (opts RunOptions) prepareOutputs() (string, error) {
	resultsFile := opts.ResultsFile
	if resultsFile == "" {
		resultsFile = "test.results"
	}
	if err := os.MkdirAll(filepath.Dir(resultsFile), 0755); err != nil {
		return "", err
	}
	if err := opts.prepareLcovFile(); err != nil {
		return "", err
	}
	if opts.SnapshotsOut != "" {
		if err := os.MkdirAll(opts.SnapshotsOut, 0755); err != nil {
			return "", err
		}
	}
	return resultsFile, nil
}

func resolveSources(srcs []string) []string {
	resolvedSrcs := make([]string, 0, len(srcs))
	for _, s := range srcs {
		resolvedSrcs = append(resolvedSrcs, resolveSingleSource(s))
	}
	return resolvedSrcs
}

func resolveSingleSource(s string) string {
	if _, err := os.Stat(s); err == nil {
		return s
	}
	found := ""
	_ = filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() && info.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if found == "" && !info.IsDir() && matchesSourcePath(path, s) {
			found = path
		}
		return nil
	})
	if found != "" {
		return found
	}
	return s
}

func matchesSourcePath(path, want string) bool {
	return path == want || filepath.Base(path) == want || strings.HasSuffix(path, "/"+want)
}

// prepareLcovFile resets the raw lcov export to an empty file.
func (opts RunOptions) prepareLcovFile() error {
	if opts.LcovFile == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(opts.LcovFile), 0755); err != nil {
		return err
	}
	return os.WriteFile(opts.LcovFile, nil, 0644)
}

func writeFallbackJUnit(resultsFile string, srcs []string, testErr error) error {
	msg := "test execution finished"
	failureXML := ""
	if testErr != nil {
		msg = testErr.Error()
		failureXML = fmt.Sprintf("\n    <failure message=%q>%s</failure>", msg, msg)
	}

	xmlContent := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="TypeScript Tests">
  <testsuite name="ts_test" tests="%d" failures="%d" errors="0">
    <testcase name="execution" classname="ts_test">%s
    </testcase>
  </testsuite>
</testsuites>
`, len(srcs), boolToInt(testErr != nil), failureXML)

	return os.WriteFile(resultsFile, []byte(xmlContent), 0644)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
