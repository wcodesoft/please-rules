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
	Files          []string          // when non-empty, written to tsconfig.json "files" (used by tsc)
	ExtraPaths     map[string]string // explicit module specifier -> path overrides merged into tsconfig paths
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
	workDir, absWork, absNM, absTsConfig, err := resolveEnvPaths(opts)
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

	if err := env.prepareNodeModules(opts, absWork); err != nil {
		env.Cleanup()
		return nil, err
	}

	paths := buildTsConfigPaths(im, absWork, filepath.Dir(absTsConfig), env.NpmPackages, opts.ExtraPaths)
	if err := writeTsConfig(absTsConfig, paths, opts.Files, opts.TypesDir != "", workDir); err != nil {
		env.Cleanup()
		return nil, fmt.Errorf("failed writing tsconfig: %w", err)
	}
	env.cleanupPaths = append(env.cleanupPaths, absTsConfig)

	return env, nil
}

func resolveEnvPaths(opts Options) (workDir, absWork, absNM, absTsConfig string, err error) {
	workDir = opts.WorkDir
	if workDir == "" {
		workDir = "."
	}
	absWork, err = filepath.Abs(workDir)
	if err != nil {
		return "", "", "", "", err
	}
	nmDir := opts.NodeModulesDir
	if nmDir == "" {
		nmDir = filepath.Join(absWork, "node_modules")
	}
	absNM, err = filepath.Abs(nmDir)
	if err != nil {
		return "", "", "", "", err
	}
	tsConfig := opts.TsConfigPath
	if tsConfig == "" {
		tsConfig = filepath.Join(absWork, ".tsconfig.please.json")
	}
	absTsConfig, err = filepath.Abs(tsConfig)
	if err != nil {
		return "", "", "", "", err
	}
	return workDir, absWork, absNM, absTsConfig, nil
}

func (e *Env) prepareNodeModules(opts Options, absWork string) error {
	libDirs := discoverLibDirs(absWork)
	instances, roots, err := discoverPackages(absWork, libDirs)
	if err != nil {
		return err
	}
	if len(instances) == 0 && opts.TypesDir == "" && opts.ExtraNodeMods == "" {
		return nil
	}

	nmExisted := pathExists(e.NodeModulesDir)
	if err := os.MkdirAll(e.NodeModulesDir, 0755); err != nil {
		return fmt.Errorf("failed creating node_modules: %w", err)
	}
	createdNM := !nmExisted
	if createdNM {
		e.cleanupPaths = append(e.cleanupPaths, e.NodeModulesDir)
	}

	if err := e.linkExternalDirs(opts, createdNM); err != nil {
		return err
	}
	if len(instances) == 0 {
		return nil
	}
	return e.stageStoreAndRoots(instances, roots, createdNM)
}

func (e *Env) linkExternalDirs(opts Options, createdNM bool) error {
	for _, src := range []struct {
		dir   string
		label string
	}{
		{opts.ExtraNodeMods, "extra node_modules"},
		{opts.TypesDir, "toolchain types"},
	} {
		if src.dir == "" {
			continue
		}
		added, err := linkTopLevelPackages(src.dir, e.NodeModulesDir, false)
		if err != nil {
			return fmt.Errorf("failed linking %s: %w", src.label, err)
		}
		if !createdNM {
			e.cleanupPaths = append(e.cleanupPaths, added...)
		}
	}
	return nil
}

func (e *Env) stageStoreAndRoots(instances map[string]*pkgInstance, roots []rootLink, createdNM bool) error {
	storeRoot := filepath.Join(e.NodeModulesDir, ".please")
	if err := materializeStore(storeRoot, instances); err != nil {
		return fmt.Errorf("failed materializing npm store: %w", err)
	}
	if !createdNM {
		e.cleanupPaths = append(e.cleanupPaths, storeRoot)
	}

	byName := indexByName(instances)
	for _, r := range roots {
		inst := pickInstance(byName[r.pkgName], r.version)
		if inst == nil {
			continue
		}
		if err := e.linkRootInstance(r, inst, createdNM); err != nil {
			return err
		}
	}
	return nil
}

func (e *Env) linkRootInstance(r rootLink, inst *pkgInstance, createdNM bool) error {
	if r.enclosingLib != "" {
		libNM := filepath.Join(r.enclosingLib, "node_modules")
		if err := linkPackage(libNM, inst.name, inst.storePath, true); err == nil {
			e.cleanupPaths = append(e.cleanupPaths, libNM)
			e.NpmPackages[inst.name] = inst.version
			return nil
		}
	}
	if err := linkPackage(e.NodeModulesDir, inst.name, inst.storePath, true); err != nil {
		return fmt.Errorf("failed linking %s: %w", inst.name, err)
	}
	if !createdNM {
		e.cleanupPaths = append(e.cleanupPaths, filepath.Join(e.NodeModulesDir, filepath.FromSlash(inst.name)))
	}
	e.NpmPackages[inst.name] = inst.version
	return nil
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

func isIgnoredWalkDir(d os.DirEntry) bool {
	if !d.IsDir() {
		return false
	}
	name := d.Name()
	return name == "node_modules" || name == ".git"
}

func discoverLibDirs(root string) map[string]bool {
	libs := map[string]bool{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if isIgnoredWalkDir(d) {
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
	cur := filepath.Dir(dir)
	for {
		if libDirs[cur] {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

type pkgCollector struct {
	instances map[string]*pkgInstance
	roots     []rootLink
	seenRoots map[string]bool
	libDirs   map[string]bool
}

func newPkgCollector(libDirs map[string]bool) *pkgCollector {
	return &pkgCollector{
		instances: map[string]*pkgInstance{},
		seenRoots: map[string]bool{},
		libDirs:   libDirs,
	}
}

func (c *pkgCollector) addRoot(name, version, enclosing string) {
	key := enclosing + "\x00" + name + "@" + version
	if c.seenRoots[key] {
		return
	}
	c.seenRoots[key] = true
	c.roots = append(c.roots, rootLink{pkgName: name, version: version, enclosingLib: enclosing})
}

func (c *pkgCollector) addInstance(name, version, srcDir string) error {
	if name == "" {
		return nil
	}
	if version == "" {
		version = "0.0.0"
	}
	key := name + "@" + version
	if _, exists := c.instances[key]; exists {
		return nil
	}
	deps, peers, opts := readPkgDeps(srcDir)
	c.instances[key] = &pkgInstance{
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

func discoverPackages(absWork string, libDirs map[string]bool) (map[string]*pkgInstance, []rootLink, error) {
	c := newPkgCollector(libDirs)
	if err := c.collectNpmSlices(absWork); err != nil {
		return nil, nil, err
	}
	c.collectLegacyModules(absWork)
	sortRootLinks(c.roots)
	return c.instances, c.roots, nil
}

func (c *pkgCollector) collectNpmSlices(absWork string) error {
	for _, sliceDir := range npmcache.Discover(absWork) {
		slice, err := npmcache.Read(sliceDir)
		if err != nil {
			continue
		}
		c.addRoot(slice.Name, slice.Version, enclosingLibDir(sliceDir, c.libDirs))
		regDir := filepath.Join(sliceDir, "npm", "registry.npmjs.org")
		if err := collectRegistryPackages(regDir, c.addInstance); err != nil {
			return err
		}
	}
	return nil
}

func (c *pkgCollector) collectLegacyModules(absWork string) {
	_ = filepath.WalkDir(absWork, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if isIgnoredWalkDir(d) {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "ts_module.json" {
			c.registerLegacyModule(path)
		}
		return nil
	})
}

func (c *pkgCollector) registerLegacyModule(metaPath string) {
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return
	}
	var meta importmap.ModuleMetadata
	if json.Unmarshal(data, &meta) != nil || meta.Name == "" {
		return
	}
	modDir := filepath.Dir(metaPath)
	ver := resolveModuleVersion(meta.Version, modDir)
	_ = c.addInstance(meta.Name, ver, modDir)
	c.addRoot(meta.Name, ver, enclosingLibDir(modDir, c.libDirs))

	depsDir := filepath.Join(modDir, ".deps")
	if info, err := os.Stat(depsDir); err == nil && info.IsDir() {
		collectNodeModulesDir(depsDir, c.addInstance)
	}
}

func resolveModuleVersion(metaVer, modDir string) string {
	if metaVer != "" {
		return metaVer
	}
	if ver := readPkgVersion(modDir); ver != "" {
		return ver
	}
	return "0.0.0"
}

func sortRootLinks(roots []rootLink) {
	sort.Slice(roots, func(i, j int) bool {
		if roots[i].enclosingLib != roots[j].enclosingLib {
			return roots[i].enclosingLib < roots[j].enclosingLib
		}
		if roots[i].pkgName != roots[j].pkgName {
			return roots[i].pkgName < roots[j].pkgName
		}
		return roots[i].version < roots[j].version
	})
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
		entryPath := filepath.Join(regDir, e.Name())
		if strings.HasPrefix(e.Name(), "@") {
			if err := collectScopedRegistryPackages(e.Name(), entryPath, add); err != nil {
				return err
			}
			continue
		}
		if err := collectPkgVersions(e.Name(), entryPath, add); err != nil {
			return err
		}
	}
	return nil
}

func collectScopedRegistryPackages(scope, scopeDir string, add func(name, version, srcDir string) error) error {
	pkgs, err := os.ReadDir(scopeDir)
	if err != nil {
		return nil
	}
	for _, p := range pkgs {
		if !p.IsDir() {
			continue
		}
		if err := collectPkgVersions(scope+"/"+p.Name(), filepath.Join(scopeDir, p.Name()), add); err != nil {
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
		entryPath := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), "@") {
			collectScopedNodeModules(e.Name(), entryPath, add)
			continue
		}
		_ = add(e.Name(), readPkgVersion(entryPath), entryPath)
	}
}

func collectScopedNodeModules(scope, scopeDir string, add func(name, version, srcDir string) error) {
	subEntries, err := os.ReadDir(scopeDir)
	if err != nil {
		return
	}
	for _, sub := range subEntries {
		if !sub.IsDir() {
			continue
		}
		pkgDir := filepath.Join(scopeDir, sub.Name())
		_ = add(scope+"/"+sub.Name(), readPkgVersion(pkgDir), pkgDir)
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

	keys := sortedKeys(instances)
	for _, k := range keys {
		inst := instances[k]
		pkgNM := filepath.Join(storeRoot, inst.storeKey, "node_modules")
		inst.storePath = filepath.Join(pkgNM, filepath.FromSlash(inst.name))
		if err := hardlinkTree(inst.srcDir, inst.storePath); err != nil {
			return fmt.Errorf("staging %s@%s: %w", inst.name, inst.version, err)
		}
	}

	byName := indexByName(instances)
	for _, k := range keys {
		inst := instances[k]
		pkgNM := filepath.Join(storeRoot, inst.storeKey, "node_modules")
		if err := wirePackageDeps(inst, pkgNM, byName); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func wirePackageDeps(inst *pkgInstance, pkgNM string, byName map[string][]*pkgInstance) error {
	for _, depMap := range []map[string]string{inst.deps, inst.optDeps, inst.peerDeps} {
		if err := wireDepMap(inst.name, depMap, pkgNM, byName); err != nil {
			return err
		}
	}
	return nil
}

func wireDepMap(selfName string, depMap map[string]string, pkgNM string, byName map[string][]*pkgInstance) error {
	for _, depName := range sortedKeys(depMap) {
		if depName == selfName {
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
	if len(candidates) <= 1 {
		if len(candidates) == 1 {
			return candidates[0]
		}
		return nil
	}
	parsedRange, rerr := semver.ParseRange(rng)
	if rerr != nil {
		return candidates[len(candidates)-1]
	}
	var best *pkgInstance
	var bestVer semver.Version
	for _, c := range candidates {
		v, err := semver.Parse(c.version)
		if err != nil || !parsedRange.Satisfies(v) {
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
			subAdded, err := linkScopedTopLevelPackages(srcNM, dstNM, name, overwrite)
			added = append(added, subAdded...)
			if err != nil {
				return added, err
			}
			continue
		}
		dest, linked, err := linkTopLevelEntry(dstNM, name, filepath.Join(srcNM, name), overwrite)
		if err != nil {
			return added, err
		}
		if linked {
			added = append(added, dest)
		}
	}
	return added, nil
}

func linkScopedTopLevelPackages(srcNM, dstNM, scope string, overwrite bool) ([]string, error) {
	scopeSrc := filepath.Join(srcNM, scope)
	subEntries, err := os.ReadDir(scopeSrc)
	if err != nil {
		return nil, nil
	}
	var added []string
	for _, sub := range subEntries {
		pkgName := scope + "/" + sub.Name()
		dest, linked, err := linkTopLevelEntry(dstNM, pkgName, filepath.Join(scopeSrc, sub.Name()), overwrite)
		if err != nil {
			return added, err
		}
		if linked {
			added = append(added, dest)
		}
	}
	return added, nil
}

func linkTopLevelEntry(dstNM, pkgName, target string, overwrite bool) (string, bool, error) {
	dest := filepath.Join(dstNM, filepath.FromSlash(pkgName))
	if _, err := os.Lstat(dest); err == nil && !overwrite {
		return "", false, nil
	}
	if err := linkPackage(dstNM, pkgName, target, overwrite); err != nil {
		return "", false, err
	}
	return dest, true, nil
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
		if skip, skipErr := shouldSkipTreeEntry(rel, d); skip {
			return skipErr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		return linkOrCopyFile(path, target)
	})
}

func shouldSkipTreeEntry(rel string, d os.DirEntry) (bool, error) {
	if rel == "." {
		return false, nil
	}
	base := d.Name()
	if base == ".deps" || base == "node_modules" {
		if d.IsDir() {
			return true, filepath.SkipDir
		}
		return true, nil
	}
	if !d.IsDir() && (base == "ts_module.json" || base == "ts_npm.json") {
		return true, nil
	}
	return false, nil
}

func linkOrCopyFile(srcPath, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	if _, err := os.Lstat(target); err == nil {
		return nil
	}
	realSrc, err := filepath.EvalSymlinks(srcPath)
	if err != nil {
		realSrc = srcPath
	}
	if err := os.Link(realSrc, target); err == nil {
		return nil
	}
	return copyFile(realSrc, target)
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

func buildTsConfigPaths(im *importmap.ImportMap, absWork, configDir string, npmPkgs, extraPaths map[string]string) map[string][]string {
	paths := map[string][]string{}
	if im != nil {
		for k, target := range im.Imports {
			if !shouldMapPathKey(k, target, npmPkgs) {
				continue
			}
			paths[k] = []string{toConfigRelPath(target, absWork, configDir)}
		}
	}
	for k, target := range extraPaths {
		paths[k] = []string{toConfigRelPath(target, absWork, configDir)}
	}
	return paths
}

func isRelativeOrPrefixKey(k string) bool {
	if k == "" || strings.HasSuffix(k, "/") {
		return true
	}
	return strings.HasPrefix(k, "./") || strings.HasPrefix(k, "../") || strings.HasPrefix(k, "/")
}

func shouldMapPathKey(k, target string, npmPkgs map[string]string) bool {
	if isRelativeOrPrefixKey(k) || strings.HasPrefix(target, "npm:") {
		return false
	}
	if !strings.Contains(k, "/") && isSourceFilename(k) {
		return false
	}
	if isNpmPackageKey(k, npmPkgs) {
		return false
	}
	return k != "vitest" && !strings.HasPrefix(k, "vitest/")
}

func toConfigRelPath(target, absWork, configDir string) string {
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
		return "./" + rel
	}
	return rel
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
			relFiles = append(relFiles, toConfigRelPath(f, absWork, configDir))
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
