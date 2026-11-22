// Copyright 2026 PolitePixels Limited
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// This project stands against fascism, authoritarianism, and all forms of
// oppression. We built this to empower people, not to enable those who would
// strip others of their rights and dignity.

package corpus

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/constraint"
)

const (
	// wrapFormat wraps an error with the package's prefix.
	wrapFormat = "corpus: %w"
)

var (
	// errInvalidProject is returned when a project list entry is malformed or names a
	// directory without a go.mod.
	errInvalidProject = errors.New("corpus: invalid project")

	// errNoModule is returned when no go.mod is found at or above a directory.
	errNoModule = errors.New("corpus: no enclosing module")

	// testdataFiles maps the Go assembler's testdata files to their GOARCH, following
	// cmd/asm/internal/asm's endtoend tests.
	testdataFiles = map[string]string{
		"386.s": "386", "386enc.s": "386", "arm.s": "arm", "armv6.s": "arm", "armerror.s": "arm",
		"arm64.s": "arm64", "arm64enc.s": "arm64", "arm64sveenc.s": "arm64", "arm64sveerror.s": "arm64", "arm64error.s": "arm64",
		"amd64.s": "amd64", "amd64enc.s": "amd64", "amd64enc_extra.s": "amd64", "amd64error.s": "amd64", "amd64dynlinkerror.s": "amd64",
		"buildtagerror.s": "amd64", "duperror.s": "amd64", "mips.s": "mips", "mips64.s": "mips64",
		"loong64enc1.s": "loong64", "loong64enc2.s": "loong64", "loong64enc3.s": "loong64", "loong64enc4.s": "loong64",
		"loong64enc5.s": "loong64", "loong64enc6.s": "loong64", "loong64.s": "loong64", "loong64error.s": "loong64",
		"ppc64.s": "ppc64", "ppc64_p10.s": "ppc64", "riscv64.s": "riscv64", "riscv64error.s": "riscv64",
		"riscv64validation.s": "riscv64", "s390x.s": "s390x",
	}

	// operatingSystems lists the GOOS values tried, linux first.
	operatingSystems = []string{"linux", "darwin", "windows", "freebsd", "netbsd", "openbsd", "plan9", "solaris", "illumos", "aix", "android", "ios", "dragonfly", "js", "wasip1"}

	// supportedPlatforms returns the goos/goarch pairs the toolchain supports, built once.
	supportedPlatforms = sync.OnceValue(func() map[string]bool {
		platforms := map[string]bool{}
		for _, platform := range goenv.Platforms() {
			platforms[platform] = true
		}
		return platforms
	})
)

// Case is one file to check under one configuration.
type Case struct {
	// Name identifies the case in reports.
	Name string

	// Path is the file's path on disk.
	Path string

	// GOOS is the operating system.
	GOOS string

	// GOARCH is the architecture.
	GOARCH string

	// PackagePath is the -p import path.
	PackagePath string

	// ObjectDirectory names the directory containing go_asm.h. An empty path selects the
	// shared empty header.
	ObjectDirectory string

	// Defines holds the -D flags.
	Defines []string

	// IncludeDirectories holds extra -I directories passed to asmast.
	IncludeDirectories []string

	// Dynlink selects -dynlink.
	Dynlink bool

	// ExpectClean is true when the file should parse without errors.
	ExpectClean bool
}

// project is a Go module whose assembly is checked.
type project struct {
	// root is the module's directory.
	root string

	// module is the module path.
	module string

	// testdata is true when testdata directories hold assembly to check too.
	testdata bool
}

// ModuleRoot finds the nearest go.mod at or above the working directory.
//
// Returns string which is the module's absolute directory.
// Returns error which wraps errNoModule if no module exists or the underlying error if
// the working directory is unknown.
func ModuleRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	return findModuleRoot(directory)
}

// testdataCases returns the Go assembler's testdata files.
//
// Takes goroot (string) which is the toolchain root.
//
// Returns []Case which holds the cases.
// Returns error when the testdata directory cannot be read.
func testdataCases(goroot string) ([]Case, error) {
	directory := filepath.Join(goroot, "src", "cmd", "asm", "internal", "asm", "testdata")
	var cases []Case
	for name, goarch := range testdataFiles {
		cases = append(cases, Case{
			Name:               "testdata/" + name,
			Path:               filepath.Join(directory, name),
			GOOS:               "linux",
			GOARCH:             goarch,
			PackagePath:        "",
			ObjectDirectory:    "",
			Defines:            nil,
			IncludeDirectories: nil,
			Dynlink:            name == "amd64dynlinkerror.s",
			ExpectClean:        !strings.Contains(name, "error"),
		})
	}
	avx, err := filepath.Glob(filepath.Join(directory, "avx512enc", "*.s"))
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	for _, path := range avx {
		cases = append(cases, Case{
			Name: "testdata/avx512enc/" + filepath.Base(path), Path: path, GOOS: "linux", GOARCH: "amd64",
			PackagePath: "", ObjectDirectory: "", Defines: nil, IncludeDirectories: nil, Dynlink: false, ExpectClean: true,
		})
	}
	sortCases(cases)
	return cases, nil
}

// sourceCases returns every .s file under a source tree, once per GOARCH that builds it,
// using the first GOOS (linux first) under which cmd/go would build it.
//
// Takes root (string) which is the directory to walk.
// Takes importRoot (string) which is the import path of root, "" for GOROOT/src.
//
// Returns []Case which holds the cases.
// Returns error when the tree cannot be walked.
func sourceCases(root, importRoot string) ([]Case, error) {
	var cases []Case
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == "testdata" || strings.HasPrefix(name, ".") || name == "vendor" && importRoot != "" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".s") {
			return nil
		}
		fileCases, caseError := casesFor(root, importRoot, path)
		cases = append(cases, fileCases...)
		return caseError
	})
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	sortCases(cases)
	return cases, nil
}

// casesFor returns one case per GOARCH that builds a file.
//
// Takes root (string) which is the walked directory.
// Takes importRoot (string) which is root's import path.
// Takes path (string) which is the file.
//
// Returns []Case which holds the cases.
// Returns error when the file cannot be read.
func casesFor(root, importRoot, path string) ([]Case, error) {
	content, err := readCorpusFile(path)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	packagePath := filepath.ToSlash(relative)
	if importRoot != "" {
		packagePath = importRoot + "/" + packagePath
		packagePath = strings.TrimSuffix(packagePath, "/.")
	}
	packagePath = strings.TrimPrefix(packagePath, "vendor/")
	name, err := filepath.Rel(root, path)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	var cases []Case
	for _, goarch := range architectures.Supported() {
		current, found, err := firstPlatform(path, content, goarch)
		if err != nil {
			return nil, err
		}
		if found {
			current.Name = filepath.ToSlash(name) + "@" + current.GOOS + "/" + goarch
			current.PackagePath = packagePath
			current.Defines = goenv.Default(current.GOOS, goarch).AssemblerDefines(packagePath, false)
			cases = append(cases, current)
		}
	}
	return cases, nil
}

// parseProjects reads comma-separated root=module entries. A :testdata suffix includes
// assembly in testdata directories.
//
// Takes list (string) which holds the project entries.
// Takes moduleRoot (string) which is the absolute directory relative roots start from.
//
// Returns []project which holds the projects, with absolute roots, in list order.
// Returns error which wraps errInvalidProject when an entry is malformed, names no
// module, or its root holds no go.mod.
func parseProjects(list, moduleRoot string) ([]project, error) {
	var projects []project
	for entry := range strings.SplitSeq(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		root, module, found := strings.Cut(entry, "=")
		module, testdata := strings.CutSuffix(module, ":testdata")
		if !found || root == "" || module == "" {
			return nil, fmt.Errorf("%w: %q is not root=module[:testdata]", errInvalidProject, entry)
		}
		if !filepath.IsAbs(root) {
			root = filepath.Join(moduleRoot, root)
		}
		absolute := filepath.Clean(root)
		if _, err := os.Stat(filepath.Join(absolute, "go.mod")); err != nil {
			return nil, fmt.Errorf("%w: %q has no go.mod: %w", errInvalidProject, entry, err)
		}
		projects = append(projects, project{root: absolute, module: module, testdata: testdata})
	}
	return projects, nil
}

// findModuleRoot returns the nearest directory at or above start that holds a go.mod.
//
// Takes start (string) which is the absolute directory the search starts from.
//
// Returns string which is the directory holding the go.mod.
// Returns error which wraps errNoModule when no go.mod is found up to the file system
// root.
func findModuleRoot(start string) (string, error) {
	directory := filepath.Clean(start)
	for {
		if info, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil && info.Mode().IsRegular() {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("%w: no go.mod at or above %s", errNoModule, start)
		}
		directory = parent
	}
}

// projectCases returns a project's assembly files, including testdata files when the
// project asks for them.
//
// Takes current (project) which is the project.
//
// Returns []Case which holds the cases.
// Returns error when the tree cannot be walked.
func projectCases(current project) ([]Case, error) {
	cases, err := sourceCases(current.root, current.module)
	if err != nil || !current.testdata {
		return cases, err
	}
	matches, err := filepath.Glob(filepath.Join(current.root, "*", "testdata", "*.s"))
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	for _, path := range matches {
		fileCases, caseError := casesFor(current.root, current.module, path)
		if caseError != nil {
			return nil, caseError
		}
		cases = append(cases, fileCases...)
	}
	sortCases(cases)
	return cases, nil
}

// firstPlatform finds the first operating system that builds a file for an architecture,
// among the platforms the toolchain supports.
//
// Takes path (string) which is the file's path.
// Takes content ([]byte) which is the file's content.
// Takes goarch (string) which is the architecture.
//
// Returns Case which carries the path and platform, with Name, PackagePath and Defines
// left for the caller.
// Returns bool which is false when no platform builds the file.
// Returns error when the file's build constraints cannot be evaluated.
func firstPlatform(path string, content []byte, goarch string) (Case, bool, error) {
	var none Case
	for _, goos := range operatingSystems {
		if !supportedPlatforms()[goos+"/"+goarch] {
			continue
		}
		matched, err := constraint.Matches(path, content, goenv.Default(goos, goarch))
		if err != nil {
			return none, false, fmt.Errorf(wrapFormat, err)
		}
		if !matched {
			continue
		}
		return Case{
			Name:               "",
			Path:               path,
			GOOS:               goos,
			GOARCH:             goarch,
			PackagePath:        "",
			ObjectDirectory:    "",
			Defines:            nil,
			IncludeDirectories: nil,
			Dynlink:            false,
			ExpectClean:        true,
		}, true, nil
	}
	return none, false, nil
}

// sortCases orders cases by name.
//
// Takes cases ([]Case) which is sorted in place.
func sortCases(cases []Case) {
	slices.SortFunc(cases, func(left, right Case) int {
		return strings.Compare(left.Name, right.Name)
	})
}
