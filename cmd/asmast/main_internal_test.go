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

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunUsageErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		message   string
		arguments []string
	}{
		{name: "no arguments", arguments: nil, message: errUsage.Error()},
		{name: "unknown command", arguments: []string{"bogus", "x.s"}, message: `unknown command "bogus"`},
		{name: "unknown flag", arguments: []string{"parse", "-zzz", "x.s"}, message: "flag provided but not defined: -zzz"},
		{name: "fmt flag rejected on check", arguments: []string{"check", "-w", "x.s"}, message: "flag provided but not defined: -w"},
		{name: "no files", arguments: []string{"check", "-arch", "amd64"}, message: "no files"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr bytes.Buffer
			err := run(t.Context(), testCase.arguments, &stdout, &stderr)
			require.ErrorIs(t, err, errUsage)
			assert.Contains(t, err.Error(), testCase.message)
			assert.Empty(t, stdout.String())
		})
	}
}

func TestFlagErrorsAreReportedOnce(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"parse", "-zzz", "x.s"}, &stdout, &stderr)
	require.ErrorIs(t, err, errFlags)
	assert.Equal(t, 1, strings.Count(stderr.String(), "flag provided but not defined: -zzz"))

	stderr.Reset()
	assert.Equal(t, 2, exitCode(err, &stderr))
	assert.Empty(t, stderr.String(), "the flag package already printed the error")
}

func TestExitCode(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	assert.Equal(t, 0, exitCode(nil, &stderr))
	assert.Equal(t, 1, exitCode(fmt.Errorf("check: %w", errFailed), &stderr))
	assert.Empty(t, stderr.String())
	assert.Equal(t, 2, exitCode(fmt.Errorf("%w: no files", errUsage), &stderr))
	assert.Contains(t, stderr.String(), "no files")
}

func TestMultiFlag(t *testing.T) {
	t.Parallel()

	var values multiFlag
	assert.Empty(t, values.String())
	require.NoError(t, values.Set("A=1"))
	require.NoError(t, values.Set("B"))
	assert.Equal(t, multiFlag{"A=1", "B"}, values)
	assert.Equal(t, "A=1,B", values.String())
}

func TestRunHelpExitsCleanly(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	require.NoError(t, run(t.Context(), []string{"-h"}, &stdout, &stderr))
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "usage:")

	stdout.Reset()
	stderr.Reset()
	require.NoError(t, run(t.Context(), []string{"parse", "-help"}, &stdout, &stderr))
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "Usage of asmast parse")
}

func TestRunParsesRepeatedFlags(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer
	current := newSettings("parse", &stderr)
	require.NoError(t, current.flags.Parse([]string{"-D", "A=1", "-D", "B", "-I", "one", "-I", "two", "-arch", "arm64", "-goos", "darwin", "-p", "example/x", "-json", "file.s"}))
	assert.Equal(t, multiFlag{"A=1", "B"}, current.defines)
	assert.Equal(t, multiFlag{"one", "two"}, current.includes)
	assert.Equal(t, "arm64", *current.goarch)
	assert.Equal(t, "darwin", *current.goos)
	assert.Equal(t, "example/x", *current.packagePath)
	assert.True(t, *current.asJSON)
	assert.False(t, *current.list)
	assert.False(t, *current.write)
	assert.Equal(t, []string{"file.s"}, current.flags.Args())
	assert.Len(t, current.options(), 5)
}
