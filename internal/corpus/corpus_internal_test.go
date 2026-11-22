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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/goasm"
)

const (
	closeTimeout = 30 * time.Second
)

var (
	errCloseTimeout       = errors.New("corpus test oracle did not close in time")
	environmentOnce       sync.Once
	sharedEnvironment     Environment
	sharedObjectDirectory string
	environmentError      error
)

func cleanupSharedEnvironment() error {
	var failures []error
	if sharedEnvironment.Oracle != nil {
		failures = append(failures, closeOracle(sharedEnvironment.Oracle))
		sharedEnvironment.Oracle = nil
	}
	if sharedObjectDirectory != "" {
		failures = append(failures, os.RemoveAll(sharedObjectDirectory))
		sharedObjectDirectory = ""
	}
	return errors.Join(failures...)
}

func closeOracle(oracle *goasm.Oracle) error {
	ctx, cancel := context.WithTimeoutCause(context.Background(), closeTimeout, errCloseTimeout)
	defer cancel()
	return oracle.Close(ctx)
}

func environment(t *testing.T) (Environment, goasm.Toolchain) {
	t.Helper()
	if testing.Short() {
		t.Skip("corpus comparison needs a Go toolchain build")
	}
	toolchain, err := goasm.Detect(t.Context())
	if err != nil {
		t.Skip(err)
	}
	environmentOnce.Do(func() {
		oracle, startError := goasm.StartOracle(t.Context())
		if startError != nil {
			environmentError = startError
			return
		}
		objectDirectory, directoryError := os.MkdirTemp("", "asmast-corpus")
		if directoryError != nil {
			environmentError = errors.Join(directoryError, closeOracle(oracle))
			return
		}
		if writeError := os.WriteFile(filepath.Join(objectDirectory, "go_asm.h"), nil, 0o600); writeError != nil {
			environmentError = errors.Join(writeError, closeOracle(oracle), os.RemoveAll(objectDirectory))
			return
		}
		sharedObjectDirectory = objectDirectory
		sharedEnvironment = Environment{
			Oracle:             oracle,
			IncludeDirectories: []string{objectDirectory, filepath.Join(toolchain.GOROOT, "pkg", "include")},
		}
	})
	require.NoError(t, environmentError)
	return sharedEnvironment, toolchain
}

func run(t *testing.T, cases []Case, requireClean bool) {
	t.Helper()
	current, _ := environment(t)
	var failures []string
	statements := 0
	operands := 0
	for _, testCase := range cases {
		result, err := Compare(t.Context(), current, testCase)
		require.NoError(t, err)
		statements += result.Statements
		operands += result.Operands
		for _, mismatch := range result.Mismatches {
			failures = append(failures, testCase.Name+": "+mismatch.String())
		}
		if requireClean && testCase.ExpectClean && result.File.Diagnostics.HasErrors() && result.OracleErrors == 0 {
			failures = append(failures, testCase.Name+": unexpected diagnostics: "+strings.TrimSpace(result.File.Diagnostics.Errors().String()))
		}
	}
	t.Logf("%d cases, %d statements, %d operands compared, %d disagreements", len(cases), statements, operands, len(failures))
	if len(failures) > 0 {
		slices.Sort(failures)
		limit := min(len(failures), 80)
		require.Failf(t, "asmast disagrees with the Go assembler", "%d disagreements:\n%s",
			len(failures), strings.Join(failures[:limit], "\n"))
	}
}

func TestCorpusGoTestdata(t *testing.T) {
	_, toolchain := environment(t)
	cases, err := testdataCases(toolchain.GOROOT)
	require.NoError(t, err)
	require.NotEmpty(t, cases)
	run(t, cases, true)
}

func TestCorpusGoSource(t *testing.T) {
	_, toolchain := environment(t)
	cases, err := sourceCases(filepath.Join(toolchain.GOROOT, "src"), "")
	require.NoError(t, err)
	require.Greater(t, len(cases), 500, fmt.Sprintf("found %d cases", len(cases)))
	if os.Getenv("ASMAST_GO_ASM_HEADERS") == "" {
		run(t, cases, false)
		return
	}
	cacheRoot, err := os.UserCacheDir()
	require.NoError(t, err)
	headers := map[string]map[string]string{}
	for index := range cases {
		platform := cases[index].GOOS + "/" + cases[index].GOARCH
		if headers[platform] == nil {
			platformHeaders, headerError := goAsmHeaders(t.Context(), toolchain, cases[index].GOOS, cases[index].GOARCH, filepath.Join(cacheRoot, "asmast", "go_asm"))
			require.NoError(t, headerError, platform)
			headers[platform] = platformHeaders
		}
		cases[index].ObjectDirectory = headers[platform][cases[index].PackagePath]
	}
	run(t, cases, true)
}

func TestCorpusProjects(t *testing.T) {
	list := os.Getenv("ASMAST_PROJECTS")
	if list == "" {
		t.Skip("set ASMAST_PROJECTS to root=module[:testdata],... to check other modules' assembly")
	}
	moduleRoot, err := ModuleRoot()
	require.NoError(t, err)
	projects, err := parseProjects(list, moduleRoot)
	require.NoError(t, err)
	require.NotEmpty(t, projects)
	var cases []Case
	for _, current := range projects {
		currentCases, projectError := projectCases(current)
		require.NoError(t, projectError)
		cases = append(cases, currentCases...)
	}
	run(t, cases, true)
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

func caseNames(cases []Case) []string {
	names := make([]string, 0, len(cases))
	for _, current := range cases {
		names = append(names, current.Name)
	}
	return names
}

func TestTestdataCases(t *testing.T) {
	t.Parallel()

	goroot := t.TempDir()
	writeTree(t, goroot, map[string]string{
		"src/cmd/asm/internal/asm/testdata/avx512enc/avx512f.s": "",
		"src/cmd/asm/internal/asm/testdata/avx512enc/aes.s":     "",
	})
	cases, err := testdataCases(goroot)
	require.NoError(t, err)
	names := caseNames(cases)
	assert.True(t, slices.IsSorted(names), names)
	assert.Contains(t, names, "testdata/avx512enc/aes.s")
	assert.Contains(t, names, "testdata/avx512enc/avx512f.s")

	byName := map[string]Case{}
	for _, current := range cases {
		byName[current.Name] = current
	}
	directory := filepath.Join(goroot, "src", "cmd", "asm", "internal", "asm", "testdata")
	assert.Equal(t, Case{
		Name: "testdata/amd64dynlinkerror.s", Path: filepath.Join(directory, "amd64dynlinkerror.s"), GOOS: "linux", GOARCH: "amd64",
		PackagePath: "", ObjectDirectory: "", Defines: nil, Dynlink: true, ExpectClean: false,
	}, byName["testdata/amd64dynlinkerror.s"])
	assert.Equal(t, Case{
		Name: "testdata/arm64enc.s", Path: filepath.Join(directory, "arm64enc.s"), GOOS: "linux", GOARCH: "arm64",
		PackagePath: "", ObjectDirectory: "", Defines: nil, Dynlink: false, ExpectClean: true,
	}, byName["testdata/arm64enc.s"])
	assert.Equal(t, Case{
		Name: "testdata/avx512enc/aes.s", Path: filepath.Join(directory, "avx512enc", "aes.s"), GOOS: "linux", GOARCH: "amd64",
		PackagePath: "", ObjectDirectory: "", Defines: nil, Dynlink: false, ExpectClean: true,
	}, byName["testdata/avx512enc/aes.s"])
	assert.False(t, byName["testdata/riscv64error.s"].ExpectClean)
	assert.Equal(t, "s390x", byName["testdata/s390x.s"].GOARCH)
}

func TestSourceCases(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"pkg/add_amd64.s":         "TEXT ·f(SB), $0\n\tRET\n",
		"pkg/add_windows_arm64.s": "RET\n",
		"pkg/ignored_amd64.s":     "//go:build ignore\n\nRET\n",
		"pkg/notes.txt":           "",
		"pkg/testdata/t_amd64.s":  "RET\n",
		".hidden/h_amd64.s":       "RET\n",
		"vendor/v/v_arm64.s":      "RET\n",
		"top_386.s":               "RET\n",
	})

	cases, err := sourceCases(root, "")
	require.NoError(t, err)
	assert.Equal(t, []string{
		"pkg/add_amd64.s@linux/amd64",
		"pkg/add_windows_arm64.s@windows/arm64",
		"top_386.s@linux/386",
		"vendor/v/v_arm64.s@linux/arm64",
	}, caseNames(cases))
	first := cases[0]
	assert.Equal(t, filepath.Join(root, "pkg", "add_amd64.s"), first.Path)
	assert.Equal(t, "linux", first.GOOS)
	assert.Equal(t, "amd64", first.GOARCH)
	assert.Equal(t, "pkg", first.PackagePath)
	assert.NotEmpty(t, first.Defines)
	assert.True(t, first.ExpectClean)
	assert.Equal(t, ".", cases[2].PackagePath)
	assert.Equal(t, "v", cases[3].PackagePath, "the vendor prefix is dropped")

	moduleCases, err := sourceCases(root, "example.com/m")
	require.NoError(t, err)
	assert.Equal(t, []string{
		"pkg/add_amd64.s@linux/amd64",
		"pkg/add_windows_arm64.s@windows/arm64",
		"top_386.s@linux/386",
	}, caseNames(moduleCases))
	assert.Equal(t, "example.com/m/pkg", moduleCases[0].PackagePath)
	assert.Equal(t, "example.com/m", moduleCases[2].PackagePath)
}

func TestSourceCasesErrors(t *testing.T) {
	t.Parallel()

	_, err := sourceCases(filepath.Join(t.TempDir(), "absent"), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")

	root := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(root, "absent.s"), filepath.Join(root, "dangling_amd64.s")))
	_, err = sourceCases(root, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestSourceCasesReportsMalformedConstraints(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTree(t, root, map[string]string{"pkg/broken_amd64.s": "//go:build (linux\n\nRET\n"})
	_, err := sourceCases(root, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestParseProjectsReadsRootsModulesAndTestdata(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	writeTree(t, parent, map[string]string{
		"first/go.mod":        "module example.com/first\n",
		"second/go.mod":       "module example.com/second\n",
		"module/go.mod":       "module example.com/module\n",
		"module/third/go.mod": "module example.com/third\n",
	})
	moduleRoot := filepath.Join(parent, "module")
	list := filepath.Join(parent, "first") + "=example.com/first, " +
		filepath.Join("..", "second") + "=example.com/second:testdata," +
		"third=example.com/third"
	projects, err := parseProjects(list, moduleRoot)
	require.NoError(t, err)
	assert.Equal(t, []project{
		{root: filepath.Join(parent, "first"), module: "example.com/first", testdata: false},
		{root: filepath.Join(parent, "second"), module: "example.com/second", testdata: true},
		{root: filepath.Join(moduleRoot, "third"), module: "example.com/third", testdata: false},
	}, projects)

	empty, err := parseProjects("", moduleRoot)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestParseProjectsRejectsMalformedEntries(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	writeTree(t, parent, map[string]string{"module/go.mod": "module example.com/module\n"})
	module := filepath.Join(parent, "module")
	for _, list := range []string{"no-equals", "=example.com/x", parent + "=", parent + "=example.com/x", module + "=:testdata"} {
		_, err := parseProjects(list, parent)
		require.ErrorIs(t, err, errInvalidProject, list)
	}
}

func TestModuleRootFindsTheNearestGoMod(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	writeTree(t, parent, map[string]string{
		"module/go.mod":            "module example.com/module\n",
		"module/deep/er/x.s":       "RET\n",
		"module/go.mod.d/ignored":  "",
		"other/go.mod/placeholder": "",
	})
	root, err := ModuleRoot()
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "module piko.sh/asmast")

	found, err := findModuleRoot(filepath.Join(parent, "module", "deep", "er"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(parent, "module"), found)

	_, aboveError := findModuleRoot(filepath.Dir(parent))
	if aboveError != nil {
		_, err = findModuleRoot(filepath.Join(parent, "other"))
		require.ErrorIs(t, err, errNoModule, "a go.mod directory is not a module")
	}
}

func TestProjectCases(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":                     "module example.com/gen\n",
		"kernels/k_amd64.s":          "RET\n",
		"kernels/testdata/t_arm64.s": "RET\n",
	})

	withoutTestdata, err := projectCases(project{root: root, module: "example.com/gen", testdata: false})
	require.NoError(t, err)
	assert.Equal(t, []string{"kernels/k_amd64.s@linux/amd64"}, caseNames(withoutTestdata))

	withTestdata, err := projectCases(project{root: root, module: "example.com/gen", testdata: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"kernels/k_amd64.s@linux/amd64", "kernels/testdata/t_arm64.s@linux/arm64"}, caseNames(withTestdata))
	assert.Equal(t, "example.com/gen/kernels/testdata", withTestdata[1].PackagePath)

	require.NoError(t, os.Symlink(filepath.Join(root, "absent.s"), filepath.Join(root, "kernels", "testdata", "dangling_amd64.s")))
	_, err = projectCases(project{root: root, module: "example.com/gen", testdata: true})
	require.Error(t, err)

	_, err = projectCases(project{root: filepath.Join(root, "absent"), module: "example.com/gen", testdata: true})
	require.Error(t, err)
}
