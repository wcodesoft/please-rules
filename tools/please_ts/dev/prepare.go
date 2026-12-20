// Package dev prepares and runs hermetic Bun hot-reload companion targets for ts_binary and ts_bundle.
package dev

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tools/please_ts/bunenv"
	"tools/please_ts/importmap"
)

const (
	// ModeBinary runs a TypeScript entrypoint with `bun --hot`.
	ModeBinary = "binary"
	// ModeBundle runs Bun's built-in HTML dev server with HMR.
	ModeBundle = "bundle"
	// ManifestFile is the metadata file written into a prepared dev environment directory.
	ManifestFile = "dev_manifest.json"
)

// ImportEntry maps a module specifier to its live workspace source path and a staged build fallback.
type ImportEntry struct {
	Workspace string `json:"workspace"`
	Fallback  string `json:"fallback,omitempty"`
}

// Manifest describes a prepared dev companion target using workspace-relative paths only.
type Manifest struct {
	Mode         string                 `json:"mode"`
	Main         string                 `json:"main"`
	MainFallback string                 `json:"main_fallback,omitempty"`
	HTML         string                 `json:"html,omitempty"`
	HTMLFallback string                 `json:"html_fallback,omitempty"`
	Port         int                    `json:"port,omitempty"`
	Flags        []string               `json:"flags,omitempty"`
	Imports      map[string]ImportEntry `json:"imports,omitempty"`
}

// PrepareOptions configures build-time preparation of the isolated dev environment directory.
type PrepareOptions struct {
	Out        string
	Mode       string
	Main       string
	HTML       string
	Port       int
	Srcs       []string
	Deps       []string
	ModuleName string
	Flags      []string
}

// LauncherOptions configures emitting the executable companion launcher script.
type LauncherOptions struct {
	Out      string
	EnvDir   string
	ToolPath string
	BunPath  string
}

// Prepare materializes an offline node_modules tree and a relocatable dev_manifest.json into opts.Out.
func Prepare(opts PrepareOptions) error {
	if err := validatePrepareOptions(opts); err != nil {
		return err
	}
	if err := os.MkdirAll(opts.Out, 0755); err != nil {
		return err
	}

	tmpTsConfig := filepath.Join(opts.Out, ".tsconfig.prepare.json")
	env, err := bunenv.Prepare(bunenv.Options{
		WorkDir:        ".",
		NodeModulesDir: filepath.Join(opts.Out, "node_modules"),
		TsConfigPath:   tmpTsConfig,
		ModuleName:     opts.ModuleName,
		Srcs:           opts.Srcs,
		Deps:           opts.Deps,
	})
	if err != nil {
		return fmt.Errorf("failed preparing dev environment: %w", err)
	}
	defer func() { _ = os.Remove(env.TsConfigPath) }()

	rawPaths, err := readTsConfigPaths(env.TsConfigPath)
	if err != nil {
		return err
	}

	wsMap := indexLibraryWorkspacePaths(".")
	imports, err := buildImportEntries(rawPaths, filepath.Dir(env.TsConfigPath), opts.Out, wsMap)
	if err != nil {
		return err
	}

	manifest := Manifest{
		Mode:    opts.Mode,
		Main:    filepath.ToSlash(filepath.Clean(opts.Main)),
		Port:    opts.Port,
		Flags:   opts.Flags,
		Imports: imports,
	}
	manifest.MainFallback, err = stageFallback(opts.Main, opts.Out)
	if err != nil {
		return err
	}
	if opts.HTML != "" {
		manifest.HTML = filepath.ToSlash(filepath.Clean(opts.HTML))
		manifest.HTMLFallback, err = stageFallback(opts.HTML, opts.Out)
		if err != nil {
			return err
		}
	}

	return writeJSON(filepath.Join(opts.Out, ManifestFile), manifest)
}

func validatePrepareOptions(opts PrepareOptions) error {
	if opts.Out == "" {
		return fmt.Errorf("output directory must be specified for dev prepare")
	}
	if opts.Main == "" {
		return fmt.Errorf("main entry point must be specified for dev prepare")
	}
	if opts.Mode != ModeBinary && opts.Mode != ModeBundle {
		return fmt.Errorf("unsupported dev mode %q: expected %q or %q", opts.Mode, ModeBinary, ModeBundle)
	}
	return nil
}

// WriteLauncher emits a relocatable POSIX shell wrapper that invokes `please_ts dev run`.
func WriteLauncher(opts LauncherOptions) error {
	if opts.Out == "" {
		return fmt.Errorf("output path must be specified for dev launcher")
	}
	if opts.EnvDir == "" {
		return fmt.Errorf("env directory must be specified for dev launcher")
	}
	if opts.ToolPath == "" {
		return fmt.Errorf("tool path must be specified for dev launcher")
	}

	bunPath := opts.BunPath
	if bunPath == "" {
		bunPath = "bun"
	}

	if err := os.MkdirAll(filepath.Dir(opts.Out), 0755); err != nil {
		return err
	}

	script := formatLauncherScript(
		normalizeRepoRelPath(opts.EnvDir),
		normalizeRepoRelPath(opts.ToolPath),
		normalizeRepoRelPath(bunPath),
	)
	return os.WriteFile(opts.Out, []byte(script), 0755)
}

func normalizeRepoRelPath(p string) string {
	slash := filepath.ToSlash(p)
	if idx := strings.Index(slash, "/plz-out/"); idx >= 0 {
		return slash[idx+1:]
	}
	return slash
}

func formatLauncherScript(envDir, toolPath, bunPath string) string {
	return fmt.Sprintf(`#!/bin/sh
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
case "$SCRIPT_DIR" in
  */plz-out/bin/*) REPO_ROOT=${SCRIPT_DIR%%%%/plz-out/bin/*} ;;
  */plz-out/bin)   REPO_ROOT=${SCRIPT_DIR%%%%/plz-out/bin} ;;
  *)               REPO_ROOT=$(pwd) ;;
esac
resolve_path() {
  case "$1" in
    /*)  printf '%%s' "$1" ;;
    */*) printf '%%s/%%s' "$REPO_ROOT" "$1" ;;
    *)   printf '%%s' "$1" ;;
  esac
}
TOOL_BIN=$(resolve_path %s)
ENV_DIR=$(resolve_path %s)
BUN_BIN=$(resolve_path %s)
exec "$TOOL_BIN" dev run --root "$REPO_ROOT" --env "$ENV_DIR" --bun "$BUN_BIN" -- "$@"
`, shellQuote(toolPath), shellQuote(envDir), shellQuote(bunPath))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func readTsConfigPaths(tsConfigPath string) (map[string][]string, error) {
	data, err := os.ReadFile(tsConfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed reading temporary tsconfig: %w", err)
	}
	var cfg struct {
		CompilerOptions struct {
			Paths map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed parsing temporary tsconfig: %w", err)
	}
	return cfg.CompilerOptions.Paths, nil
}

func indexLibraryWorkspacePaths(root string) map[string]string {
	wsMap := map[string]string{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.IsDir() || d.Name() != "ts_metadata.json" {
			return nil
		}
		registerMetadataWorkspacePaths(root, path, wsMap)
		return nil
	})
	return wsMap
}

func registerMetadataWorkspacePaths(root, metaPath string, wsMap map[string]string) {
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return
	}
	var meta importmap.ModuleMetadata
	if err := json.Unmarshal(data, &meta); err != nil || meta.SourcePath == "" {
		return
	}
	relDir, err := filepath.Rel(root, filepath.Dir(metaPath))
	if err != nil {
		return
	}
	for _, f := range meta.Files {
		sandboxKey := filepath.ToSlash(filepath.Clean(filepath.Join(relDir, f)))
		wsMap[sandboxKey] = filepath.ToSlash(filepath.Clean(filepath.Join(meta.SourcePath, f)))
	}
}

func buildImportEntries(rawPaths map[string][]string, configDir, outDir string, wsMap map[string]string) (map[string]ImportEntry, error) {
	absWork, err := filepath.Abs(".")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(rawPaths))
	for k := range rawPaths {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	imports := make(map[string]ImportEntry, len(keys))
	for _, spec := range keys {
		targets := rawPaths[spec]
		if len(targets) == 0 {
			continue
		}
		targetAbs := filepath.Clean(filepath.Join(configDir, filepath.FromSlash(targets[0])))
		sandboxRel, err := filepath.Rel(absWork, targetAbs)
		if err != nil {
			continue
		}
		sandboxKey := filepath.ToSlash(filepath.Clean(sandboxRel))
		wsRel := sandboxKey
		if mapped, ok := wsMap[sandboxKey]; ok {
			wsRel = mapped
		}
		fallback, err := stageFallback(sandboxRel, outDir)
		if err != nil {
			return nil, err
		}
		imports[spec] = ImportEntry{
			Workspace: wsRel,
			Fallback:  fallback,
		}
	}
	return imports, nil
}

func stageFallback(srcRel, outDir string) (string, error) {
	cleanRel := filepath.Clean(srcRel)
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", nil
	}
	info, err := os.Stat(cleanRel)
	if err != nil || info.IsDir() {
		return "", nil
	}
	fallbackRel := filepath.ToSlash(filepath.Join("staged", cleanRel))
	dst := filepath.Join(outDir, filepath.FromSlash(fallbackRel))
	if _, err := os.Lstat(dst); err == nil {
		return fallbackRel, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", err
	}
	if err := copyFile(cleanRel, dst); err != nil {
		return "", err
	}
	return fallbackRel, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}
