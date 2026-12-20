package binary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCompileArgs(t *testing.T) {
	cases := []struct {
		name     string
		opts     Options
		wantHas  []string
		wantMiss []string
	}{
		{
			name: "trim enabled includes --trim",
			opts: Options{
				Main:  "main.ts",
				Out:   "out/app",
				Trim:  true,
				Flags: []string{"--minify"},
			},
			wantHas: []string{
				"--tsconfig-override=/tmp/tsconfig.json",
				"--no-install",
				"build",
				"--compile",
				"--trim",
				"--outfile=out/app",
				"--minify",
			},
		},
		{
			name: "trim disabled omits --trim",
			opts: Options{
				Main: "main.ts",
				Out:  "out/app",
				Trim: false,
			},
			wantHas:  []string{"--compile", "--outfile=out/app"},
			wantMiss: []string{"--trim"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(buildCompileArgs(tc.opts, "/tmp/tsconfig.json"), " ")
			for _, want := range tc.wantHas {
				if !strings.Contains(got, want) {
					t.Errorf("buildCompileArgs missing %q in %q", want, got)
				}
			}
			for _, miss := range tc.wantMiss {
				if strings.Contains(got, miss) {
					t.Errorf("buildCompileArgs should not contain %q in %q", miss, got)
				}
			}
		})
	}
}

func TestRunInvokesBunCompileOffline(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	if err := os.WriteFile("main.ts", []byte("console.log('ok');\n"), 0644); err != nil {
		t.Fatal(err)
	}

	argsFile := filepath.Join(dir, "args.txt")
	fakeBun := filepath.Join(dir, "fake_bun")
	script := "#!/usr/bin/env bash\nprintf '%s\\n' \"$@\" > " + argsFile + "\n"
	if err := os.WriteFile(fakeBun, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(dir, "out", "app")
	if err := Run(Options{
		Bun:   fakeBun,
		Out:   outPath,
		Main:  "main.ts",
		Srcs:  []string{"main.ts"},
		Trim:  true,
		Flags: []string{"--minify"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	got := string(raw)

	cases := []struct {
		name string
		want string
	}{
		{name: "uses tsconfig override", want: "--tsconfig-override="},
		{name: "disables auto-install", want: "--no-install"},
		{name: "passes --compile", want: "--compile"},
		{name: "passes --trim", want: "--trim"},
		{name: "passes outfile", want: "--outfile=" + outPath},
		{name: "forwards extra flags", want: "--minify"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(got, tc.want) {
				t.Errorf("bun args missing %q:\n%s", tc.want, got)
			}
		})
	}
}
