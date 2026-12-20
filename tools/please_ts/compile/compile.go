package compile

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"tools/please_ts/bunenv"
	"tools/please_ts/importmap"
)

// Options holds configuration for TypeScript library compilation.
type Options struct {
	Tsc        string
	Out        string
	Srcs       []string
	Deps       []string
	ModuleName string
	Flags      []string
	VitestDir  string
	// EmbedDeps copies the modules the build sandbox holds (the target's transitive dependencies)
	// into the output, at their build-output paths, so a consumer that only stages this output
	// still finds them.
	EmbedDeps bool
}

// Run executes tsc type-checking and packages the library output.
func Run(opts Options) error {
	if len(opts.Srcs) == 0 {
		return fmt.Errorf("no source files provided for compilation")
	}

	tscBin := opts.Tsc
	if tscBin == "" {
		tscBin = "tsc"
	}

	extraNM := ""
	if opts.VitestDir != "" {
		cand := filepath.Join(opts.VitestDir, "node_modules")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			extraNM = cand
		}
	}

	// 1. Materialize isolated node_modules + ephemeral tsconfig.json
	env, err := bunenv.Prepare(bunenv.Options{
		WorkDir:       ".",
		TypesDir:      bunenv.ToolchainTypesDir(tscBin),
		ExtraNodeMods: extraNM,
		ModuleName:    opts.ModuleName,
		Srcs:          opts.Srcs,
		Deps:          opts.Deps,
		Files:         opts.Srcs,
	})
	if err != nil {
		return fmt.Errorf("failed preparing TypeScript environment: %w", err)
	}
	im := env.ImportMap

	// 2. Run `tsc -p .tsconfig.please.json --noEmit`
	args := []string{"-p", env.TsConfigPath, "--noEmit"}
	args = append(args, opts.Flags...)

	cmd := exec.Command(tscBin, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	checkErr := cmd.Run()
	env.Cleanup()
	if checkErr != nil {
		return fmt.Errorf("tsc failed: %w", checkErr)
	}

	// 3. Emit output (after env.Cleanup so temporary node_modules is never embedded)
	if opts.Out != "" {
		if err := emitOutput(opts, im); err != nil {
			return fmt.Errorf("failed creating output: %w", err)
		}
	}

	return nil
}

func emitOutput(opts Options, im *importmap.ImportMap) error {
	outDir := opts.Out
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}

	var files []string
	// Copy source files into outDir preserving structure
	for _, src := range opts.Srcs {
		destPath := filepath.Join(outDir, filepath.Base(src))
		if err := copyFile(src, destPath); err != nil {
			return fmt.Errorf("failed copying source %s to %s: %w", src, destPath, err)
		}
		files = append(files, filepath.Base(src))
	}

	// Determine entry point
	entryFile := ""
	if len(opts.Srcs) > 0 {
		cleanName := filepath.Base(opts.ModuleName)
		if strings.HasPrefix(cleanName, "@") {
			cleanName = strings.TrimPrefix(cleanName, "@")
		}
		for _, s := range opts.Srcs {
			b := filepath.Base(s)
			if b == cleanName+".ts" || b == cleanName+".tsx" || b == "index.ts" || b == "mod.ts" {
				entryFile = b
				break
			}
		}
		if entryFile == "" {
			entryFile = filepath.Base(opts.Srcs[0])
		}
	}

	// Write ts_metadata.json
	var imports map[string]string
	if im != nil {
		imports = im.Imports
	}
	sourcePath := ""
	if len(opts.Srcs) > 0 {
		sourcePath = filepath.ToSlash(filepath.Dir(opts.Srcs[0]))
	}
	meta := importmap.ModuleMetadata{
		Name:       opts.ModuleName,
		Entry:      entryFile,
		Imports:    imports,
		Files:      files,
		SourcePath: sourcePath,
	}

	metaData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(outDir, "ts_metadata.json"), metaData, 0644); err != nil {
		return err
	}
	if opts.EmbedDeps {
		return embedDependencies(".", outDir)
	}
	return nil
}

// embedDependencies copies every module found under root (outside outDir) into outDir, keeping
// its path relative to root. The metadata of a library names its dependencies by those
// build-output paths, and the importmap loader resolves a path that does not exist in the working
// directory against the directories above the library, so the dependencies only have to be
// somewhere in the output.
//
// Each module is copied once. The output of a library already embeds its own dependencies, but
// they are also in root as modules of their own, so a library is copied shallowly (its own files
// and metadata) and a module nested inside another one is skipped; copying whole outputs would
// repeat every module once per path that reaches it, doubling the size at each level of the graph.
// An npm module is copied whole: its .deps directory holds the packages it needs.
func embedDependencies(root, outDir string) error {
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}

	var moduleDirs []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		abs, absErr := filepath.Abs(path)
		if absErr != nil {
			return nil
		}
		if d.IsDir() && (abs == absOut || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && (d.Name() == "ts_metadata.json" || d.Name() == "ts_module.json" || d.Name() == "ts_npm.json") {
			moduleDirs = append(moduleDirs, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		return err
	}

	sort.Strings(moduleDirs)
	var outermost []string
	for _, dir := range moduleDirs {
		if n := len(outermost); n > 0 && strings.HasPrefix(dir+string(filepath.Separator), outermost[n-1]+string(filepath.Separator)) {
			continue
		}
		outermost = append(outermost, dir)
	}

	for _, dir := range outermost {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			return err
		}
		dst := filepath.Join(outDir, rel)
		if _, err := os.Stat(filepath.Join(dir, "ts_metadata.json")); err == nil {
			err = copyLibraryFiles(dir, dst)
		} else {
			err = copyTree(dir, dst)
		}
		if err != nil {
			return fmt.Errorf("failed embedding dependency %s: %w", dir, err)
		}
	}
	return nil
}

// copyLibraryFiles copies the metadata and the own files (the "files" of the metadata) of the
// library output in src, leaving out the dependencies embedded in it.
func copyLibraryFiles(src, dst string) error {
	data, err := os.ReadFile(filepath.Join(src, "ts_metadata.json"))
	if err != nil {
		return err
	}
	var meta importmap.ModuleMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return err
	}
	for _, name := range append([]string{"ts_metadata.json"}, meta.Files...) {
		if err := linkOrCopy(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		// An npm module links node_modules to the directory holding its own dependencies; the
		// link is relative, so recreating it keeps it valid in the copy.
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		return linkOrCopy(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

// ExpandCommaSeparated splits comma- or space-separated strings.
func ExpandCommaSeparated(items []string) []string {
	var result []string
	for _, item := range items {
		for _, part := range strings.Fields(strings.ReplaceAll(item, ",", " ")) {
			part = strings.TrimSpace(part)
			if part != "" {
				result = append(result, part)
			}
		}
	}
	return result
}

// linkOrCopy makes dst a hard link of src, so a dependency embedded in many outputs is stored once,
// and falls back to a copy when the two are on different file systems or links are not allowed.
// The outputs of a build are read-only, so a shared file cannot be changed through either name.
func linkOrCopy(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	return copyFile(src, dst)
}
