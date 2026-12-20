package testrunner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareBrowserBundleEntry(t *testing.T) {
	tmpDir := t.TempDir()
	testSrc := filepath.Join(tmpDir, "sample_browser_test.ts")
	if err := os.WriteFile(testSrc, []byte(`import { test } from "vitest";`), 0644); err != nil {
		t.Fatal(err)
	}

	entryPath, harnessPath, err := prepareBrowserBundleEntry(tmpDir, testSrc)
	if err != nil {
		t.Fatalf("prepareBrowserBundleEntry: %v", err)
	}

	entryBytes, err := os.ReadFile(entryPath)
	if err != nil {
		t.Fatalf("read entry: %v", err)
	}
	harnessBytes, err := os.ReadFile(harnessPath)
	if err != nil {
		t.Fatalf("read harness: %v", err)
	}

	cases := []struct {
		name     string
		got      string
		wantSub  string
		wantMiss string
	}{
		{name: "entry imports test source", got: string(entryBytes), wantSub: testSrc},
		{name: "entry imports runRegisteredTests", got: string(entryBytes), wantSub: "runRegisteredTests"},
		{name: "harness exports test and expect", got: string(harnessBytes), wantSub: "export function expect("},
		{name: "harness has no Deno global", got: string(harnessBytes), wantMiss: "window.Deno"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantSub != "" && !strings.Contains(tc.got, tc.wantSub) {
				t.Errorf("missing %q in:\n%s", tc.wantSub, tc.got)
			}
			if tc.wantMiss != "" && strings.Contains(tc.got, tc.wantMiss) {
				t.Errorf("unexpected %q in:\n%s", tc.wantMiss, tc.got)
			}
		})
	}
}
