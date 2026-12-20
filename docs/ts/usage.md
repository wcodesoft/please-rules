# TypeScript Rules Usage & Guides

This guide walks through creating, testing, and bundling TypeScript applications
in Please.

---

## 1. Creating Libraries and Aliases

Declare modular libraries with explicit `module_name` attributes so downstream
targets can import using bare specifiers:

```starlark
# src/math/BUILD
ts_library(
    name = "math",
    srcs = ["calculator.ts"],
    module_name = "@app/math",
    visibility = ["PUBLIC"],
)
```

Inside `calculator.ts`:

```typescript
export function add(a: number, b: number): number {
  return a + b;
}
```

Consumers can import either via alias or relative paths:

```typescript
import { add } from "@app/math";
```

### Direct Subpath Imports Without Barrel Files

When your library contains multiple component files, consumers can import
individual files directly without needing an `index.ts` barrel file:

```starlark
ts_library(
    name = "common",
    srcs = [
        "Badge.ts",
        "MetricCard.ts",
        "Modal.ts",
    ],
    module_name = "@repo/dashboard/components/common",
)
```

Downstream targets can import individual components directly:

```typescript
import { MetricCard } from "@repo/dashboard/components/common/MetricCard";
import { Badge } from "@repo/dashboard/components/common/Badge";
```

### Automatic Module Name Derivation

You can omit `module_name` on `ts_library` targets. If
`[Plugin "ts"] ModulePrefix = @repo` is set in `.plzconfig`, the module name is
automatically derived:

- If target `name` matches the directory name or is `lib`:
  `{ModulePrefix}/{package}` (e.g. `@repo/dashboard/components/common`).
- Otherwise: `{ModulePrefix}/{package}/{name}`.

```starlark
# In src/components/BUILD
ts_library(
    name = "components",
    srcs = ["Button.tsx", "Input.tsx"],
    # module_name is automatically derived as @repo/src/components
)
```

---

## 2. Using NPM Packages with `ts_module`

Declare third-party packages in `third_party/js/BUILD`:

```starlark
# third_party/js/BUILD
ts_module(
    name = "clsx",
    package = "clsx",
    version = "2.1.1",
    hashes = ["6320104b491ca645120e8f99589ce663ff1fb337ba80066719a011bd95320303"],
    visibility = ["PUBLIC"],
)
```

In your application library:

```starlark
ts_library(
    name = "components",
    srcs = ["Button.tsx"],
    deps = ["//third_party/js:clsx"],
)
```

---

## 3. Running Unit Tests

Define tests with `ts_test`:

```starlark
ts_test(
    name = "calculator_test",
    srcs = ["calculator_test.ts"],
    deps = [":math"],
)
```

Inside `calculator_test.ts`:

```typescript
import { expect, it } from "vitest";
import { add } from "@app/math";

it("add calculates properly", () => {
  expect(add(2, 2)).toBe(4);
});
```

Run tests via Please:

```bash
./pleasew test //src/math:calculator_test
```

---

## 4. Compiling Standalone Binaries

Compile CLI tools into standalone executables that run offline without Bun or
Node installed (`--trim` is enabled by default; pass `trim = False` to keep
unused runtime APIs):

```starlark
ts_binary(
    name = "cli",
    main = "cli.ts",
    deps = [":math"],
)
```

Run the built executable:

```bash
./pleasew run //src/cli:cli
```

---

## 5. Modular CSS Libraries & Minified Bundling (`css_library` & `css_bundle`)

Define modular CSS building blocks with `css_library` and assemble production
stylesheets with `css_bundle`:

```starlark
# ui/tokens/BUILD
css_library(
    name = "tokens",
    srcs = ["tokens.css"],
    visibility = ["PUBLIC"],
)

# ui/button/BUILD
css_library(
    name = "button",
    srcs = ["button.css"],
    deps = ["//ui/tokens"],
    visibility = ["PUBLIC"],
)

# pages/dashboard/BUILD
css_bundle(
    name = "dashboard_styles",
    srcs = ["dashboard.css"],
    deps = [
        "//ui/button",
        "//ui/card",
    ],
    out = "dashboard.min.css",
)
```

### How It Stays Small, Predictable, and Collision-Free

1. **Graph-Driven Inclusion (No `used_in` Required)**: Only the `css_library`
   targets reachable in the bundle's `deps` graph contribute CSS. Unused
   components are never included.
2. **Diamond Dependency Deduplication**: Shared libraries (like `//ui/tokens`)
   reached through multiple components are emitted **once** in topological order
   (`deps` before dependents).
3. **Compile-Time Cross-File Collision Detection**: If two different `.css`
   files in the dependency graph define the same selector (in the same `@media`
   / `@supports` scope), the same `@keyframes` name, or the same `:root` custom
   property (`--*`), the build fails with the exact file paths and line numbers.
4. **Deterministic Minification**: `bun build` strips comments and whitespace,
   shortens colors (including inside custom property values), collapses
   shorthand properties (`margin`, `padding`), and merges duplicate rules inside
   a file.

---

## Code Coverage (`plz cover`)

### Required `[cover]` setting

Please only reports coverage for files whose extension is listed under `[cover]`
in your `.plzconfig`. The TypeScript plugin cannot set this for you; without it
the report is silently `Total coverage: No data`, or lists files of other
languages instead of yours.

```ini
[cover]
fileextension = .ts
```

If your repository mixes languages, add one `fileextension` line per extension.

### Running

```bash
./pleasew cover //src/...
```

`ts_test` runs Vitest on Bun using the V8 provider (`@vitest/coverage-v8`),
which `vitest_toolchain` installs alongside Vitest so coverage works offline
with no Node.js binary on `PATH`.

### Report output

- **Location**: Please merges the per-test results into
  `plz-out/log/coverage.xml` (Cobertura XML) and `plz-out/log/coverage.json`
  (per-file line markers plus per-file and per-directory percentages).
- **Contents**: line coverage only. Branch coverage and per-function data are
  not emitted, so consumers cannot join coverage with per-function complexity
  from this report.
- **Format**: Vitest writes its lcov report to a scratch directory (Vitest
  empties its reports directory, so it cannot be the test working directory),
  and `please_ts` converts it to Cobertura XML at `$COVERAGE_FILE`.

### Raw lcov export (functions and branches)

Please reduces every coverage report to per-line data. Each `ts_test` also keeps
the coverage tool's own lcov report, which has the function (`FN`/`FNDA`) and
branch (`BRDA`) records that `coverage.xml` and `coverage.json` do not:

- **Location**: `plz-out/bin/<package>/<target name>.lcov`, for example
  `plz-out/bin/test/ts/lib/branches_test.lcov`. It is declared as a test output,
  so it is written next to the test binary.
- **Content**: lcov with repository-relative paths, including lines, functions
  (`FN`/`FNDA`), and branches (`BRDA`). The file is empty unless the test ran
  under `plz cover`.
- **Lifetime**: the file reflects the last test run that actually executed. Read
  it right after `./pleasew cover --rerun <target>`; do not assume it is
  recreated when Please reuses a cached result.
- **Merging**: reports from several targets can be merged with the shared
  `tools/common/lcov` package.

---

## npm Packages with Full Node/ESM Resolution (`ts_npm_module`)

`ts_module` unpacks a package and describes it with a single entry file, which
cannot express CommonJS packages, subpath imports (`highlight.js/lib/core`) or
packages that only have an `exports` map. `ts_npm_module` unpacks the package
and its transitive dependency closure offline, and `please_ts` materializes a
per-sandbox hardlinked `node_modules/.please/` store so `tsc`, `bun build`,
`bun build --compile`, and Vitest resolve packages natively:

```starlark
ts_npm_module(
    name = "debug",
    hashes = ["c803a8ca9b835b7a75f7150ee52f7f640675515bafbe8f5da78fcc0ae12914ac"],
    version = "4.3.7",
)

ts_library(
    name = "humanize",
    srcs = ["humanize.ts"],
    module_name = "@app/humanize",
    deps = [":debug"],
)

ts_test(
    name = "humanize_test",
    srcs = ["humanize_test.ts"],
    deps = [":debug", ":humanize"],  # list the npm module itself, as with ts_module
)
```

```typescript
import createDebug from "debug"; // CommonJS, and it needs the package "ms"
```

- **Dependencies resolve automatically** (`resolve_transitive`, on by default,
  as for `ts_module`): `debug` needs `ms`, and nothing else has to be declared.
  The build resolves dependencies from the registry, strictly: a range that no
  version satisfies, a download that does not match the registry's integrity
  data, or a tarball that holds another package fails the build. Dependents that
  need different versions of one package each get their own isolated store entry
  under `node_modules/.please/`, which `ts_module`'s single `.deps` directory
  cannot do. Optional and peer dependencies are not fetched.
- **Reproducible without a lockfile**: only dependency versions published by the
  end of the day the root version was published are considered, so the version
  you pin by hash fixes the result and nothing needs configuring. Bump the root
  version to move the dependencies forward. If the registry does not know the
  root version's publish time (a private registry, a tarball from another URL),
  the build says so and does not pin.
- **Cost of automatic resolution**: the build needs network access (so no
  sandbox for these targets) and trusts the registry for everything except the
  root tarball.
- **Fully pinned alternative**: with `resolve_transitive = False` nothing is
  resolved. Every dependency, and theirs, is its own `ts_npm_module` in `deps`,
  each with its own tarball hash, and the build needs no network access. The
  build fails and names any dependency that is missing. Dependencies you do list
  in `deps` are always used as they are, never resolved again, so the two modes
  can be mixed.
- **Offline and isolated afterwards**: every action runs offline with
  `--no-install` against the sandbox-local `node_modules/.please/` store
  (deleted by Please after the action; nothing is written to the workspace).
  Only direct `deps` are linked at top-level `node_modules/`, so importing an
  undeclared transitive package fails in both `tsc` and Bun.
- **Standard resolution**: `exports` maps, CommonJS, subpaths, and bundled
  `.d.ts` files resolve through standard Node/Bundler rules. Untyped third-party
  JS packages work without `@types/*` stubs because the generated tsconfig uses
  `strict: true` with `noImplicitAny: false` by default (pass
  `flags = ["--noImplicitAny"]` to enforce strict implicit-any checks).
- **Where it works**: `ts_library`, `ts_test` (Vitest on Bun),
  `ts_browser_test`, `ts_bundle`, and `ts_binary`.

### Bundling and compiling

`ts_bundle` and `ts_browser_test` bundle first-party and third-party npm sources
through `bun build --no-install` in one code path.

`ts_binary` runs `bun build --compile --trim --no-install` offline, embedding
all code and npm dependencies into a standalone executable with no external
runtime download. Pass `trim = False` if a binary loads Bun or Node APIs through
dynamic expressions.

`ts_module` resolves its dependencies by the same rules (strictly, verified, as
of the root's publish day), with the limit of one version per package: two
dependents that need incompatible versions fail the build and name each other.

The fixtures in `test/ts/npm_cache` cover a CommonJS package with a transitive
dependency (`debug`), a CommonJS package imported through subpaths
(`highlight.js`), and an ES module package that only has an `exports` map and no
`main` (`@codemirror/legacy-modes`), each with automatic resolution and, for the
last two, with every dependency pinned explicitly.
