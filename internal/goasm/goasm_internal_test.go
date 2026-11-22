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

package goasm

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	fakeBuildScript = "#!/bin/sh\n" +
		"printf '%s|%s|%s|%s\\n' \"$1\" \"$GOWORK\" \"$CGO_ENABLED\" \"$GOARCH\" >> \"$(dirname \"$0\")/log\"\n" +
		"out=\"\"\n" +
		"while [ $# -gt 0 ]; do if [ \"$1\" = \"-o\" ]; then out=\"$2\"; fi; shift; done\n" +
		"printf 'binary' > \"$out\"\n"
	failingBuildScript = "#!/bin/sh\necho 'compile exploded' >&2\nexit 1\n"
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

func fakeGOROOT(t *testing.T) string {
	t.Helper()
	goroot := t.TempDir()
	asm := filepath.Join(goroot, "src", "cmd", "asm", "internal", "asm")
	require.NoError(t, os.MkdirAll(asm, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(asm, "parse.go"), []byte("package asm\n"), 0o600))
	return goroot
}

func TestCommand(t *testing.T) {
	t.Parallel()

	command := Command(t.Context(), "/bin/program", "one", "two")
	assert.Equal(t, "/bin/program", command.Path)
	assert.Equal(t, []string{"/bin/program", "one", "two"}, command.Args)
	assert.Equal(t, processWaitDelay, command.WaitDelay)
	assert.Equal(t, Environment(), command.Env)
}

func TestEnvironmentPinsTheToolchainAndAppliesSettingsLast(t *testing.T) {
	t.Setenv("GOTOOLCHAIN", "go1.99.0")
	t.Setenv("GOAMD64", "v3")

	environment := Environment("GOOS=plan9", "GOARCH=386")
	lastValue := func(key string) string {
		value := ""
		for _, entry := range environment {
			if name, setting, found := strings.Cut(entry, "="); found && name == key {
				value = setting
			}
		}
		return value
	}
	assert.Equal(t, "off", lastValue("GOENV"))
	assert.Equal(t, "local", lastValue("GOTOOLCHAIN"))
	assert.Empty(t, lastValue("GOAMD64"))
	assert.Equal(t, "plan9", lastValue("GOOS"))
	assert.Equal(t, "386", lastValue("GOARCH"))
	assert.Equal(t, []string{"GOOS=plan9", "GOARCH=386"}, environment[len(environment)-2:])
}

func TestBuildMissingTemplate(t *testing.T) {
	t.Parallel()

	toolchain := Toolchain{GoCommand: "go", GOROOT: t.TempDir(), Version: "go0.0"}
	_, err := toolchain.build(t.Context(), "program", []overlayFile{{template: "absent.txt", target: "cmd/x/main.go"}}, "cmd/x")
	require.ErrorIs(t, err, errBuild)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestBuildCachesBinary(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	scripts := t.TempDir()
	goroot := t.TempDir()
	toolchain := Toolchain{GoCommand: writeExecutable(t, scripts, "go", fakeBuildScript), GOROOT: goroot, Version: "go0.0-test"}
	files := []overlayFile{{template: "oracle_main.go.txt", target: "cmd/x/main.go"}}

	binary, err := toolchain.build(t.Context(), "program", files, "cmd/x")
	require.NoError(t, err)
	assert.Equal(t, "program", filepath.Base(binary))
	assert.True(t, strings.HasPrefix(binary, filepath.Join(cache, "asmast", "program-go0.0-test-")), binary)
	content, err := os.ReadFile(binary)
	require.NoError(t, err)
	assert.Equal(t, "binary", string(content))

	directory := filepath.Dir(binary)
	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	require.Len(t, entries, 1, "temporary build directory must be cleaned up")
	assert.Equal(t, filepath.Base(binary), entries[0].Name())

	again, err := toolchain.build(t.Context(), "program", files, "cmd/x")
	require.NoError(t, err)
	assert.Equal(t, binary, again)
	log, err := os.ReadFile(filepath.Join(scripts, "log"))
	require.NoError(t, err)
	assert.Equal(t, "build|off|0|\n", string(log), "the second build is served from the cache")

	other := toolchain
	other.Version = "go0.1-test"
	moved, err := other.build(t.Context(), "program", files, "cmd/x")
	require.NoError(t, err)
	assert.NotEqual(t, binary, moved)
}

func TestBuildFailure(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	toolchain := Toolchain{GoCommand: writeExecutable(t, t.TempDir(), "go", failingBuildScript), GOROOT: t.TempDir(), Version: "go0.0-fail"}
	_, err := toolchain.build(t.Context(), "program", []overlayFile{{template: "oracle_main.go.txt", target: "cmd/x/main.go"}}, "cmd/x")
	require.ErrorIs(t, err, errBuild)
	assert.Contains(t, err.Error(), "compile exploded")
}

func TestBuildReportsAWorkDirectoryItCannotRemove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root removing the work directory")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	script := fakeBuildScript + "mkdir locked && : > locked/file && chmod 500 locked\n"
	toolchain := Toolchain{GoCommand: writeExecutable(t, t.TempDir(), "go", script), GOROOT: t.TempDir(), Version: "go0.0-locked"}
	binary, err := toolchain.build(t.Context(), "program", []overlayFile{{template: "oracle_main.go.txt", target: "cmd/x/main.go"}}, "cmd/x")
	locked, globError := filepath.Glob(filepath.Join(os.Getenv("XDG_CACHE_HOME"), "asmast", "*", "build-*", "locked"))
	require.NoError(t, globError)
	for _, directory := range locked {
		require.NoError(t, os.Chmod(directory, 0o700))
	}
	require.ErrorIs(t, err, errBuild)
	require.ErrorIs(t, err, fs.ErrPermission)
	assert.Empty(t, binary)
}

func TestBuildUnwritableCache(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(cache, nil, 0o600))
	t.Setenv("XDG_CACHE_HOME", cache)

	toolchain := Toolchain{GoCommand: "go", GOROOT: t.TempDir(), Version: "go0.0"}
	_, err := toolchain.build(t.Context(), "program", []overlayFile{{template: "oracle_main.go.txt", target: "cmd/x/main.go"}}, "cmd/x")
	require.ErrorIs(t, err, errBuild)
}

func TestWriteOverlay(t *testing.T) {
	t.Parallel()

	directory := filepath.Join(t.TempDir(), "build")
	toolchain := Toolchain{GoCommand: "go", GOROOT: "/goroot", Version: "go0.0"}
	files := []overlayFile{
		{template: "a.txt", target: "cmd/a/main.go"},
		{template: "b.txt", target: "cmd/b/main.go"},
	}
	overlayPath, err := toolchain.writeOverlay(directory, files, [][]byte{[]byte("package a\n"), []byte("package b\n")})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(directory, "overlay.json"), overlayPath)
	overlay, err := os.ReadFile(overlayPath)
	require.NoError(t, err)
	var decoded map[string]map[string]string
	require.NoError(t, json.Unmarshal(overlay, &decoded))
	assert.Equal(t, map[string]string{
		filepath.Join("/goroot", "src", "cmd", "a", "main.go"): filepath.Join(directory, "0-main.go"),
		filepath.Join("/goroot", "src", "cmd", "b", "main.go"): filepath.Join(directory, "1-main.go"),
	}, decoded["Replace"])
	second, err := os.ReadFile(filepath.Join(directory, "1-main.go"))
	require.NoError(t, err)
	assert.Equal(t, "package b\n", string(second))
}

func TestWriteOverlayErrors(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	file := filepath.Join(parent, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	toolchain := Toolchain{GoCommand: "go", GOROOT: "/goroot", Version: "go0.0"}

	_, err := toolchain.writeOverlay(filepath.Join(file, "build"), nil, nil)
	require.ErrorIs(t, err, errBuild)

	occupied := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(occupied, "0-main.go"), 0o750))
	_, err = toolchain.writeOverlay(occupied, []overlayFile{{template: "a.txt", target: "cmd/a/main.go"}}, [][]byte{nil})
	require.ErrorIs(t, err, errBuild)

	blocked := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(blocked, "overlay.json"), 0o750))
	_, err = toolchain.writeOverlay(blocked, nil, nil)
	require.ErrorIs(t, err, errBuild)
}

func TestDetectFailures(t *testing.T) {
	testCases := []struct {
		name    string
		script  string
		message string
	}{
		{name: "go env fails", script: "#!/bin/sh\necho broken >&2\nexit 1\n", message: "go env"},
		{name: "unexpected output", script: "#!/bin/sh\necho one\n", message: "parse go env"},
		{name: "incomplete json", script: "#!/bin/sh\necho '{\"GOROOT\":\"/x\"}'\n", message: "incomplete go env output"},
		{name: "no assembler source", script: "#!/bin/sh\necho '{\"GOROOT\":\"/nonexistent-goroot\",\"GOVERSION\":\"go9.9\"}'\n", message: "parse.go"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			directory := t.TempDir()
			writeExecutable(t, directory, "go", testCase.script)
			t.Setenv("PATH", directory)

			_, err := detect(t.Context())
			require.ErrorIs(t, err, errNoToolchain)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestDetectNoGoCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := detect(t.Context())
	require.ErrorIs(t, err, errNoToolchain)
	require.ErrorIs(t, err, exec.ErrNotFound)
}

func TestDetectFakeToolchain(t *testing.T) {
	goroot := filepath.Join(t.TempDir(), "go root with spaces")
	asm := filepath.Join(goroot, "src", "cmd", "asm", "internal", "asm")
	require.NoError(t, os.MkdirAll(asm, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(asm, "parse.go"), []byte("package asm\n"), 0o600))
	directory := t.TempDir()
	goCommand := writeExecutable(t, directory, "go", "#!/bin/sh\nprintf '{\"GOROOT\":\"%s\",\"GOVERSION\":\"go9.9\"}\\n' '"+goroot+"'\n")
	t.Setenv("PATH", directory)

	toolchain, err := detect(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Toolchain{GoCommand: goCommand, GOROOT: goroot, Version: "go9.9"}, toolchain)
}
