# TypeScript Rules for Please

This directory documents the hermetic TypeScript build rules for
[Please](https://please.build), backed by Bun (`1.5.0`), native TypeScript `tsc`
(`7.1.2`), and Vitest.

---

## Highlights

- **Hermetic Toolchain**: Pins standalone Bun (`1.5.0`), native `tsc` (`7.1.2`),
  and Bun/Node type definitions by SHA-256. No host Node.js, npm, or Bun
  required.
- **No Workspace `node_modules` or Lockfiles**: Third-party npm dependencies are
  declared with `ts_npm_module` or `ts_module` and materialized per sandbox into
  an isolated `node_modules/.please/` store.
- **Strict Boundary Enforcement**: Builds and tests run offline with
  `--no-install`. Targets can import only their declared `deps`.
- **Single Unit Test Runner**: `ts_test` runs Vitest on Bun with JUnit XML and
  full function and branch (`FN`/`FNDA`/`BRDA`) LCOV coverage.

---

## Quick Start

### 1. Configure the Plugin

In `plugins/BUILD`:

```starlark
plugin_repo(
    name = "ts",
    owner = "wcodesoft",
    plugin = "please-rules",
    revision = "ts-v1.0.0",
)
```

In `.plzconfig`:

```ini
[Plugin "ts"]
Target = //plugins:ts
BunTool = //tools/ts_toolchain:toolchain|bun
TscTool = //tools/ts_toolchain:toolchain|tsc
```

### 2. Define Targets

In your `BUILD` file:

```starlark
subinclude("///ts//build_defs:ts")

# 1. Declare third-party npm dependencies
ts_module(
    name = "clsx",
    package = "clsx",
    version = "2.1.1",
    hashes = ["6320104b491ca645120e8f99589ce663ff1fb337ba80066719a011bd95320303"],
)

# 2. Compile a modular library
ts_library(
    name = "calculator",
    srcs = ["calculator.ts"],
    module_name = "@domain/calculator",
    visibility = ["PUBLIC"],
)

# 3. Compile a standalone native executable
ts_binary(
    name = "app",
    main = "main.ts",
    deps = [":calculator"],
)

# 4. Bundle a web distribution asset
ts_bundle(
    name = "app_bundle",
    main = "main.ts",
    deps = [":calculator"],
    format = "esm",
)

# 5. Run hermetic unit tests
ts_test(
    name = "calculator_test",
    srcs = ["calculator_test.ts"],
    deps = [":calculator"],
)
```

---

## Documentation

- [Architecture Guide](architecture.md): Deep-dive into toolchain sandboxing and
  ephemeral import maps.
- [Rules Reference](rules.md): Detailed parameter reference for all build
  definitions.
- [Usage & Examples](usage.md): Practical usage examples, testing patterns, and
  bundling workflows.
