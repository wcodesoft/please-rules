package dev

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildBunDevArgs(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
		opts     RunOptions
		entry    string
		want     []string
	}{
		{
			name:     "binary mode puts user args after entry",
			manifest: Manifest{Mode: ModeBinary, Port: 3000, Flags: []string{"--smol"}},
			opts:     RunOptions{Args: []string{"--verbose", "serve"}},
			entry:    "/ws/app/server.ts",
			want: []string{
				"--hot",
				"--no-install",
				"--tsconfig-override=/tmp/tsconfig.json",
				"--config=/tmp/bunfig.toml",
				"--port=3000",
				"--smol",
				"/ws/app/server.ts",
				"--verbose",
				"serve",
			},
		},
		{
			name:     "bundle mode puts flag args before entry and respects user port",
			manifest: Manifest{Mode: ModeBundle, Port: 3000},
			opts:     RunOptions{Args: []string{"--port=4500", "--no-clear-screen"}},
			entry:    "/ws/app/index.html",
			want: []string{
				"--hot",
				"--no-install",
				"--tsconfig-override=/tmp/tsconfig.json",
				"--config=/tmp/bunfig.toml",
				"--port=4500",
				"--no-clear-screen",
				"/ws/app/index.html",
			},
		},
		{
			name:     "runtime port flag overrides manifest port",
			manifest: Manifest{Mode: ModeBundle, Port: 3000},
			opts:     RunOptions{Port: 8080},
			entry:    "/ws/app/index.html",
			want: []string{
				"--hot",
				"--no-install",
				"--tsconfig-override=/tmp/tsconfig.json",
				"--config=/tmp/bunfig.toml",
				"--port=8080",
				"/ws/app/index.html",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildBunDevArgs(tc.manifest, tc.opts, "/tmp/tsconfig.json", "/tmp/bunfig.toml", tc.entry)
			gotStr := strings.Join(got, " ")
			wantStr := strings.Join(tc.want, " ")
			if gotStr != wantStr {
				t.Errorf("buildBunDevArgs() =\n  %q\nwant:\n  %q", gotStr, wantStr)
			}
		})
	}
}

func TestRunPrefersLiveWorkspaceAndForwardsNodePath(t *testing.T) {
	ws := t.TempDir()
	envDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(ws, "pkg", "lib"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "pkg", "app"), 0755); err != nil {
		t.Fatal(err)
	}
	liveLib := filepath.Join(ws, "pkg", "lib", "greet.ts")
	liveMain := filepath.Join(ws, "pkg", "app", "server.ts")
	if err := os.WriteFile(liveLib, []byte("export const x = 1;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveMain, []byte("console.log('ok');\n"), 0644); err != nil {
		t.Fatal(err)
	}

	nmDir := filepath.Join(envDir, "node_modules")
	if err := os.MkdirAll(nmDir, 0755); err != nil {
		t.Fatal(err)
	}
	stagedGen := filepath.Join(envDir, "staged", "gen.ts")
	if err := os.MkdirAll(filepath.Dir(stagedGen), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedGen, []byte("export const g = 1;\n"), 0644); err != nil {
		t.Fatal(err)
	}

	manifest := Manifest{
		Mode: ModeBinary,
		Main: "pkg/app/server.ts",
		Imports: map[string]ImportEntry{
			"greet":     {Workspace: "pkg/lib/greet.ts", Fallback: "staged/greet.ts"},
			"generated": {Workspace: "pkg/gen/missing.ts", Fallback: "staged/gen.ts"},
		},
	}
	if err := writeJSON(filepath.Join(envDir, ManifestFile), manifest); err != nil {
		t.Fatal(err)
	}

	captureDir := t.TempDir()
	fakeBun := filepath.Join(captureDir, "fake_bun")
	script := `#!/bin/sh
printf '%s\n' "$@" > ` + shellQuote(filepath.Join(captureDir, "args.txt")) + `
printf '%s' "${NODE_PATH:-}" > ` + shellQuote(filepath.Join(captureDir, "node_path.txt")) + `
for arg in "$@"; do
  case "$arg" in
    --tsconfig-override=*) cp "${arg#--tsconfig-override=}" ` + shellQuote(filepath.Join(captureDir, "tsconfig.json")) + ` ;;
    --config=*) cp "${arg#--config=}" ` + shellQuote(filepath.Join(captureDir, "bunfig.toml")) + ` ;;
  esac
done
`
	if err := os.WriteFile(fakeBun, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	err := Run(RunOptions{
		EnvDir: envDir,
		Bun:    fakeBun,
		Root:   ws,
		Args:   []string{"--flag"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	argsBytes, err := os.ReadFile(filepath.Join(captureDir, "args.txt"))
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	nodePathBytes, err := os.ReadFile(filepath.Join(captureDir, "node_path.txt"))
	if err != nil {
		t.Fatalf("read node_path: %v", err)
	}
	tsconfigBytes, err := os.ReadFile(filepath.Join(captureDir, "tsconfig.json"))
	if err != nil {
		t.Fatalf("read tsconfig: %v", err)
	}

	cases := []struct {
		name string
		got  string
		want string
	}{
		{name: "passes --hot", got: string(argsBytes), want: "--hot"},
		{name: "passes --no-install", got: string(argsBytes), want: "--no-install"},
		{name: "runs live workspace main", got: string(argsBytes), want: liveMain},
		{name: "forwards user arg", got: string(argsBytes), want: "--flag"},
		{name: "sets NODE_PATH to env node_modules", got: string(nodePathBytes), want: nmDir},
		{name: "maps live library to workspace path", got: string(tsconfigBytes), want: filepath.ToSlash(liveLib)},
		{name: "falls back to staged file when workspace path missing", got: string(tsconfigBytes), want: filepath.ToSlash(stagedGen)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.got, tc.want) {
				t.Errorf("%s: missing %q in:\n%s", tc.name, tc.want, tc.got)
			}
		})
	}
}
