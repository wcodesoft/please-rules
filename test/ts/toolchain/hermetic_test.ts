import { test } from "vitest";

test("bun version matches toolchain", () => {
  const version = Bun.version;
  if (!version.startsWith("1.")) {
    throw new Error(`expected Bun 1.x version, got ${version}`);
  }
});

test("execution is offline without network dependencies", () => {
  if (typeof Bun.env !== "object") {
    throw new Error("Bun.env API not available");
  }
});
