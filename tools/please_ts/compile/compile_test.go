package compile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tools/please_ts/importmap"
)

func TestRunInvokesTscAndEmitsSourcePath(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	srcDir := filepath.Join("pkg", "math")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(srcDir, "math.ts")
	if err := os.WriteFile(srcPath, []byte("export const one = 1;\n"), 0644); err != nil {
		t.Fatal(err)
	}

	argsFile := filepath.Join(dir, "tsc_args.txt")
	fakeTsc := filepath.Join(dir, "fake_tsc")
	script := "#!/usr/bin/env bash\nprintf '%s\\n' \"$@\" > " + argsFile + "\n"
	if err := os.WriteFile(fakeTsc, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "out")
	if err := Run(Options{
		Tsc:        fakeTsc,
		Out:        outDir,
		Srcs:       []string{srcPath},
		ModuleName: "@app/math",
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	gotArgs := string(rawArgs)

	metaBytes, err := os.ReadFile(filepath.Join(outDir, "ts_metadata.json"))
	if err != nil {
		t.Fatalf("read ts_metadata.json: %v", err)
	}
	var meta importmap.ModuleMetadata
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("parse ts_metadata.json: %v", err)
	}

	cases := []struct {
		name string
		got  string
		want string
	}{
		{name: "passes --noEmit to tsc", got: gotArgs, want: "--noEmit"},
		{name: "passes -p config to tsc", got: gotArgs, want: ".tsconfig.please.json"},
		{name: "records module name", got: meta.Name, want: "@app/math"},
		{name: "records workspace source_path", got: meta.SourcePath, want: "pkg/math"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.got, tc.want) {
				t.Errorf("got %q, want substring %q", tc.got, tc.want)
			}
		})
	}
}
