import { test } from "vitest";
import { hello } from "@transitive/components/index.ts";

test("a package's own imports resolve when they are transitive dependencies", () => {
  const got = hello("world");
  if (got !== "hello world at /home") {
    throw new Error("unexpected result: " + got);
  }
});
