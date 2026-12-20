# Changelog

All notable changes to the TypeScript rules plugin will be documented in this
file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.2.0] - 2026-12-20

### Added

- Companion `:<name>_dev` hot-reload targets on `ts_binary` and `ts_bundle` via
  `dev = True` (plus optional `dev_port`, `dev_flags`, and `dev_html` on
  `ts_bundle`, which implies `dev = True`).
  - `ts_binary(..., dev = True)`: runs the live workspace entrypoint with
    hermetic `bun --hot --no-install` via `plz run //pkg:<name>_dev`.
  - `ts_bundle(..., dev = True)`: runs Bun's built-in HTML dev server with live
    HMR against `dev_html` or an auto-generated HTML shell.
- `please_ts dev prepare|launcher|run` subcommands that map first-party
  `ts_library` imports to live workspace paths (with staged build fallbacks)
  while resolving third-party `ts_module` and `ts_npm_module` packages from the
  isolated `node_modules/.please/` store.

## [1.1.0] - 2026-12-20

### Changed

- `css_bundle` now bundles and minifies CSS via `bun --no-install build` instead
  of `esbuild`.
- Removed `esbuild_toolchain`, `tools/esbuild_toolchain`, `EsbuildTool` in
  `.plzconfig`, and the `ESBUILD_PLATFORM_MAP` constants.

## [1.0.1] - 2026-12-20

### Changed

- Removed the `window` test shim (`window.Deno`, `window.test`, `window.it`,
  `window.describe`, `window.expect`) injected by `browser.go` before evaluating
  browser test bundles. `ts_browser_test` now imports
  `{ describe, expect, it, test }` from `"vitest"` (type-checked against
  `vitest_toolchain` and bundled with a browser-side `"vitest"` adapter module).
- Cleaned up complexity findings across
  `tools/please_ts/{bunenv,compile,npmcache,testrunner}`, removed dead Deno
  cache helpers (`freeze-cache`, `npmcache/freeze.go`, `npmcache/private.go`),
  and updated remaining `ts` docstrings.

## [1.0.0] - 2026-12-20

### Changed

- Replaced Deno with hermetic Bun (`1.5.0`) and native TypeScript `tsc`
  (`7.1.2`) in `ts_toolchain` (with SHA-256-pinned `@types/bun`, `bun-types`,
  `@types/node`, and `undici-types`). Plugin config uses `BunTool` and `TscTool`
  in place of `DenoTool`.
- `ts_library` type-checks with native `tsc` against a sandbox-local
  `tsconfig.json` (`strict: true`, `noImplicitAny: false` by default so untyped
  third-party npm packages work without `@types/*` stubs; pass
  `flags = ["--noImplicitAny"]` to enforce strict implicit-any checks) and an
  isolated hardlinked `node_modules/.please/` store materialized from staged
  `ts_module` and `ts_npm_module` targets.
- `ts_test` uses Vitest running on Bun (`runner = "vitest"`) as the default and
  only unit test runner, emitting JUnit XML and real `FN`/`FNDA`/`BRDA` LCOV
  coverage via `@vitest/coverage-v8` with no Node.js dependency. `Deno.test` and
  `Deno.*` APIs are removed.
- `ts_bundle` and `ts_browser_test` bundle first-party and third-party npm
  sources through `bun build --no-install` in one code path (removing
  `deno bundle` and its `esbuild` cache coupling). `css_bundle` keeps using
  `esbuild_toolchain`.
- `ts_binary` compiles standalone executables offline via
  `bun build --compile --trim` with `trim = True` by default (pass
  `trim = False` to keep unused Bun/Node runtime APIs).
- `vitest_toolchain` installs a read-only `node_modules` tree with Bun rather
  than a mutable Deno cache.

## [0.11.1] - 2026-11-15

### Added

- `ts_library` accepts `test_only = True` so test-helper and fixture libraries
  can be restricted to test targets and excluded from Please coverage reports.

## [0.11.0] - 2026-11-14

### Added

- `css_bundle` fails when a custom property is used with `var()` and no fallback
  but defined in none of the bundle's files, naming the property and every place
  of use (`file.css:line`). A `var()` whose property is missing makes the
  browser drop the whole declaration without any error, so the mistake was
  invisible. A property declared in any rule or registered with `@property`
  counts as defined, `var(--x, fallback)` is not reported, and
  `allow_undefined_vars` lists the properties that are set at runtime (exact
  names or prefixes such as `--chart-*`). The check is on by default: a bundle
  that relied on a missing property now fails until it defines it, gives it a
  fallback or lists it. The CSS scanner also reads `@keyframes`, other at-rule
  blocks and nested rules for `var()` uses and custom property definitions.

## [0.10.0] - 2026-11-08

### Added

- `css_library` and `css_bundle` rules (`please_ts css compile` and
  `please_ts css bundle`): compose modular stylesheets through `deps` with
  automatic diamond-dependency deduplication in topological order, compile-time
  cross-file collision detection for selectors, `@keyframes`, and `:root` custom
  properties, and deterministic minification via the pinned `esbuild` toolchain.

## [0.9.2] - 2026-11-08

### Changed

- Replaced regular expression alias entries in the generated Vitest config with
  an inline Vite `resolveId` plugin that resolves bare specifiers from an exact
  lookup map.

## [0.9.1] - 2026-11-07

### Fixed

- A test, binary or bundle that depends on a library no longer has to list the
  libraries and `ts_module` targets that library imports. `ts_test` and
  `ts_browser_test` failed with `Cannot find module` (Deno) or
  `Could not resolve` (browser bundle) because only the direct dependencies were
  staged. A `ts_library` output now embeds its transitive dependencies at their
  build-output paths, where the import map loader looks (it now also searches
  the directories above the importing module). Each module is embedded once,
  however many paths reach it, as a hard link to the dependency's own output
  where the file system allows it and as a copy otherwise, so the extra disk use
  is small (about 2% on an application with 36 libraries). Hard-linked files are
  shared with the dependency's output: nothing in the rules writes to them, but
  a tool that modifies a staged file in place would change both. See issue #107.

## [0.9.0] - 2026-11-07

### Added

- Pixel screenshots for `ts_browser_test`:
  `await expectScreenshot(name, {selector?, fullPage?})` captures an element,
  the full page or the viewport, and the build compares it with a golden
  `<name>.png` passed as `screenshots`. `pixel_channel_tolerance` and
  `max_diff_ratio` set how much may differ; a failure writes a `<name>.diff.png`
  next to the capture in the `<target>.snapshots` test output. Passing
  `screenshots` also starts the browser with flags that make rendering
  reproducible. The CDP client now dispatches protocol events
  (`CDPClient.OnEvent`), which the capture request uses (`Runtime.addBinding`).
  Phase 2 of issue #103.

## [0.8.0] - 2026-11-06

### Added

- Computed-style snapshots for `ts_browser_test`:
  `expectComputedStyles(name, selector, props)` records the computed style of
  every matching element, and the build compares it with a golden `<name>.json`
  passed as `snapshots`. A difference fails with the element, property, golden
  and actual value; a missing golden and a golden no test recorded both fail.
  Every recording is written to the `<target>.snapshots` test output, so
  accepting a change is a reviewed file copy. See issue #103.
- `viewport = "WIDTHxHEIGHT"` on `ts_browser_test` fixes the emulated window
  size, so media queries resolve the same on every machine.

## [0.7.0] - 2026-10-04

### Added

- Experimental `ts_npm_module` rule: provides an npm package to Deno's own
  `npm:` resolution. The sha256-pinned tarball is extracted by the build into a
  slice of a Deno npm cache that targets merge into their `DENO_DIR`; no
  `node_modules`, no lockfile. CommonJS packages, subpath imports and packages
  with only an `exports` map work as Deno resolves them. Dependencies resolve
  automatically (`resolve_transitive`, on by default, strictly and verified
  against the registry's integrity data, with several versions kept side by side
  when dependents need different ones), or can be declared as separate pinned
  `ts_npm_module` targets with `resolve_transitive = False`. Type checks and
  tests run with `--cached-only`, so a missing module fails instead of being
  downloaded.
- Dependency resolution is reproducible without a lockfile: only versions
  published by the end of the day the root version was published are considered,
  for both `ts_npm_module` and `ts_module`, so the version pinned by its hash
  fixes the result and nothing needs configuring.
- `please_ts unpack --npm-cache`, and the `npmcache`, `registry` and `semver`
  packages behind it.
- npm packages (`ts_npm_module`) work in `ts_bundle`, `ts_binary`, the Vitest
  runner and `ts_browser_test`, not only in type checks and Deno tests. Bundles
  are built by `deno bundle` with the pinned esbuild of the new
  `esbuild_toolchain` (`EsbuildTool`; Deno would otherwise download its own, and
  the build fails if it did). `ts_binary` embeds the packages and runs without a
  cache or network. Vitest gets them as a `node_modules` directory that Deno
  materializes offline from the merged cache in the test's working directory
  (under `plz-out/tmp` only).
- Fixtures for `debug` (CommonJS, transitive dependency), `highlight.js`
  (CommonJS, subpaths) and `@codemirror/legacy-modes` (exports map only),
  automatic and fully pinned.

### Fixed

- Targets that use the Vitest runner no longer write into the shared
  `vitest_toolchain` output. Vitest and the type check of a `ts_test` ran the
  unversioned `npm:vitest`, which resolves to the registry's latest release
  rather than the cached one and was downloaded into that cache at run time;
  they now use the cached version, and the `package.json` for coverage does too.
- `ts_module`'s automatic dependency resolution (`resolve_transitive`) is now
  strict and verified. It used to fall back to the `latest` version when no
  version satisfied a range, verify no download against the registry's integrity
  data, keep the first version of a package silently when a second dependent
  needed an incompatible one, and only print a warning, leaving an incomplete
  tree, when resolution failed. A range that no version satisfies, an integrity
  mismatch, a tarball that holds another package and conflicting versions are
  now build errors; unresolvable peer dependencies stay warnings. Version ranges
  are interpreted completely (`||`, hyphen and x-ranges, prereleases) instead of
  only `^`, `~` and `>=`. **This can make builds fail that used to pass with an
  incomplete or inconsistent tree.**

## [0.6.0] - 2026-10-03

### Added

- `ts_test` keeps the raw lcov report of its coverage tool as a declared test
  output, `plz-out/bin/<package>/<name>.lcov`, with repository-relative paths
  and the function (`FN`/`FNDA`) and branch (`BRDA`) records that Please's
  merged `coverage.xml` and `coverage.json` do not carry. It is written by both
  the Deno and the Vitest runner under `plz cover`, and is empty otherwise.
- `please_ts testrunner --lcov-file` flag.
- Branchy coverage fixtures (`test/ts/lib:branches_test` and
  `branches_vitest_test`) and a CI smoke test asserting the exported functions
  and branches.

### Changed

- The repository `.plzconfig` sets `[cover] fileextension = .ts`.

### Fixed

- `plz cover` now works for `ts_test` targets with `runner = "vitest"`. Vitest's
  lcov report is written to a scratch subdirectory (Vitest empties its reports
  directory, which previously was the test working directory) and converted to
  the Cobertura file Please reads.
- `vitest_toolchain` now also caches `@vitest/coverage-v8` so coverage works
  offline.

### Documentation

- Documented the raw lcov export: location, contents, lifetime and merging.
- Documented the required `[cover]` setting, report location, format and
  contents for TypeScript.
- Added a CI coverage smoke test for the Deno and Vitest runners.

## [0.5.2] - 2026-10-01

### Fixed

- Fixed Vitest failing to resolve nested `module_name` aliases (e.g. a library
  `@scope/app` importing `@scope/app/components/widget`). Generated Vitest
  config now emits ordered, exact-match alias entries so a parent alias no
  longer prefix-captures a nested one.

## [0.5.1] - 2026-09-27

### Fixed

- Fixed timing race condition in `please_ts testrunner` browser test execution
  where CDP client evaluated test scripts before Chromium finished navigating
  from `about:blank` to the test HTML file.
- Explicitly issued `Page.navigate` to local test file URL and polled for
  `file:` protocol readiness and DOM initialization before executing test
  suites.
- Guarded `localStorage` against document access denial exceptions in
  constrained headless CI runner sandboxes.

## [0.5.0] - 2026-09-27

### Added

- Added automatic transitive dependency resolution in `please_ts unpack` and
  `ts_module` via the npm registry (`resolve_transitive = True`), eliminating
  the need to manually declare non-singleton transitive packages in
  `third_party/ts`.
- Synthesized W3C Import Map `scopes` in `please_ts importmap` to encapsulate
  transitive dependencies within private module subpaths (`./.deps/<pkg>`),
  preventing global namespace pollution and supporting conflicting versions of
  shared utilities.
- Implemented explicit target precedence: any top-level explicit `deps` target
  (such as `third_party/ts:react` or `third_party/ts:ms`) automatically
  overrides and redirects private internal module dependencies to the shared
  rule.
- Added automatic singleton and peer dependency hoisting: undeclared peer
  dependencies and singletons are automatically hoisted to the root `imports`
  map.
- Symlinked `.deps` to `node_modules` inside extracted module directories and
  propagated `NODE_PATH` in `please_ts testrunner` to support CommonJS
  `require()` resolution under Deno.
- Added `--unstable-detect-cjs`, `--allow-read`, and `--allow-env` flags to Deno
  test execution and binary compilation for legacy CommonJS interop.

## [0.4.0] - 2026-09-25

### Added

- Added `vitest_toolchain` rule to assemble a hermetic Vitest cache using
  `deno cache npm:vitest@{version}`.
- Added `VitestTool` plugin configuration in `.plzconfig` defaulting to
  `//tools/vitest_toolchain:toolchain`.
- Added support for running `ts_test(..., runner = "vitest")` hermetically
  offline using `--no-remote` and the pre-cached `vitest_toolchain` directory
  (`DENO_DIR`).
- Automatically synthesized `im.Imports["vitest"] = "npm:vitest"` in
  `please_ts compile` when `--vitest-dir` is provided, enabling
  `import { ... } from "vitest"` without manual third-party package definitions.
- Added integration test `//test/ts/lib:calculator_vitest_test` validating
  hermetic Vitest test execution against workspace libraries.

### Changed

- Removed host `$PATH` lookup (`exec.LookPath("vitest")`) in
  `please_ts testrunner`, ensuring all Vitest test runs execute hermetically via
  `deno run --no-remote -A npm:vitest`.
- Filtered out `vitest` and `chai` from Vite's `resolve.alias` synthesis so
  Vitest resolves its own built-in runner modules without collisions, while
  aliasing workspace packages (e.g. `@domain/calculator`).

## [0.3.0] - 2026-09-25

### Added

- Added `browser_toolchain` rule providing hermetic headless Chromium
  (`chrome-headless-shell` v154.0.8037.57) for `linux_amd64`, `linux_arm64`,
  `darwin_amd64`, and `darwin_arm64`.
- Added native standard-library CDP (Chrome DevTools Protocol) WebSocket client
  in Go (`tools/please_ts/testrunner/cdp.go`) to execute in-browser tests
  hermetically without host browser or external runner dependencies.
- Added `runner = "browser"` default for `ts_browser_test` and configured
  `BrowserTool` in `.plzconfig`.
- Extended `please_ts unpack` with `--archive`, `--binary`, and `--symlink` to
  extract `.zip` toolchains and stage binaries without hardcoded shell scripts.
- Added automatic `vitest.config.mjs` synthesis in `runVitest` mapping Please
  import maps into Vite's `resolve.alias` for workspace package resolution.

### Changed

- Upgraded default hermetic Deno toolchain (`DEFAULT_DENO_VERSION`) to `2.9.7`
  across all supported platforms, enabling `node:util.parseEnv` and modern Node
  compatibility for Vitest.

## [0.2.1] - 2026-09-20

### Changed

- Defaulted `ts_bundle` to use `esbuild` via hermetic Deno for bundling,
  minification, and module resolution.
- Synthesize import maps directly into `esbuild` `--alias` flags to accurately
  resolve bare specifiers and subpath package mappings.

### Removed

- Removed naive regex-based `minifyJS` and sequential file concatenation in
  `please_ts bundle` that corrupted code containing URLs and regular
  expressions.

## [0.2.0] - 2026-09-20

### Added

- Support for package-level module mapping in `ts_library` and
  `ts_metadata.json`, allowing individual file imports without barrel index
  files.
- Support for automatic module name derivation in `ts_library`, `ts_binary`,
  `ts_bundle`, `ts_test`, and `ts_browser_test` using configurable
  `ModulePrefix` (`[PluginConfig "module_prefix"]`).

## [0.1.2] - 2026-09-18

### Fixed

- Verified and updated precompiled binary checksums in `tools/BUILD` for
  `please_ts` across `linux_amd64`, `linux_arm64`, `darwin_amd64`, and
  `darwin_arm64`.

## [0.1.1] - 2026-09-17

### Fixed

- Fixed Starlark f-string quote syntax error when passing CLI `flags` in
  `ts_library`, `ts_binary`, `ts_bundle`, `ts_test`, and `ts_browser_test`.
- Standardized CLI flag description and usage from singular `source files` to
  `sources` across `please_ts` subcommands.

## [0.1.0] - 2026-09-13

### Added

- First-class hermetic TypeScript and JavaScript build definitions:
  - `ts_module`: Downloads and extracts npm packages with optional integrity
    verification.
  - `ts_library`: Hermetic type checking via `deno check` and ephemeral import
    maps.
  - `ts_binary`: Standalone self-contained native executable compilation via
    `deno compile`.
  - `ts_bundle`: Web/browser distribution asset bundling.
  - `ts_test`: Sandboxed unit and DOM tests using `deno test` or `vitest` with
    native JUnit XML and Cobertura XML test coverage.
  - `ts_browser_test`: Hermetic in-browser testing using `@vitest/browser` and
    sandboxed browser binaries.
- Hermetic standalone Deno toolchain (`ts_toolchain`) for `linux_amd64`,
  `linux_arm64`, `darwin_amd64`, and `darwin_arm64`.
- `tools/please_ts` orchestrator tool written in Go with commands for `compile`,
  `bundle`, `testrunner`, `unpack`, and `importmap`.
