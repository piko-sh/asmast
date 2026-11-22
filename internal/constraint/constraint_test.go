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

package constraint_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/constraint"
)

func TestMatches(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		file     string
		content  string
		goos     string
		goarch   string
		tags     []string
		expected bool
	}{
		{name: "arch suffix matches", file: "a_amd64.s", content: "", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "arch suffix differs", file: "a_amd64.s", content: "", goos: "linux", goarch: "arm64", tags: nil, expected: false},
		{name: "os suffix matches", file: "sys_linux.s", content: "", goos: "linux", goarch: "riscv64", tags: nil, expected: true},
		{name: "os suffix differs", file: "sys_linux.s", content: "", goos: "darwin", goarch: "arm64", tags: nil, expected: false},
		{name: "os and arch suffix", file: "sys_darwin_arm64.s", content: "", goos: "darwin", goarch: "arm64", tags: nil, expected: true},
		{name: "os and arch suffix with os differing", file: "sys_darwin_arm64.s", content: "", goos: "linux", goarch: "arm64", tags: nil, expected: false},
		{name: "directory and backslashes are ignored", file: "pkg\\sub/a_arm64.s", content: "", goos: "linux", goarch: "arm64", tags: nil, expected: true},
		{name: "unknown suffix is not a constraint", file: "a_generic.s", content: "", goos: "linux", goarch: "s390x", tags: nil, expected: true},
		{name: "build line", file: "a.s", content: "//go:build ppc64 || ppc64le\n", goos: "linux", goarch: "ppc64le", tags: nil, expected: true},
		{name: "build line excludes", file: "a.s", content: "//go:build ppc64 || ppc64le\n", goos: "linux", goarch: "amd64", tags: nil, expected: false},
		{name: "build line after comments", file: "a.s", content: "// Copyright\n\n//go:build arm64\n\nNOP\n", goos: "linux", goarch: "arm64", tags: nil, expected: true},
		{name: "build line after code is ignored", file: "a.s", content: "NOP\n//go:build ignore\n", goos: "linux", goarch: "arm64", tags: nil, expected: true},
		{name: "ignore tag", file: "a.s", content: "//go:build ignore\n", goos: "linux", goarch: "amd64", tags: nil, expected: false},
		{name: "unix tag", file: "a.s", content: "//go:build unix\n", goos: "freebsd", goarch: "amd64", tags: nil, expected: true},
		{name: "unix tag on windows", file: "a.s", content: "//go:build unix\n", goos: "windows", goarch: "amd64", tags: nil, expected: false},
		{name: "gc compiler", file: "a.s", content: "//go:build gc && !gccgo\n", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "cgo is disabled", file: "a.s", content: "//go:build cgo\n", goos: "linux", goarch: "amd64", tags: nil, expected: false},
		{name: "release tag", file: "a.s", content: "//go:build go1.21\n", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "build tag", file: "a.s", content: "//go:build purego\n", goos: "linux", goarch: "amd64", tags: []string{"purego"}, expected: true},
		{name: "negated build tag", file: "a.s", content: "//go:build !purego\n", goos: "linux", goarch: "amd64", tags: []string{"purego"}, expected: false},
		{name: "negated build tag absent", file: "a_amd64.s", content: "//go:build !purego\n\nNOP\n", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "experiment tool tag", file: "a_amd64.s", content: "//go:build goexperiment.regabiargs\n", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "experiment tool tag absent", file: "a_386.s", content: "//go:build goexperiment.regabiargs\n", goos: "linux", goarch: "386", tags: nil, expected: false},
		{name: "microarchitecture tool tag", file: "a.s", content: "//go:build amd64.v1\n", goos: "linux", goarch: "amd64", tags: nil, expected: true},
		{name: "microarchitecture tool tag too high", file: "a.s", content: "//go:build amd64.v3\n", goos: "linux", goarch: "amd64", tags: nil, expected: false},
		{name: "legacy plus build line", file: "a.s", content: "// +build arm\n\n", goos: "linux", goarch: "arm", tags: nil, expected: true},
		{name: "legacy plus build line excludes", file: "a.s", content: "// +build arm\n\n", goos: "linux", goarch: "amd64", tags: nil, expected: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			context := goenv.Default(testCase.goos, testCase.goarch)
			context.BuildTags = testCase.tags
			matched, err := constraint.Matches(testCase.file, []byte(testCase.content), context)
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, matched)
		})
	}
}

func TestMatchesErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		file    string
		content string
		message string
	}{
		{name: "go file", file: "a.go", content: "", message: "not an assembly file"},
		{name: "no extension", file: "a_amd64", content: "", message: "not an assembly file"},
		{name: "upper case extension", file: "a.S", content: "", message: "not an assembly file"},
		{name: "malformed build line", file: "a.s", content: "//go:build (linux\n", message: "a.s"},
		{name: "two build lines", file: "a.s", content: "//go:build linux\n//go:build amd64\n", message: "a.s"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			matched, err := constraint.Matches(testCase.file, []byte(testCase.content), goenv.Default("linux", "amd64"))
			require.Error(t, err)
			assert.False(t, matched)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestNotAssembly(t *testing.T) {
	t.Parallel()

	_, err := constraint.Matches("dir/a.go", nil, goenv.Default("linux", "amd64"))
	require.ErrorIs(t, err, constraint.ErrNotAssembly)
	assert.Contains(t, err.Error(), "dir/a.go")

	_, err = constraint.Matches("a.s", []byte("//go:build (linux\n"), goenv.Default("linux", "amd64"))
	require.Error(t, err)
	assert.NotErrorIs(t, err, constraint.ErrNotAssembly)
}
