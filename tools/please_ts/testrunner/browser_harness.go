package testrunner

import (
	"fmt"
	"os"
	"path/filepath"
)

const browserVitestModuleTS = `export type TestFn = () => void | Promise<void>;

interface RegisteredTest {
  name: string;
  fn: TestFn;
}

const tests: RegisteredTest[] = [];
const suiteStack: string[] = [];

function qualifiedName(name: string): string {
  return suiteStack.length > 0 ? suiteStack.join(" > ") + " > " + name : name;
}

export function test(name: string, fn: TestFn): void {
  tests.push({ name: qualifiedName(name), fn });
}

export const it = test;

export function describe(name: string, fn: () => void): void {
  suiteStack.push(name);
  try {
    fn();
  } finally {
    suiteStack.pop();
  }
}

function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  return JSON.stringify(a) === JSON.stringify(b);
}

function makeMatchers(actual: unknown, negated: boolean) {
  const assert = (cond: boolean, msg: string) => {
    const pass = negated ? !cond : cond;
    if (!pass) {
      throw new Error(negated ? "Expected not: " + msg : msg);
    }
  };
  return {
    toBe(expected: unknown) {
      assert(Object.is(actual, expected), "Expected " + String(expected) + " but got " + String(actual));
    },
    toEqual(expected: unknown) {
      assert(deepEqual(actual, expected), "Expected " + JSON.stringify(expected) + " but got " + JSON.stringify(actual));
    },
    toStrictEqual(expected: unknown) {
      assert(deepEqual(actual, expected), "Expected " + JSON.stringify(expected) + " but got " + JSON.stringify(actual));
    },
    toBeTruthy() {
      assert(Boolean(actual), "Expected truthy but got " + String(actual));
    },
    toBeFalsy() {
      assert(!actual, "Expected falsy but got " + String(actual));
    },
    toBeNull() {
      assert(actual === null, "Expected null but got " + String(actual));
    },
    toBeUndefined() {
      assert(actual === undefined, "Expected undefined but got " + String(actual));
    },
    toBeDefined() {
      assert(actual !== undefined, "Expected defined value");
    },
    toContain(item: unknown) {
      const ok = typeof actual === "string"
        ? actual.includes(String(item))
        : Array.isArray(actual) && actual.includes(item);
      assert(ok, "Expected " + JSON.stringify(actual) + " to contain " + JSON.stringify(item));
    },
    toMatch(pattern: string | RegExp) {
      const str = String(actual);
      const ok = typeof pattern === "string" ? str.includes(pattern) : pattern.test(str);
      assert(ok, "Expected " + JSON.stringify(str) + " to match " + String(pattern));
    },
    toThrow(expected?: string | RegExp) {
      let threw = false;
      let errMsg = "";
      try {
        (actual as () => unknown)();
      } catch (e: unknown) {
        threw = true;
        errMsg = e instanceof Error ? e.message : String(e);
      }
      if (!threw) {
        assert(false, "Expected function to throw");
        return;
      }
      if (expected !== undefined) {
        const ok = typeof expected === "string" ? errMsg.includes(expected) : expected.test(errMsg);
        assert(ok, "Expected error " + JSON.stringify(errMsg) + " to match " + String(expected));
      } else {
        assert(true, "Expected function to throw");
      }
    },
  };
}

export function expect(actual: unknown) {
  return Object.assign(makeMatchers(actual, false), {
    not: makeMatchers(actual, true),
  });
}

export async function runRegisteredTests() {
  const results: Array<{ name: string; duration: number; error: string }> = [];
  for (const t of tests) {
    const start = performance.now();
    let err = "";
    try {
      await t.fn();
    } catch (e: unknown) {
      err = e instanceof Error && e.stack ? e.stack : String(e);
    }
    results.push({ name: t.name, duration: (performance.now() - start) / 1000, error: err });
  }
  return results;
}
`

// prepareBrowserBundleEntry writes the bundled "vitest" browser adapter module and a thin wrapper
// entrypoint into tmpDir so browser tests import { describe, expect, it, test } from "vitest"
// with no globals injected onto window.
func prepareBrowserBundleEntry(tmpDir, mainSrc string) (entryPath, harnessPath string, err error) {
	harnessPath = filepath.Join(tmpDir, "browser_vitest.ts")
	if err := os.WriteFile(harnessPath, []byte(browserVitestModuleTS), 0644); err != nil {
		return "", "", fmt.Errorf("writing browser vitest harness: %w", err)
	}

	absMain, err := filepath.Abs(mainSrc)
	if err != nil {
		return "", "", fmt.Errorf("resolving browser test entry %s: %w", mainSrc, err)
	}

	entryPath = filepath.Join(tmpDir, "browser_entry.ts")
	entryContent := fmt.Sprintf(
		"import %q;\nimport { runRegisteredTests } from %q;\n(globalThis as Record<string, unknown>).__PLEASE_RUN_TESTS__ = runRegisteredTests;\n",
		absMain,
		harnessPath,
	)
	if err := os.WriteFile(entryPath, []byte(entryContent), 0644); err != nil {
		return "", "", fmt.Errorf("writing browser test entry: %w", err)
	}
	return entryPath, harnessPath, nil
}
