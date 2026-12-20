# TypeScript Rules Architecture

This document describes the architectural design of `please-rules`'s TypeScript
toolchain, type-checking, bundling, and testing pipeline.

---

## 1. Hermetic Toolchain (`ts_toolchain`)

The `ts_toolchain` rule downloads SHA-256-pinned Bun, native TypeScript (`tsc`),
and Bun/Node type packages and extracts them inside the build sandbox:

```txt
plz-out/bin/tools/ts_toolchain/toolchain/
├── bin/
│   └── bun                 # Hermetic standalone Bun executable (v1.5.0)
├── tsc/
│   └── lib/
│       ├── tsc             # Native TypeScript compiler (v7.1.2)
│       └── lib.*.d.ts      # Standard TypeScript lib declarations
└── types/
    └── node_modules/       # Pinned @types/bun, bun-types, @types/node, undici-types
```

### Hermeticity Mechanism

Every build and test action runs offline:

- `tsc` runs against a sandbox-local `.tsconfig.please.json` with explicit
  `files` and `paths`.
- `bun build`, `bun build --compile`, and Vitest run with `--no-install`, so any
  undeclared package fails the action offline instead of reaching the network.
- Third-party packages staged from `ts_npm_module` and `ts_module` targets are
  hardlinked into a sandbox-local pnpm-style `node_modules/.please/` store, with
  only direct `deps` symlinked at top-level `node_modules/`. Transitive packages
  remain isolated inside their parent's store directory.
- `vitest_toolchain` is a read-only `node_modules` directory symlinked into test
  sandboxes, with no shared mutable cache state.

---

## 2. CLI Helper (`tools/please_ts`)

Written in Go and compiled with Please's hermetic Go toolchain, `please_ts`
orchestrates build actions:

- **`bunenv`**:
  - Synthesizes the target import map and writes an ephemeral
    `.tsconfig.please.json` (`strict: true`, `noImplicitAny: false` by default
    so untyped third-party npm packages work without `@types/*`).
  - Materializes the isolated `node_modules/.please/` store from staged
    `ts_npm_module` and `ts_module` outputs.
- **`compile`**:
  - Runs `tsc -p .tsconfig.please.json --noEmit`.
  - Emits library output, `ts_metadata.json`, and embedded transitive
    dependencies.
- **`binary`**:
  - Runs `bun --tsconfig-override=... --no-install build --compile [--trim]`.
  - Produces a single offline native executable (`--trim` enabled by default).
- **`bundle`**:
  - Runs `bun --tsconfig-override=... --no-install build` for both first-party
    and third-party npm sources, supporting `esm`, `iife`, and `cjs` formats,
    minification, and source maps.
- **`testrunner`**:
  - Runs unit tests with Vitest on Bun (`runner = "vitest"`) or browser tests in
    headless Chromium via CDP.
  - Emits JUnit XML (`test.results`) and, when coverage is enabled, Cobertura
    XML plus raw LCOV (`FN`/`FNDA` and `BRDA`) via `@vitest/coverage-v8`.
- **`unpack`**:
  - Unpacks third-party npm package tarballs for `ts_module` and
    `ts_npm_module`.
