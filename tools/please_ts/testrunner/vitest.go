package testrunner

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tools/please_ts/bunenv"
	"tools/please_ts/importmap"
)

func (opts RunOptions) runVitest(resultsFile string) error {
	tmpDir, err := os.MkdirTemp("", "please_ts_vitest_*")
	if err != nil {
		return fmt.Errorf("failed creating temp dir for vitest: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	env, err := opts.prepareVitestEnv()
	if err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, err)
		return fmt.Errorf("failed preparing vitest environment: %w", err)
	}
	defer env.Cleanup()

	resolvedSrcs := resolveSources(opts.Srcs)
	configPath := filepath.Join(tmpDir, "vitest.config.mjs")
	aliasMap := buildVitestAliases(env.ImportMap, env.NpmPackages)
	if err := writeVitestConfig(configPath, resolvedSrcs, aliasMap); err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, err)
		return fmt.Errorf("failed writing vitest config: %w", err)
	}

	args, coverageDir, coverageFile := opts.buildVitestArgs(tmpDir, configPath, resultsFile, resolvedSrcs)
	testErr := opts.execVitest(args)

	if coverageDir != "" {
		if covErr := convertVitestCoverage(coverageDir, coverageFile, opts.LcovFile); covErr != nil && testErr == nil {
			testErr = covErr
		}
	}
	if _, err := os.Stat(resultsFile); err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, testErr)
	}
	return testErr
}

func (opts RunOptions) prepareVitestEnv() (*bunenv.Env, error) {
	extraNM := ""
	if opts.VitestDir != "" {
		cand := filepath.Join(opts.VitestDir, "node_modules")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			extraNM = cand
		}
	}
	return bunenv.Prepare(bunenv.Options{
		WorkDir:       ".",
		ExtraNodeMods: extraNM,
		ModuleName:    opts.ModuleName,
		Srcs:          opts.Srcs,
		Deps:          opts.Deps,
	})
}

func (opts RunOptions) buildVitestArgs(tmpDir, configPath, resultsFile string, resolvedSrcs []string) ([]string, string, string) {
	absResults, err := filepath.Abs(resultsFile)
	if err != nil {
		absResults = resultsFile
	}
	args := []string{
		"run",
		"--config", configPath,
		"--reporter=junit",
		"--outputFile=" + absResults,
	}
	if opts.Browser != "" {
		args = append(args, "--browser.name="+opts.Browser, "--browser.headless")
	}

	coverageActive, coverageFile := opts.resolveCoverage()
	coverageDir := ""
	if coverageActive && coverageFile != "" {
		coverageDir = filepath.Join(tmpDir, "coverage")
		args = append(args, vitestCoverageArgs(coverageDir)...)
	}

	args = append(args, opts.ExtraArgs...)
	args = append(args, resolvedSrcs...)
	return args, coverageDir, coverageFile
}

func (opts RunOptions) execVitest(vitestArgs []string) error {
	bunBin := opts.Bun
	if bunBin == "" {
		bunBin = "bun"
	}
	vitestEntry := filepath.Join(opts.VitestDir, "node_modules", "vitest", "vitest.mjs")
	bunArgs := append([]string{"--no-install", "run", vitestEntry}, vitestArgs...)
	cmd := exec.Command(bunBin, bunArgs...)

	cmdEnv := os.Environ()
	if opts.BrowserBinary != "" {
		cmdEnv = append(cmdEnv, "PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH="+opts.BrowserBinary)
	}
	cmd.Env = cmdEnv
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// vitestCoverageArgs returns the vitest flags that collect lcov coverage into dir.
func vitestCoverageArgs(dir string) []string {
	return []string{"--coverage.enabled", "--coverage.provider=v8", "--coverage.reporter=lcov", "--coverage.reportsDirectory=" + dir}
}

// convertVitestCoverage turns the lcov report vitest wrote into dir into the
// Cobertura XML file that Please reads, and also exports it as raw lcov to lcovFile.
func convertVitestCoverage(dir, outputFile, lcovFile string) error {
	lcov, err := os.ReadFile(filepath.Join(dir, "lcov.info"))
	if err != nil {
		return fmt.Errorf("vitest produced no lcov coverage: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputFile), 0755); err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	if err := os.WriteFile(outputFile, lcovToCoberturaXML(lcov, cwd), 0644); err != nil {
		return err
	}
	return writeRawLcov(lcovFile, lcov, cwd)
}

func buildVitestAliases(im *importmap.ImportMap, npmPkgs map[string]string) map[string]string {
	aliasMap := make(map[string]string)
	if im == nil {
		return aliasMap
	}
	for k, target := range im.Imports {
		if shouldSkipVitestAlias(k, target, npmPkgs) {
			continue
		}
		if resolved := resolveAliasTarget(target); resolved != "" {
			aliasMap[k] = resolved
		}
	}
	return aliasMap
}

func shouldSkipVitestAlias(k, target string, npmPkgs map[string]string) bool {
	if strings.HasSuffix(k, "/") || strings.HasPrefix(target, "npm:") {
		return true
	}
	if isVitestInternalKey(k) {
		return true
	}
	return isVitestNpmKey(k, npmPkgs)
}

func isVitestInternalKey(k string) bool {
	return k == "vitest" || strings.HasPrefix(k, "vitest/") || k == "chai" || strings.HasPrefix(k, "chai/")
}

func isVitestNpmKey(k string, npmPkgs map[string]string) bool {
	if _, ok := npmPkgs[k]; ok {
		return true
	}
	for pkg := range npmPkgs {
		if strings.HasPrefix(k, pkg+"/") {
			return true
		}
	}
	return false
}

func resolveAliasTarget(target string) string {
	tClean := strings.TrimSuffix(target, "/")
	if tClean == "" {
		return ""
	}
	if absTarget, err := filepath.Abs(tClean); err == nil {
		return absTarget
	}
	return tClean
}

// writeVitestConfig writes a Vitest config with a small Vite plugin that looks up
// bare specifiers in an exact alias map.
func writeVitestConfig(configPath string, srcs []string, aliases map[string]string) error {
	if aliases == nil {
		aliases = map[string]string{}
	}
	aliasBytes, _ := json.MarshalIndent(aliases, "", "  ")
	srcsBytes, _ := json.Marshal(srcs)

	configContent := fmt.Sprintf(`const aliases = %s;

export default {
  test: {
    globals: true,
    include: %s,
    watch: false,
  },
  plugins: [
    {
      name: "please-ts-exact-alias",
      enforce: "pre",
      resolveId(source) {
        return Object.prototype.hasOwnProperty.call(aliases, source) ? aliases[source] : null;
      },
    },
  ],
};
`, string(aliasBytes), string(srcsBytes))

	return os.WriteFile(configPath, []byte(configContent), 0644)
}
