// Package bunenv materializes an isolated, offline node_modules tree and an ephemeral
// tsconfig.json for Bun and tsc from Please's staged ts_library, ts_module, and ts_npm_module
// outputs.
package bunenv

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tools/please_ts/importmap"
	"tools/please_ts/npmcache"
	"tools/please_ts/semver"
)

// Options controls how bunenv prepares the sandbox for Bun and tsc.
type Options struct {
	WorkDir        string
	NodeModulesDir string
	TsConfigPath   string
	TypesDir       string
	ExtraNodeMods  string
	ModuleName     string
	Srcs           []string
	Deps           []string
	Files          []string // when non-empty, written to tsconfig.json "files" (used by tsc)
}

// Env holds the prepared paths and a cleanup callback.
type Env struct {
	ImportMap      *importmap.ImportMap
	TsConfigPath   string
	NodeModulesDir string
	NpmPackages    map[string]string // package name -> version materialized at top-level
	cleanupPaths   []string
}

// Cleanup removes ephemeral files and directories created by Prepare.
func (e *Env) Cleanup() {
	if e == nil {
		return
	}
	for i := len(e.cleanupPaths) - 1; i >= 0; i-- {
		_ = os.RemoveAll(e.cleanupPaths[i])
	}
}

type pkgInstance struct {
	name      string
	version   string
	srcDir    string
	deps      map[string]string
	peerDeps  map[string]string
	optDeps   map[string]string
	storeKey  string
	storePath string // <nodeModulesDir>/.please/<storeKey>/node_modules/<name>
}

type rootLink struct {
	pkgName      string
	version      string
	enclosingLib string // empty for direct deps; non-empty for deps embedded inside a ts_library
}

// Prepare synthesizes the import map, materializes an isolated node_modules directory from staged
// ts_npm_module and ts_module targets, and writes a tsconfig.json with exact module path mappings.
func Prepare(opts Options) (*Env, error) {
	workDir := opts.WorkDir
	if workDir == "" {
		workDir = "."
	}
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return nil, err
	}

	nodeModulesDir := opts.NodeModulesDir
	if nodeModulesDir == "" {
		nodeModulesDir = filepath.Join(absWork, "node_modules")
	}
	absNM, err := filepath.Abs(nodeModulesDir)
	if err != nil {
		return nil, err
	}

	tsConfigPath := opts.TsConfigPath
	if tsConfigPath == "" {
		tsConfigPath = filepath.Join(absWork, ".tsconfig.please.json")
	}
	absTsConfig, err := filepath.Abs(tsConfigPath)
	if err != nil {
		return nil, err
	}

	im, err := importmap.Synthesize(opts.ModuleName, opts.Srcs, opts.Deps, workDir)
	if err != nil {
		return nil, fmt.Errorf("failed synthesizing import map: %w", err)
	}

	env := &Env{
		ImportMap:      im,
		TsConfigPath:   absTsConfig,
		NodeModulesDir: absNM,
		NpmPackages:    map[string]string{},
	}

	// Discover enclosing ts_library directories (any directory containing ts_metadata.json)
	// so we can distinguish direct third-party deps from those embedded inside a library output.
	libDirs := discoverLibDirs(absWork)

	// Collect all third-party packages from staged ts_npm_module slices and legacy ts_module dirs.
	instances, roots, err := discoverPackages(absWork, libDirs)
	if err != nil {
		env.Cleanup()
		return nil, err
	}

	nmExisted := pathExists(absNM)
	createdNM := false
	needNM := len(instances) > 0 || opts.TypesDir != "" || opts.ExtraNodeMods != ""

	if needNM {
		if err := os.MkdirAll(absNM, 0755); err != nil {
			env.Cleanup()
			return nil, fmt.Errorf("failed creating node_modules: %w", err)
		}
		if !nmExisted {
			env.cleanupPaths = append(env.cleanupPaths, absNM)
			createdNM = true
		}

		// Link extra prebuilt node_modules (e.g. vitest_toolchain) first so target deps take precedence.
		if opts.ExtraNodeMods != "" {
			added, err := linkTopLevelPackages(opts.ExtraNodeMods, absNM, false)
			if err != nil {
				env.Cleanup()
				return nil, fmt.Errorf("failed linking extra node_modules: %w", err)
			}
			if !createdNM {
				env.cleanupPaths = append(env.cleanupPaths, added...)
			}
		}

		// Link toolchain types (@types/bun, bun-types, @types/node, undici-types) when provided.
		if opts.TypesDir != "" {
			added, err := linkTopLevelPackages(opts.TypesDir, absNM, false)
			if err != nil {
				env.Cleanup()
				return nil, fmt.Errorf("failed linking toolchain types: %w", err)
			}
			if !createdNM {
				env.cleanupPaths = append(env.cleanupPaths, added...)
			}
		}

		// Materialize pnpm-style isolated store under node_modules/.please/
		if len(instances) > 0 {
			storeRoot := filepath.Join(absNM, ".please")
			if err := materializeStore(storeRoot, instances); err != nil {
				env.Cleanup()
				return nil, fmt.Errorf("failed materializing npm store: %w", err)
			}
			if !createdNM {
				env.cleanupPaths = append(env.cleanupPaths, storeRoot)
			}

			byName := indexByName(instances)
			for _, r := range roots {
				inst := pickInstance(byName[r.pkgName], r.version)
				if inst == nil {
					continue
				}
				if r.enclosingLib != "" {
					// Try isolating inside the enclosing library's node_modules first; fall back to
					// top-level node_modules if the library output dir is read-only.
					libNM := filepath.Join(r.enclosingLib, "node_modules")
					if err := linkPackage(libNM, inst.name, inst.storePath, true); err == nil {
						env.cleanupPaths = append(env.cleanupPaths, libNM)
						env.NpmPackages[inst.name] = inst.version
						continue
					}
				}
				if err := linkPackage(absNM, inst.name, inst.storePath, true); err != nil {
					env.Cleanup()
					return nil, fmt.Errorf("failed linking %s: %w", inst.name, err)
				}
				if !createdNM {
					env.cleanupPaths = append(env.cleanupPaths, filepath.Join(absNM, filepath.FromSlash(inst.name)))
				}
				env.NpmPackages[inst.name] = inst.version
			}
		}
	}

	// Build tsconfig.json path mappings for first-party modules.
	paths := buildTsConfigPaths(im, absWork, filepath.Dir(absTsConfig), env.NpmPackages)
	if err := writeTsConfig(absTsConfig, paths, opts.Files, opts.TypesDir != "", opts.WorkDir); err != nil {
		env.Cleanup()
		return nil, fmt.Errorf("failed writing tsconfig: %w", err)
	}
	env.cleanupPaths = append(env.cleanupPaths, absTsConfig)

	return env, nil
}

// ToolchainTypesDir derives the bundled types/node_modules directory from a ts_toolchain binary
// path (either <toolchain>/bin/bun or <toolchain>/tsc/lib/tsc). Returns "" if not present.
func ToolchainTypesDir(toolBin string) string {
	if toolBin == "" {
		return ""
	}
	abs, err := filepath.Abs(toolBin)
	if err != nil {
		return ""
	}
	// Check <dir>/../types/node_modules (for bin/bun) and <dir>/../../types/node_modules (for tsc/lib/tsc)
	dir := filepath.Dir(abs)
	for i := 0; i < 3; i++ {
		cand := filepath.Join(dir, "types", "node_modules")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func discoverLibDirs(root string) map[string]bool {
	libs := map[string]bool{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == ".deno_cache") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "ts_metadata.json" {
			libs[filepath.Dir(path)] = true
		}
		return nil
	})
	return libs
}

// enclosingLibDir returns the deepest ts_library directory that strictly contains dir, or "".
func enclosingLibDir(dir string, libDirs map[string]bool) string {
	best := ""
	cur := filepath.Dir(dir)
	for {
		if libDirs[cur] {
			best = cur
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return best
}

func discoverPackages(absWork string, libDirs map[string]bool) (map[string]*pkgInstance, []rootLink, error) {
	instances := map[string]*pkgInstance{}
	var roots []rootLink
	seenRoots := map[string]bool{}

	addRoot := func(name, version, enclosing string) {
		key := enclosing + "\x00" + name + "@" + version
		if seenRoots[key] {
			return
		}
		seenRoots[key] = true
		roots = append(roots, rootLink{pkgName: name, version: version, enclosingLib: enclosing})
	}

	addInstance := func(name, version, srcDir string) error {
		if name == "" {
			return nil
		}
		if version == "" {
			version = "0.0.0"
		}
		key := name + "@" + version
		if _, exists := instances[key]; exists {
			return nil
		}
		deps, peers, opts := readPkgDeps(srcDir)
		instances[key] = &pkgInstance{
			name:     name,
			version:  version,
			srcDir:   srcDir,
			deps:     deps,
			peerDeps: peers,
			optDeps:  opts,
			storeKey: strings.ReplaceAll(name, "/", "+") + "@" + version,
		}
		return nil
	}

	// 1. Discover ts_npm_module slices (directories with ts_npm.json).
	sliceDirs := npmcache.Discover(absWork)
	for _, sliceDir := range sliceDirs {
		slice, err := npmcache.Read(sliceDir)
		if err != nil {
			continue
		}
		enclosing := enclosingLibDir(sliceDir, libDirs)
		addRoot(slice.Name, slice.Version, enclosing)

		// Walk <sliceDir>/npm/registry.npmjs.org/<pkg>/<version>/ to pick up the root and all bundled transitive deps.
		regDir := filepath.Join(sliceDir, "npm", "registry.npmjs.org")
		if err := collectRegistryPackages(regDir, addInstance); err != nil {
			return nil, nil, err
		}
	}

	// 2. Discover legacy ts_module directories (directories with ts_module.json).
	_ = filepath.WalkDir(absWork, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == ".deno_cache") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "ts_module.json" {
			modDir := filepath.Dir(path)
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			var meta importmap.ModuleMetadata
			if json.Unmarshal(data, &meta) != nil || meta.Name == "" {
				return nil
			}
			ver := meta.Version
			if ver == "" {
				ver = readPkgVersion(modDir)
			}
			if ver == "" {
				ver = "0.0.0"
			}
			_ = addInstance(meta.Name, ver, modDir)
			enclosing := enclosingLibDir(modDir, libDirs)
			addRoot(meta.Name, ver, enclosing)

			// Also discover any unpacked transitive deps under <modDir>/.deps/
			depsDir := filepath.Join(modDir, ".deps")
			if info, serr := os.Stat(depsDir); serr == nil && info.IsDir() {
				collectNodeModulesDir(depsDir, addInstance)
			}
		}
		return nil
	})

	sort.Slice(roots, func(i, j int) bool {
		if roots[i].enclosingLib != roots[j].enclosingLib {
			// Direct roots (empty enclosingLib) come first.
			return roots[i].enclosingLib < roots[j].enclosingLib
		}
		if roots[i].pkgName != roots[j].pkgName {
			return roots[i].pkgName < roots[j].pkgName
		}
		return roots[i].version < roots[j].version
	})

	return instances, roots, nil
}

func collectRegistryPackages(regDir string, add func(name, version, srcDir string) error) error {
	entries, err := os.ReadDir(regDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), "@") {
			scope := e.Name()
			scopeDir := filepath.Join(regDir, scope)
			pkgs, err := os.ReadDir(scopeDir)
			if err != nil {
				continue
			}
			for _, p := range pkgs {
				if !p.IsDir() {
					continue
				}
				pkgName := scope + "/" + p.Name()
				if err := collectPkgVersions(pkgName, filepath.Join(scopeDir, p.Name()), add); err != nil {
					return err
				}
			}
			continue
		}
		if err := collectPkgVersions(e.Name(), filepath.Join(regDir, e.Name()), add); err != nil {
			return err
		}
	}
	return nil
}

func collectPkgVersions(pkgName, pkgDir string, add func(name, version, srcDir string) error) error {
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		verDir := filepath.Join(pkgDir, e.Name())
		if !pathExists(filepath.Join(verDir, "package.json")) {
			continue
		}
		if err := add(pkgName, e.Name(), verDir); err != nil {
			return err
		}
	}
	return nil
}

func collectNodeModulesDir(dir string, add func(name, version, srcDir string) error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if strings.HasPrefix(e.Name(), "@") {
			scope := e.Name()
			subEntries, err := os.ReadDir(filepath.Join(dir, scope))
			if err != nil {
				continue
			}
			for _, sub := range subEntries {
				if !sub.IsDir() {
					continue
				}
				pkgDir := filepath.Join(dir, scope, sub.Name())
				pkgName := scope + "/" + sub.Name()
				ver := readPkgVersion(pkgDir)
				_ = add(pkgName, ver, pkgDir)
			}
			continue
		}
		pkgDir := filepath.Join(dir, e.Name())
		ver := readPkgVersion(pkgDir)
		_ = add(e.Name(), ver, pkgDir)
	}
}

func readPkgVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var p struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &p) != nil {
		return ""
	}
	return p.Version
}

func readPkgDeps(dir string) (deps, peers, opts map[string]string) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, nil, nil
	}
	var p struct {
		Dependencies         map[string]string `json:"dependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if json.Unmarshal(data, &p) != nil {
		return nil, nil, nil
	}
	return p.Dependencies, p.PeerDependencies, p.OptionalDependencies
}

// materializeStore lays out each package under storeRoot/<storeKey>/node_modules/<pkgName> using
// hardlinks (with copy fallback) so Node/Bun/tsc realpath resolution stays inside the isolated
// store, and links each package's declared dependencies into its sibling node_modules directory.
func materializeStore(storeRoot string, instances map[string]*pkgInstance) error {
	if err := os.MkdirAll(storeRoot, 0755); err != nil {
		return err
	}

	keys := make([]string, 0, len(instances))
	for k := range instances {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// 1. Materialize package files via hardlinks (excluding .deps / node_modules metadata).
	for _, k := range keys {
		inst := instances[k]
		pkgNM := filepath.Join(storeRoot, inst.storeKey, "node_modules")
		inst.storePath = filepath.Join(pkgNM, filepath.FromSlash(inst.name))
		if err := hardlinkTree(inst.srcDir, inst.storePath); err != nil {
			return fmt.Errorf("staging %s@%s: %w", inst.name, inst.version, err)
		}
	}

	// 2. Wire dependencies, optionalDependencies, and peerDependencies into each package's sibling node_modules.
	byName := indexByName(instances)
	for _, k := range keys {
		inst := instances[k]
		pkgNM := filepath.Join(storeRoot, inst.storeKey, "node_modules")

		wire := func(depMap map[string]string) error {
			depNames := make([]string, 0, len(depMap))
			for d := range depMap {
				depNames = append(depNames, d)
			}
			sort.Strings(depNames)
			for _, depName := range depNames {
				if depName == inst.name {
					continue
				}
				depInst := resolveMatchingInstance(byName[depName], depMap[depName])
				if depInst == nil {
					continue
				}
				if err := linkPackage(pkgNM, depName, depInst.storePath, false); err != nil {
					return err
				}
			}
			return nil
		}

		if err := wire(inst.deps); err != nil {
			return err
		}
		if err := wire(inst.optDeps); err != nil {
			return err
		}
		if err := wire(inst.peerDeps); err != nil {
			return err
		}
	}

	return nil
}

func indexByName(instances map[string]*pkgInstance) map[string][]*pkgInstance {
	byName := map[string][]*pkgInstance{}
	for _, inst := range instances {
		byName[inst.name] = append(byName[inst.name], inst)
	}
	for name := range byName {
		sort.Slice(byName[name], func(i, j int) bool {
			return byName[name][i].version < byName[name][j].version
		})
	}
	return byName
}

func pickInstance(candidates []*pkgInstance, version string) *pkgInstance {
	if len(candidates) == 0 {
		return nil
	}
	for _, c := range candidates {
		if c.version == version {
			return c
		}
	}
	return candidates[len(candidates)-1]
}

func resolveMatchingInstance(candidates []*pkgInstance, rng string) *pkgInstance {
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	parsedRange, rerr := semver.ParseRange(rng)
	if rerr != nil {
		return candidates[len(candidates)-1]
	}
	var best *pkgInstance
	var bestVer semver.Version
	for _, c := range candidates {
		v, err := semver.Parse(c.version)
		if err != nil {
			continue
		}
		if !parsedRange.Satisfies(v) {
			continue
		}
		if best == nil || semver.Compare(bestVer, v) < 0 {
			best = c
			bestVer = v
		}
	}
	if best != nil {
		return best
	}
	return candidates[len(candidates)-1]
}

func linkPackage(nmDir, pkgName, target string, overwrite bool) error {
	dest := filepath.Join(nmDir, filepath.FromSlash(pkgName))
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		if !overwrite {
			return nil
		}
		_ = os.RemoveAll(dest)
	}
	rel, err := filepath.Rel(filepath.Dir(dest), target)
	if err != nil {
		rel = target
	}
	return os.Symlink(rel, dest)
}

func linkTopLevelPackages(srcNM, dstNM string, overwrite bool) ([]string, error) {
	entries, err := os.ReadDir(srcNM)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var added []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasPrefix(name, "@") {
			scopeSrc := filepath.Join(srcNM, name)
			subEntries, err := os.ReadDir(scopeSrc)
			if err != nil {
				continue
			}
			for _, sub := range subEntries {
				pkgName := name + "/" + sub.Name()
				target := filepath.Join(scopeSrc, sub.Name())
				dest := filepath.Join(dstNM, name, sub.Name())
				if _, lerr := os.Lstat(dest); lerr == nil && !overwrite {
					continue
				}
				if err := linkPackage(dstNM, pkgName, target, overwrite); err != nil {
					return added, err
				}
				added = append(added, dest)
			}
			continue
		}
		target := filepath.Join(srcNM, name)
		dest := filepath.Join(dstNM, name)
		if _, lerr := os.Lstat(dest); lerr == nil && !overwrite {
			continue
		}
		if err := linkPackage(dstNM, name, target, overwrite); err != nil {
			return added, err
		}
		added = append(added, dest)
	}
	return added, nil
}

func hardlinkTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel != "." {
			base := d.Name()
			if base == ".deps" || base == "node_modules" {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() && (base == "ts_module.json" || base == "ts_npm.json") {
				return nil
			}
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if _, err := os.Lstat(target); err == nil {
			return nil
		}
		// Resolve symlinks from Please's sandbox before hardlinking.
		realSrc, err := filepath.EvalSymlinks(path)
		if err != nil {
			realSrc = path
		}
		if err := os.Link(realSrc, target); err == nil {
			return nil
		}
		return copyFile(realSrc, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode()|0200)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func buildTsConfigPaths(im *importmap.ImportMap, absWork, configDir string, npmPkgs map[string]string) map[string][]string {
	paths := map[string][]string{}
	if im == nil {
		return paths
	}

	for k, target := range im.Imports {
		if k == "" || strings.HasSuffix(k, "/") {
			continue
		}
		if strings.HasPrefix(k, "./") || strings.HasPrefix(k, "../") || strings.HasPrefix(k, "/") {
			continue
		}
		if strings.HasPrefix(target, "npm:") {
			continue
		}
		// Skip bare filenames that importmap.MapModuleFiles registers alongside module names.
		if !strings.Contains(k, "/") && isSourceFilename(k) {
			continue
		}
		// Let materialized npm packages resolve through node_modules (exports maps, CJS, .d.ts).
		if isNpmPackageKey(k, npmPkgs) {
			continue
		}
		if k == "vitest" || strings.HasPrefix(k, "vitest/") {
			continue
		}

		targetAbs := target
		if !filepath.IsAbs(targetAbs) {
			targetAbs = filepath.Join(absWork, target)
		}
		targetAbs = filepath.Clean(targetAbs)

		rel, err := filepath.Rel(configDir, targetAbs)
		if err != nil {
			rel = targetAbs
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, ".") && !strings.HasPrefix(rel, "/") {
			rel = "./" + rel
		}
		paths[k] = []string{rel}
	}

	return paths
}

func isSourceFilename(k string) bool {
	ext := filepath.Ext(k)
	return ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".mjs" || ext == ".cjs" || ext == ".jsx"
}

func isNpmPackageKey(k string, npmPkgs map[string]string) bool {
	if _, ok := npmPkgs[k]; ok {
		return true
	}
	for pkg := range npmPkgs {
		if strings.HasPrefix(k, pkg+"/") {
			return true
		}
	}
	return false
}

func writeTsConfig(path string, paths map[string][]string, files []string, hasBunTypes bool, workDir string) error {
	compilerOpts := map[string]any{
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
		"paths":                      paths,
	}
	if hasBunTypes {
		compilerOpts["types"] = []string{"bun"}
	}

	cfg := map[string]any{
		"compilerOptions": compilerOpts,
	}
	if len(files) > 0 {
		configDir := filepath.Dir(path)
		absWork, _ := filepath.Abs(workDir)
		relFiles := make([]string, 0, len(files))
		for _, f := range files {
			absF := f
			if !filepath.IsAbs(absF) {
				absF = filepath.Join(absWork, f)
			}
			rel, err := filepath.Rel(configDir, absF)
			if err != nil {
				rel = f
			}
			rel = filepath.ToSlash(rel)
			if !strings.HasPrefix(rel, ".") && !strings.HasPrefix(rel, "/") {
				rel = "./" + rel
			}
			relFiles = append(relFiles, rel)
		}
		cfg["files"] = relFiles
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
