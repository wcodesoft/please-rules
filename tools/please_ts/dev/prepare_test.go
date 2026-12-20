package dev

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tools/please_ts/importmap"
)

func TestWriteLauncher(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "app_dev")

	err := WriteLauncher(LauncherOptions{
		Out:      out,
		EnvDir:   "plz-out/gen/app/app_dev_env",
		ToolPath: "/abs/host/repo/plz-out/bin/tools/please_ts/please_ts",
		BunPath:  "plz-out/bin/tools/ts_toolchain/toolchain/bin/bun",
	})
	if err != nil {
		t.Fatalf("WriteLauncher: %v", err)
	}

	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("stat launcher: %v", err)
	}
	if info.Mode()&0111 == 0 {
		t.Errorf("expected executable launcher mode, got %v", info.Mode())
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read launcher: %v", err)
	}
	script := string(raw)

	cases := []struct {
		name string
		want string
	}{
		{name: "has posix shebang", want: "#!/bin/sh"},
		{name: "strips plz-out/bin suffix", want: "*/plz-out/bin/*"},
		{name: "embeds relative tool path", want: "'plz-out/bin/tools/please_ts/please_ts'"},
		{name: "embeds relative env path", want: "'plz-out/gen/app/app_dev_env'"},
		{name: "embeds relative bun path", want: "'plz-out/bin/tools/ts_toolchain/toolchain/bin/bun'"},
		{name: "invokes dev run", want: `exec "$TOOL_BIN" dev run --root "$REPO_ROOT" --env "$ENV_DIR" --bun "$BUN_BIN" -- "$@"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(script, tc.want) {
				t.Errorf("launcher script missing %q:\n%s", tc.want, script)
			}
		})
	}
}

func TestPrepareMapsLibrariesToWorkspacePaths(t *testing.T) {
	sandbox := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(sandbox); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	libOut := filepath.Join("pkg", "lib", "greet")
	if err := os.MkdirAll(libOut, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libOut, "greet.ts"), []byte("export const msg = 'hi';\n"), 0644); err != nil {
		t.Fatal(err)
	}
	meta := importmap.ModuleMetadata{
		Name:       "greet",
		Entry:      "greet.ts",
		Files:      []string{"greet.ts"},
		SourcePath: "pkg/lib",
	}
	metaBytes, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(libOut, "ts_metadata.json"), metaBytes, 0644); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join("pkg", "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("pkg", "app", "server.ts"), []byte("import { msg } from 'greet'; console.log(msg);\n"), 0644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(sandbox, "out", "server_dev_env")
	err := Prepare(PrepareOptions{
		Out:        outDir,
		Mode:       ModeBinary,
		Main:       "pkg/app/server.ts",
		Port:       3001,
		Srcs:       []string{"pkg/app/server.ts"},
		Deps:       []string{"pkg/lib/greet"},
		ModuleName: "pkg/app",
	})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}

	manifest, err := readManifest(filepath.Join(outDir, ManifestFile))
	if err != nil {
		t.Fatalf("readManifest: %v", err)
	}

	cases := []struct {
		name string
		got  string
		want string
	}{
		{name: "mode is binary", got: manifest.Mode, want: ModeBinary},
		{name: "main is workspace relative", got: manifest.Main, want: "pkg/app/server.ts"},
		{name: "library specifier maps to workspace file", got: manifest.Imports["greet"].Workspace, want: "pkg/lib/greet.ts"},
		{name: "library fallback is staged", got: manifest.Imports["greet"].Fallback, want: "staged/pkg/lib/greet/greet.ts"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.want)
			}
		})
	}
}
