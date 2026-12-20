package bunenv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"tools/please_ts/importmap"
	"tools/please_ts/npmcache"
)

func TestPrepareNpmSliceIsolation(t *testing.T) {
	workDir := t.TempDir()

	// Create a ts_npm_module slice for "debug@4.3.7" with bundled transitive dep "ms@2.1.3".
	sliceDir := filepath.Join(workDir, "deps", "debug")
	debugPkgDir := filepath.Join(sliceDir, "npm", "registry.npmjs.org", "debug", "4.3.7")
	msPkgDir := filepath.Join(sliceDir, "npm", "registry.npmjs.org", "ms", "2.1.3")

	mustWrite(t, filepath.Join(debugPkgDir, "package.json"), `{"name":"debug","version":"4.3.7","main":"index.js","dependencies":{"ms":"^2.1.3"}}`)
	mustWrite(t, filepath.Join(debugPkgDir, "index.js"), `module.exports = require("ms");`)
	mustWrite(t, filepath.Join(msPkgDir, "package.json"), `{"name":"ms","version":"2.1.3","main":"index.js"}`)
	mustWrite(t, filepath.Join(msPkgDir, "index.js"), `module.exports = () => "1s";`)
	if err := npmcache.Write(sliceDir, npmcache.Slice{
		Name:         "debug",
		Version:      "4.3.7",
		Specifier:    "npm:debug@4.3.7",
		Dependencies: map[string]string{"ms": "^2.1.3"},
	}); err != nil {
		t.Fatalf("npmcache.Write: %v", err)
	}

	// Create a first-party ts_library output for "@app/math".
	libDir := filepath.Join(workDir, "lib", "math")
	mustWrite(t, filepath.Join(libDir, "math.ts"), `export const add = (a: number, b: number) => a + b;`)
	meta, _ := json.Marshal(importmap.ModuleMetadata{
		Name:  "@app/math",
		Entry: "math.ts",
		Files: []string{"math.ts"},
	})
	mustWrite(t, filepath.Join(libDir, "ts_metadata.json"), string(meta))

	srcFile := filepath.Join(workDir, "main.ts")
	mustWrite(t, srcFile, `import { add } from "@app/math"; console.log(add(1, 2));`)

	env, err := Prepare(Options{
		WorkDir:    workDir,
		ModuleName: "@app/main",
		Srcs:       []string{srcFile},
		Deps:       []string{sliceDir, libDir},
		Files:      []string{srcFile},
	})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer env.Cleanup()

	cases := []struct {
		name     string
		path     string
		wantExit bool // true if path must exist
	}{
		{
			name:     "direct npm package linked at top-level node_modules",
			path:     filepath.Join(env.NodeModulesDir, "debug", "package.json"),
			wantExit: true,
		},
		{
			name:     "transitive npm package not leaked to top-level node_modules",
			path:     filepath.Join(env.NodeModulesDir, "ms", "package.json"),
			wantExit: false,
		},
		{
			name:     "transitive npm package linked inside parent store node_modules",
			path:     filepath.Join(env.NodeModulesDir, ".please", "debug@4.3.7", "node_modules", "ms", "package.json"),
			wantExit: true,
		},
		{
			name:     "tsconfig written",
			path:     env.TsConfigPath,
			wantExit: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, statErr := os.Stat(tc.path)
			got := statErr == nil
			if got != tc.wantExit {
				t.Errorf("exists(%s): got %v, want %v (err=%v)", tc.path, got, tc.wantExit, statErr)
			}
		})
	}

	// Verify tsconfig paths map @app/math but not npm package "debug".
	rawCfg, err := os.ReadFile(env.TsConfigPath)
	if err != nil {
		t.Fatalf("read tsconfig: %v", err)
	}
	var cfg struct {
		CompilerOptions struct {
			Paths map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		t.Fatalf("parse tsconfig: %v", err)
	}

	pathCases := []struct {
		name      string
		key       string
		wantFound bool
	}{
		{name: "first-party module mapped", key: "@app/math", wantFound: true},
		{name: "npm package left to node_modules", key: "debug", wantFound: false},
	}
	for _, tc := range pathCases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := cfg.CompilerOptions.Paths[tc.key]
			if got != tc.wantFound {
				t.Errorf("paths[%q] present: got %v, want %v", tc.key, got, tc.wantFound)
			}
		})
	}
}

func TestToolchainTypesDir(t *testing.T) {
	root := t.TempDir()
	typesDir := filepath.Join(root, "types", "node_modules")
	mustWrite(t, filepath.Join(typesDir, "@types", "bun", "index.d.ts"), "// bun")
	bunBin := filepath.Join(root, "bin", "bun")
	tscBin := filepath.Join(root, "tsc", "lib", "tsc")
	mustWrite(t, bunBin, "")
	mustWrite(t, tscBin, "")

	cases := []struct {
		name string
		bin  string
		want string
	}{
		{name: "from bin/bun", bin: bunBin, want: typesDir},
		{name: "from tsc/lib/tsc", bin: tscBin, want: typesDir},
		{name: "empty path", bin: "", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ToolchainTypesDir(tc.bin)
			if got != tc.want {
				t.Errorf("ToolchainTypesDir(%q): got %q, want %q", tc.bin, got, tc.want)
			}
		})
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
