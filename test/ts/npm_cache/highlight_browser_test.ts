import { expect, test } from "vitest";
import { highlight } from "@test/highlight";

test("highlight.js (an npm package) runs inside the browser", () => {
  expect(highlight("package main").includes("hljs-keyword")).toBeTruthy();
});
