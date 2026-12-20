package dev

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// RunOptions configures launching Bun at `plz run` time.
type RunOptions struct {
	EnvDir string
	Bun    string
	Root   string
	Port   int
	Args   []string
}

// Run launches Bun in hot-reload mode against the live workspace files.
func Run(opts RunOptions) error {
	if opts.EnvDir == "" {
		return fmt.Errorf("env directory must be specified for dev run")
	}

	absEnv, err := filepath.Abs(opts.EnvDir)
	if err != nil {
		return err
	}
	root, err := resolveWorkspaceRoot(opts.Root)
	if err != nil {
		return err
	}

	manifest, err := readManifest(filepath.Join(absEnv, ManifestFile))
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "please-ts-dev-*")
	if err != nil {
		return fmt.Errorf("failed creating dev runtime directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	exactPaths := resolveExactImportPaths(manifest.Imports, root, absEnv)
	tsConfigPath, bunfigPath, err := writeRuntimeConfigs(tmpDir, absEnv, exactPaths)
	if err != nil {
		return err
	}

	entryPath, err := resolveEntryPath(manifest, root, absEnv, tmpDir)
	if err != nil {
		return err
	}

	bunBin := opts.Bun
	if bunBin == "" {
		bunBin = "bun"
	}

	args := buildBunDevArgs(manifest, opts, tsConfigPath, bunfigPath, entryPath)
	return execWithSignals(bunBin, args, root, absEnv)
}

func buildBunDevArgs(manifest Manifest, opts RunOptions, tsConfigPath, bunfigPath, entryPath string) []string {
	args := []string{
		"--hot",
		"--no-install",
		"--tsconfig-override=" + tsConfigPath,
		"--config=" + bunfigPath,
	}

	port := opts.Port
	if port <= 0 {
		port = manifest.Port
	}
	if port > 0 && !hasPortFlag(opts.Args) && !hasPortFlag(manifest.Flags) {
		args = append(args, "--port="+strconv.Itoa(port))
	}

	args = append(args, manifest.Flags...)
	if manifest.Mode == ModeBundle {
		bunFlags, rest := splitBundleArgs(opts.Args)
		args = append(args, bunFlags...)
		args = append(args, entryPath)
		args = append(args, rest...)
		return args
	}

	args = append(args, entryPath)
	args = append(args, opts.Args...)
	return args
}

func hasPortFlag(args []string) bool {
	for _, a := range args {
		if a == "--port" || strings.HasPrefix(a, "--port=") {
			return true
		}
	}
	return false
}

func splitBundleArgs(args []string) (bunFlags, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			bunFlags = append(bunFlags, a)
			if a == "--port" && i+1 < len(args) {
				i++
				bunFlags = append(bunFlags, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return bunFlags, rest
}

func execWithSignals(bunBin string, args []string, workDir, absEnv string) error {
	cmd := exec.Command(bunBin, args...)
	cmd.Dir = workDir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = buildChildEnv(os.Environ(), filepath.Join(absEnv, "node_modules"))

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed starting bun dev server: %w", err)
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	for {
		select {
		case sig := <-sigCh:
			if cmd.Process != nil {
				_ = cmd.Process.Signal(sig)
			}
		case err := <-done:
			return err
		}
	}
}

func buildChildEnv(baseEnv []string, nodeModulesDir string) []string {
	info, err := os.Stat(nodeModulesDir)
	if err != nil || !info.IsDir() {
		return baseEnv
	}

	env := make([]string, 0, len(baseEnv)+1)
	replaced := false
	for _, kv := range baseEnv {
		if strings.HasPrefix(kv, "NODE_PATH=") {
			existing := strings.TrimPrefix(kv, "NODE_PATH=")
			if existing != "" {
				env = append(env, "NODE_PATH="+nodeModulesDir+string(os.PathListSeparator)+existing)
			} else {
				env = append(env, "NODE_PATH="+nodeModulesDir)
			}
			replaced = true
			continue
		}
		env = append(env, kv)
	}
	if !replaced {
		env = append(env, "NODE_PATH="+nodeModulesDir)
	}
	return env
}

func writeRuntimeConfigs(tmpDir, absEnv string, exactPaths map[string]string) (tsConfigPath, bunfigPath string, err error) {
	tsConfigPath = filepath.Join(tmpDir, "tsconfig.json")
	pathsMap := make(map[string][]string, len(exactPaths))
	for k, v := range exactPaths {
		pathsMap[k] = []string{filepath.ToSlash(v)}
	}
	tsCfg := map[string]any{
		"compilerOptions": map[string]any{
			"target":                     "ESNext",
			"module":                     "ESNext",
			"moduleResolution":           "Bundler",
			"lib":                        []string{"ESNext", "DOM", "DOM.Iterable"},
			"jsx":                        "react-jsx",
			"noEmit":                     true,
			"strict":                     true,
			"noImplicitAny":              false,
			"esModuleInterop":            true,
			"allowImportingTsExtensions": true,
			"resolveJsonModule":          true,
			"skipLibCheck":               true,
			"isolatedModules":            true,
			"paths":                      pathsMap,
		},
	}
	if err := writeJSON(tsConfigPath, tsCfg); err != nil {
		return "", "", err
	}

	pluginPath := filepath.Join(tmpDir, "resolver_plugin.ts")
	if err := writeResolverPlugin(pluginPath, absEnv, exactPaths); err != nil {
		return "", "", err
	}

	bunfigPath = filepath.Join(tmpDir, "bunfig.toml")
	quotedPlugin, err := json.Marshal(filepath.ToSlash(pluginPath))
	if err != nil {
		return "", "", err
	}
	bunfig := fmt.Sprintf("[serve.static]\nplugins = [%s]\n", string(quotedPlugin))
	if err := os.WriteFile(bunfigPath, []byte(bunfig), 0644); err != nil {
		return "", "", err
	}

	return tsConfigPath, bunfigPath, nil
}

func writeResolverPlugin(pluginPath, absEnv string, exactPaths map[string]string) error {
	normalized := make(map[string]string, len(exactPaths))
	for k, v := range exactPaths {
		normalized[k] = filepath.ToSlash(v)
	}
	pathsJSON, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return err
	}
	envJSON, err := json.Marshal(filepath.ToSlash(absEnv))
	if err != nil {
		return err
	}
	nmJSON, err := json.Marshal(filepath.ToSlash(filepath.Join(absEnv, "node_modules")) + "/")
	if err != nil {
		return err
	}

	source := fmt.Sprintf(`const exactPaths: Record<string, string> = %s;
const devEnvDir = %s;
const devNodeModulesPrefix = %s;

export default {
  name: "please-ts-dev-resolver",
  setup(build: any) {
    build.onResolve({ filter: /^[^./]/ }, (args: any) => {
      if (exactPaths[args.path]) {
        return { path: exactPaths[args.path] };
      }
      if (args.path.startsWith("bun:") || args.path.startsWith("node:")) {
        return undefined;
      }
      if (args.importer && args.importer.replaceAll("\\", "/").startsWith(devNodeModulesPrefix)) {
        return undefined;
      }
      try {
        return { path: Bun.resolveSync(args.path, devEnvDir) };
      } catch {
        return undefined;
      }
    });
  },
};
`, string(pathsJSON), string(envJSON), string(nmJSON))
	return os.WriteFile(pluginPath, []byte(source), 0644)
}

func resolveEntryPath(manifest Manifest, root, absEnv, tmpDir string) (string, error) {
	mainPath := resolveLiveOrFallback(root, absEnv, manifest.Main, manifest.MainFallback)
	if manifest.Mode == ModeBinary {
		return mainPath, nil
	}
	if manifest.HTML != "" {
		return resolveLiveOrFallback(root, absEnv, manifest.HTML, manifest.HTMLFallback), nil
	}

	relMain, err := filepath.Rel(tmpDir, mainPath)
	if err != nil {
		relMain = mainPath
	}
	srcAttr, err := json.Marshal(filepath.ToSlash(relMain))
	if err != nil {
		return "", err
	}
	htmlPath := filepath.Join(tmpDir, "index.html")
	html := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Please TS Dev Server</title>
</head>
<body>
  <div id="root"></div>
  <script type="module" src=%s></script>
</body>
</html>
`, string(srcAttr))
	if err := os.WriteFile(htmlPath, []byte(html), 0644); err != nil {
		return "", err
	}
	return htmlPath, nil
}

func resolveExactImportPaths(imports map[string]ImportEntry, root, absEnv string) map[string]string {
	resolved := make(map[string]string, len(imports))
	for spec, entry := range imports {
		if target := resolveLiveOrFallback(root, absEnv, entry.Workspace, entry.Fallback); target != "" {
			resolved[spec] = target
		}
	}
	return resolved
}

func resolveLiveOrFallback(root, absEnv, workspaceRel, fallbackRel string) string {
	if workspaceRel != "" {
		candidate := filepath.Join(root, filepath.FromSlash(workspaceRel))
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if fallbackRel != "" {
		candidate := filepath.Join(absEnv, filepath.FromSlash(fallbackRel))
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if workspaceRel != "" {
		return filepath.Join(root, filepath.FromSlash(workspaceRel))
	}
	return ""
}

func resolveWorkspaceRoot(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, ".plzconfig")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd, nil
		}
		dir = parent
	}
}

func readManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("failed reading dev manifest %s: %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("failed parsing dev manifest %s: %w", path, err)
	}
	return m, nil
}
