package bundle

import (
	"strings"
	"testing"
)

func TestBuildBunArgs(t *testing.T) {
	cases := []struct {
		name      string
		opts      Options
		wantParts []string
	}{
		{
			name: "esm bundle with minify and sourcemap",
			opts: Options{
				Main:      "app/main.ts",
				Out:       "out/app.js",
				Format:    "esm",
				Minify:    true,
				Sourcemap: true,
			},
			wantParts: []string{
				"--tsconfig-override=/tmp/tsconfig.json",
				"--no-install",
				"build",
				"app/main.ts",
				"--outfile=out/app.js",
				"--format=esm",
				"--minify",
				"--sourcemap=linked",
			},
		},
		{
			name: "iife defaults to browser target",
			opts: Options{
				Main:   "app/test.ts",
				Out:    "out/test.js",
				Format: "iife",
			},
			wantParts: []string{
				"--format=iife",
				"--target=browser",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(buildBunArgs(tc.opts, "/tmp/tsconfig.json"), " ")
			for _, want := range tc.wantParts {
				if !strings.Contains(got, want) {
					t.Errorf("buildBunArgs missing %q in %q", want, got)
				}
			}
		})
	}
}
