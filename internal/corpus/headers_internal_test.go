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
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/goasm"
)

func writeExecutable(t *testing.T, directory, name, content string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	syscall.ForkLock.Lock()
	err := os.WriteFile(path, []byte(content), 0o700)
	syscall.ForkLock.Unlock()
	require.NoError(t, err)
	return path
}

func fakeBuildScript(record string) string {
	return "#!/bin/sh\n" +
		"work=\"$GOTMPDIR/go-build$$\"\n" +
		"printf '%s %s %s\\n' \"$*\" \"$GOOS\" \"$GOARCH\" > '" + record + ".args'\n" +
		"printf '%s' \"$work\" > '" + record + ".work'\n" +
		"mkdir -p \"$work/b001\" \"$work/b002\"\n" +
		"printf '#define const_x 8\\n' > \"$work/b001/go_asm.h\"\n" +
		"printf '#define const_y 4\\n' > \"$work/b002/go_asm.h\"\n" +
		"echo \"WORK=$work\" >&2\n" +
		"echo 'mkdir -p $WORK/b001/' >&2\n" +
		"echo '/compile -o $WORK/b001/_pkg_.a -p example/pkg -asmhdr $WORK/b001/go_asm.h -lang=go1.27' >&2\n" +
		"echo '/compile -o $WORK/b002/_pkg_.a -p internal/other -asmhdr $WORK/b002/go_asm.h' >&2\n" +
		"echo '/compile -o $WORK/b003/_pkg_.a -p plain' >&2\n"
}

func TestCompileHeader(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		line        string
		packagePath string
		header      string
	}{
		{name: "package with header", line: "/compile -o x.a -p runtime -asmhdr $WORK/b001/go_asm.h -lang=go1.27", packagePath: "runtime", header: "$WORK/b001/go_asm.h"},
		{name: "header before package", line: "compile -asmhdr h.h -p fmt", packagePath: "fmt", header: "h.h"},
		{name: "package without header", line: "compile -p strings -o x.a", packagePath: "strings", header: ""},
		{name: "header without package", line: "compile -asmhdr h.h", packagePath: "", header: ""},
		{name: "flag without value", line: "compile -p", packagePath: "", header: ""},
		{name: "empty line", line: "", packagePath: "", header: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			packagePath, header := compileHeader(testCase.line)
			assert.Equal(t, testCase.packagePath, packagePath)
			assert.Equal(t, testCase.header, header)
		})
	}
}

func TestParseBuildOutput(t *testing.T) {
	t.Parallel()

	output := strings.Join([]string{
		"WORK=/tmp/go-build123",
		"mkdir -p $WORK/b001/",
		"/compile -o $WORK/b001/_pkg_.a -p runtime -asmhdr $WORK/b001/go_asm.h",
		"/compile -o $WORK/b002/_pkg_.a -p fmt",
		"/compile -p elsewhere -asmhdr /abs/go_asm.h",
		"/compile -p internal/bytealg -asmhdr $WORK/b003/go_asm.h",
	}, "\n")
	work, headers, err := parseBuildOutput(strings.NewReader(output))
	require.NoError(t, err)
	assert.Equal(t, "/tmp/go-build123", work)
	assert.Equal(t, []buildHeader{
		{packagePath: "runtime", path: "b001/go_asm.h"},
		{packagePath: "internal/bytealg", path: "b003/go_asm.h"},
	}, headers)
}

func TestParseBuildOutputEmpty(t *testing.T) {
	t.Parallel()

	work, headers, err := parseBuildOutput(strings.NewReader(""))
	require.NoError(t, err)
	assert.Empty(t, work)
	assert.Empty(t, headers)
}

func TestParseBuildOutputLineTooLong(t *testing.T) {
	t.Parallel()

	_, _, err := parseBuildOutput(strings.NewReader(strings.Repeat("x", scannerMaximumBytes+1)))
	require.ErrorIs(t, err, bufio.ErrTooLong)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestLastLines(t *testing.T) {
	t.Parallel()

	lines := make([]string, 15)
	for index := range lines {
		lines[index] = fmt.Sprintf("line %d", index+1)
	}
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{name: "fewer than ten", text: "a\nb\n", expected: "a\nb"},
		{name: "more than ten", text: strings.Join(lines, "\n") + "\n\n", expected: strings.Join(lines[5:], "\n")},
		{name: "empty", text: "", expected: ""},
		{name: "surrounding space", text: "  \n only \n ", expected: "only"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, lastLines(testCase.text))
		})
	}
}

func TestCopyHeaders(t *testing.T) {
	t.Parallel()

	work := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(work, "b001"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(work, "b001", "go_asm.h"), []byte("#define a 1\n"), 0o600))
	root := filepath.Join(t.TempDir(), "cache", "linux_amd64")

	require.NoError(t, copyHeaders(work, root, []buildHeader{{packagePath: "internal/runtime/sys", path: "b001/go_asm.h"}}))
	content, err := os.ReadFile(filepath.Join(root, "internal", "runtime", "sys", "go_asm.h"))
	require.NoError(t, err)
	assert.Equal(t, "#define a 1\n", string(content))
	_, err = os.Stat(filepath.Join(root, headerMarker))
	require.NoError(t, err)
}

func TestCopyHeadersWithoutHeaders(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "cache")
	require.NoError(t, copyHeaders(filepath.Join(t.TempDir(), "absent"), root, nil))
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, headerMarker, entries[0].Name())
}

func TestCopyHeadersErrors(t *testing.T) {
	t.Parallel()

	work := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(work, "go_asm.h"), nil, 0o600))
	testCases := []struct {
		name    string
		work    string
		header  buildHeader
		message string
	}{
		{name: "package leaves the cache", work: work, header: buildHeader{packagePath: "../escape", path: "go_asm.h"}, message: "leaves the header cache"},
		{name: "absolute package path", work: work, header: buildHeader{packagePath: "/abs", path: "go_asm.h"}, message: "leaves the header cache"},
		{name: "missing header", work: work, header: buildHeader{packagePath: "fmt", path: "b009/go_asm.h"}, message: "corpus:"},
		{name: "missing work directory", work: filepath.Join(work, "absent"), header: buildHeader{packagePath: "fmt", path: "go_asm.h"}, message: "corpus:"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			err := copyHeaders(testCase.work, root, []buildHeader{testCase.header})
			require.Error(t, err)
			assert.Contains(t, err.Error(), testCase.message)
			_, statError := os.Stat(filepath.Join(root, headerMarker))
			assert.True(t, os.IsNotExist(statError), "no marker after a failed copy")
		})
	}
}

func TestCopyHeadersUnwritableRoot(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	err := copyHeaders(t.TempDir(), filepath.Join(file, "root"), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestGoAsmHeadersBuildsAndCaches(t *testing.T) {
	t.Parallel()

	scratch := t.TempDir()
	work := filepath.Join(scratch, "work")
	toolchain := goasm.Toolchain{GoCommand: writeExecutable(t, scratch, "go", fakeBuildScript(work)), GOROOT: scratch, Version: "go0.0-test"}
	cacheRoot := filepath.Join(scratch, "cache")

	headers, err := goAsmHeaders(t.Context(), toolchain, "linux", "arm64", cacheRoot)
	require.NoError(t, err)
	root := filepath.Join(cacheRoot, "go0.0-test", "linux_arm64")
	assert.Equal(t, map[string]string{
		"example/pkg":    filepath.Join(root, "example", "pkg"),
		"internal/other": filepath.Join(root, "internal", "other"),
	}, headers)
	content, err := os.ReadFile(filepath.Join(headers["example/pkg"], "go_asm.h"))
	require.NoError(t, err)
	assert.Equal(t, "#define const_x 8\n", string(content))
	arguments, err := os.ReadFile(work + ".args")
	require.NoError(t, err)
	assert.Equal(t, "build -buildvcs=false -a -work -x std linux arm64\n", string(arguments))
	workDirectory, err := os.ReadFile(work + ".work")
	require.NoError(t, err)
	_, err = os.Stat(string(workDirectory))
	assert.True(t, os.IsNotExist(err), "the work directory is removed")

	broken := toolchain
	broken.GoCommand = filepath.Join(scratch, "absent")
	cached, err := goAsmHeaders(t.Context(), broken, "linux", "arm64", cacheRoot)
	require.NoError(t, err)
	assert.Equal(t, headers, cached)
}

func TestGoAsmHeadersBuildFailure(t *testing.T) {
	t.Parallel()

	scratch := t.TempDir()
	script := "#!/bin/sh\nfor i in 1 2 3 4 5 6 7 8 9 10 11 12; do echo \"noise $i\" >&2; done\nexit 1\n"
	toolchain := goasm.Toolchain{GoCommand: writeExecutable(t, scratch, "go", script), GOROOT: scratch, Version: "go0.0-test"}
	_, err := goAsmHeaders(t.Context(), toolchain, "linux", "riscv64", filepath.Join(scratch, "cache"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "building std for linux/riscv64")
	assert.Contains(t, err.Error(), "noise 3\n")
	assert.Contains(t, err.Error(), "noise 12")
	assert.NotContains(t, err.Error(), "noise 2\n")
}

func TestGoAsmHeadersRefusesAnUnexpectedWorkDirectory(t *testing.T) {
	t.Parallel()

	scratch := t.TempDir()
	victim := filepath.Join(scratch, "victim")
	require.NoError(t, os.Mkdir(victim, 0o750))
	script := "#!/bin/sh\necho 'WORK=" + victim + "' >&2\necho '/compile -p example/pkg -asmhdr $WORK/b001/go_asm.h' >&2\n"
	toolchain := goasm.Toolchain{GoCommand: writeExecutable(t, scratch, "go", script), GOROOT: scratch, Version: "go0.0-test"}
	_, err := goAsmHeaders(t.Context(), toolchain, "linux", "amd64", filepath.Join(scratch, "cache"))
	require.ErrorIs(t, err, errUnexpectedWork)
	_, err = os.Stat(victim)
	require.NoError(t, err, "a directory the go command did not create is never removed")
}

func TestGoAsmHeadersDrainsOutputAfterAParseFailure(t *testing.T) {
	t.Parallel()

	scratch := t.TempDir()
	script := "#!/bin/sh\nhead -c " + strconv.Itoa(scannerMaximumBytes+1) + " /dev/zero >&2\necho 'after the long line' >&2\n"
	toolchain := goasm.Toolchain{GoCommand: writeExecutable(t, scratch, "go", script), GOROOT: scratch, Version: "go0.0-test"}
	_, err := goAsmHeaders(t.Context(), toolchain, "linux", "amd64", filepath.Join(scratch, "cache"))
	require.ErrorIs(t, err, bufio.ErrTooLong)
}

func TestGoAsmHeadersMissingGoCommand(t *testing.T) {
	t.Parallel()

	scratch := t.TempDir()
	toolchain := goasm.Toolchain{GoCommand: filepath.Join(scratch, "absent"), GOROOT: scratch, Version: "go0.0-test"}
	_, err := goAsmHeaders(t.Context(), toolchain, "linux", "amd64", filepath.Join(scratch, "cache"))
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestValidateWork(t *testing.T) {
	t.Parallel()

	temporary := t.TempDir()
	work := filepath.Join(temporary, "go-build123")
	require.NoError(t, os.Mkdir(work, 0o750))
	file := filepath.Join(temporary, "go-buildfile")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	link := filepath.Join(temporary, "go-buildlink")
	require.NoError(t, os.Symlink(work, link))

	testCases := []struct {
		failure error
		name    string
		work    string
	}{
		{name: "no work directory", work: "", failure: nil},
		{name: "go-build directory", work: work, failure: nil},
		{name: "relative", work: "go-build123", failure: errUnexpectedWork},
		{name: "not cleaned", work: temporary + "/sub/../go-build123", failure: errUnexpectedWork},
		{name: "wrong prefix", work: filepath.Join(temporary, "other"), failure: errUnexpectedWork},
		{name: "nested", work: filepath.Join(work, "go-build1"), failure: errUnexpectedWork},
		{name: "file", work: file, failure: errUnexpectedWork},
		{name: "symbolic link", work: link, failure: errUnexpectedWork},
		{name: "missing", work: filepath.Join(temporary, "go-buildabsent"), failure: os.ErrNotExist},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := validateWork(testCase.work, temporary)
			if testCase.failure == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, testCase.failure)
		})
	}
}

func TestTemporaryRootFollowsGOTMPDIR(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("GOTMPDIR", directory)
	assert.Equal(t, directory, temporaryRoot())

	t.Setenv("GOTMPDIR", "relative")
	working, err := os.Getwd()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(working, "relative"), temporaryRoot())

	t.Setenv("GOTMPDIR", "")
	absolute, err := filepath.Abs(os.TempDir())
	require.NoError(t, err)
	assert.Equal(t, absolute, temporaryRoot())
}

func TestGoAsmHeadersFromCache(t *testing.T) {
	t.Parallel()

	cacheRoot := t.TempDir()
	root := filepath.Join(cacheRoot, "go0.0-test", "linux_amd64")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "runtime"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "empty"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, headerMarker), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "runtime", "go_asm.h"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "runtime", "other.h"), nil, 0o600))
	toolchain := goasm.Toolchain{GoCommand: "", GOROOT: "", Version: "go0.0-test"}

	headers, err := goAsmHeaders(t.Context(), toolchain, "linux", "amd64", cacheRoot)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"runtime": filepath.Join(root, "runtime")}, headers)
}

func TestGoAsmHeadersUnreadableCache(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict the superuser")
	}

	cacheRoot := t.TempDir()
	root := filepath.Join(cacheRoot, "go0.0-test", "linux_amd64")
	locked := filepath.Join(root, "locked")
	require.NoError(t, os.MkdirAll(locked, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, headerMarker), nil, 0o600))
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(locked, 0o750)) })
	toolchain := goasm.Toolchain{GoCommand: "", GOROOT: "", Version: "go0.0-test"}

	_, err := goAsmHeaders(t.Context(), toolchain, "linux", "amd64", cacheRoot)
	require.ErrorIs(t, err, os.ErrPermission)
	assert.Contains(t, err.Error(), "corpus:")
}
