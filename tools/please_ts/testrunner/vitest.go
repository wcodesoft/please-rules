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

	extraNM := ""
	if opts.VitestDir != "" {
		cand := filepath.Join(opts.VitestDir, "node_modules")
		if info, statErr := os.Stat(cand); statErr == nil && info.IsDir() {
			extraNM = cand
		}
	}

	env, err := bunenv.Prepare(bunenv.Options{
		WorkDir:       ".",
		ExtraNodeMods: extraNM,
		ModuleName:    opts.ModuleName,
		Srcs:          opts.Srcs,
		Deps:          opts.Deps,
	})
	if err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, err)
		return fmt.Errorf("failed preparing vitest environment: %w", err)
	}
	defer env.Cleanup()

	aliasMap := buildVitestAliases(env.ImportMap, env.NpmPackages)
	resolvedSrcs := resolveSources(opts.Srcs)

	configPath := filepath.Join(tmpDir, "vitest.config.mjs")
	if err := writeVitestConfig(configPath, resolvedSrcs, aliasMap); err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, err)
		return fmt.Errorf("failed writing vitest config: %w", err)
	}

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

	bunBin := opts.Bun
	if bunBin == "" {
		bunBin = "bun"
	}

	vitestEntry := filepath.Join(opts.VitestDir, "node_modules", "vitest", "vitest.mjs")
	bunArgs := append([]string{"--no-install", "run", vitestEntry}, args...)
	cmd := exec.Command(bunBin, bunArgs...)

	cmdEnv := os.Environ()
	if opts.BrowserBinary != "" {
		cmdEnv = append(cmdEnv, "PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH="+opts.BrowserBinary)
	}
	cmd.Env = cmdEnv
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	testErr := cmd.Run()
	if coverageDir != "" {
		if err := convertVitestCoverage(coverageDir, coverageFile, opts.LcovFile); err != nil && testErr == nil {
			testErr = err
		}
	}
	if _, err := os.Stat(resultsFile); err != nil {
		_ = writeFallbackJUnit(resultsFile, opts.Srcs, testErr)
	}
	return testErr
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
		if strings.HasSuffix(k, "/") {
			continue
		}
		if strings.HasPrefix(target, "npm:") {
			continue
		}
		if k == "vitest" || strings.HasPrefix(k, "vitest/") || k == "chai" || strings.HasPrefix(k, "chai/") {
			continue
		}
		if _, isNpm := npmPkgs[k]; isNpm {
			continue
		}
		isSubpathNpm := false
		for pkg := range npmPkgs {
			if strings.HasPrefix(k, pkg+"/") {
				isSubpathNpm = true
				break
			}
		}
		if isSubpathNpm {
			continue
		}
		tClean := strings.TrimSuffix(target, "/")
		if tClean != "" {
			if absTarget, err := filepath.Abs(tClean); err == nil {
				aliasMap[k] = absTarget
			} else {
				aliasMap[k] = tClean
			}
		}
	}
	return aliasMap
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
