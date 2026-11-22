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
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/goasm"
)

func TestSettingsValidate(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		message  string
		expected []string
		options  settings
	}{
		{
			name:     "all architectures",
			options:  settings{goarches: "all", output: "found", duration: time.Second, seed: 1, workers: 1},
			expected: architectures.Supported(),
			message:  "",
		},
		{
			name:     "selected architectures",
			options:  settings{goarches: "amd64,arm64", output: "found", duration: time.Second, seed: 1, workers: maximumWorkers},
			expected: []string{"amd64", "arm64"},
			message:  "",
		},
		{
			name:     "zero duration",
			options:  settings{goarches: "all", output: "", duration: 0, seed: 1, workers: 1},
			expected: nil,
			message:  "-duration must be positive",
		},
		{
			name:     "negative duration",
			options:  settings{goarches: "all", output: "", duration: -time.Second, seed: 1, workers: 1},
			expected: nil,
			message:  "-duration must be positive",
		},
		{
			name:     "no workers",
			options:  settings{goarches: "all", output: "", duration: time.Second, seed: 1, workers: 0},
			expected: nil,
			message:  "-workers must be between 1 and 256",
		},
		{
			name:     "too many workers",
			options:  settings{goarches: "all", output: "", duration: time.Second, seed: 1, workers: maximumWorkers + 1},
			expected: nil,
			message:  "-workers must be between 1 and 256",
		},
		{
			name:     "no findings directory",
			options:  settings{goarches: "all", output: "", duration: time.Second, seed: 1, workers: 1},
			expected: nil,
			message:  "-out is required",
		},
		{
			name:     "unknown architecture",
			options:  settings{goarches: "amd64,vax", output: "", duration: time.Second, seed: 1, workers: 1},
			expected: nil,
			message:  `unknown architecture "vax"`,
		},
		{
			name:     "empty architecture",
			options:  settings{goarches: "", output: "", duration: time.Second, seed: 1, workers: 1},
			expected: nil,
			message:  `unknown architecture ""`,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, err := testCase.options.validate()
			if testCase.message != "" {
				require.ErrorIs(t, err, errUsage)
				assert.Contains(t, err.Error(), testCase.message)
				assert.Nil(t, actual)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestRunRejectsInvalidSettings(t *testing.T) {
	t.Parallel()

	_, err := run(t.Context(), settings{goarches: "vax", output: t.TempDir(), duration: time.Second, seed: 1, workers: 1})
	require.ErrorIs(t, err, errUsage)
}

func TestWriteEmptyHeader(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	require.NoError(t, writeEmptyHeader(directory))
	content, err := os.ReadFile(filepath.Join(directory, "go_asm.h"))
	require.NoError(t, err)
	assert.Empty(t, content)

	notDirectory := filepath.Join(directory, "file")
	require.NoError(t, os.WriteFile(notDirectory, nil, 0o600))
	err = writeEmptyHeader(notDirectory)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast-fuzz:")

	occupied := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(occupied, "go_asm.h"), 0o750))
	require.Error(t, writeEmptyHeader(occupied))
}

func TestNewRunners(t *testing.T) {
	t.Parallel()

	environment := corpus.Environment{Oracle: nil, IncludeDirectories: nil}

	runners, err := newRunners([]string{"amd64", "arm64"}, environment, t.TempDir())
	require.NoError(t, err)
	assert.Len(t, runners, 2)
	require.NoError(t, closeRunners(runners))

	runners, err = newRunners([]string{"amd64", "vax"}, environment, t.TempDir())
	require.Error(t, err)
	assert.Nil(t, runners)

	notDirectory := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(notDirectory, nil, 0o600))
	runners, err = newRunners([]string{"amd64"}, environment, notDirectory)
	require.Error(t, err)
	assert.Nil(t, runners)

	require.NoError(t, closeRunners(nil))
}

func TestRunCampaign(t *testing.T) {
	if testing.Short() {
		t.Skip("a campaign needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	t.Setenv("TMPDIR", t.TempDir())

	output := t.TempDir()
	result, err := run(t.Context(), settings{goarches: "amd64,arm64", output: output, duration: 2 * time.Second, seed: 1, workers: 2})
	assert.Positive(t, result.cases, "the campaign's time goes to fuzzing")
	if err != nil {
		require.ErrorIs(t, err, errFindings)
		entries, readError := os.ReadDir(output)
		require.NoError(t, readError)
		assert.NotEmpty(t, entries)
	}
	scratch, err := os.ReadDir(os.Getenv("TMPDIR"))
	require.NoError(t, err)
	assert.Empty(t, scratch)
}

func TestRunCancelled(t *testing.T) {
	if testing.Short() {
		t.Skip("a campaign needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	t.Setenv("TMPDIR", t.TempDir())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	output := t.TempDir()
	result, err := run(ctx, settings{goarches: "amd64", output: output, duration: time.Minute, seed: 1, workers: 1})
	require.NoError(t, err)
	assert.Zero(t, result.cases)
	entries, readError := os.ReadDir(output)
	require.NoError(t, readError)
	assert.Empty(t, entries)
}

func TestWorkSetupFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("a worker needs a Go toolchain build")
	}
	toolchain, err := goasm.Detect(t.Context())
	if err != nil {
		t.Skip(err)
	}
	t.Parallel()

	var counts statistics
	var next atomic.Uint64
	oracles, err := startOracles(t.Context(), 1)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, closeOracles(t.Context(), oracles)) })

	scratchFile := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(scratchFile, nil, 0o600))
	blocked := &campaign{counts: &counts, next: &next, toolchain: toolchain, scratch: scratchFile, output: t.TempDir(), selected: []string{"amd64"}}
	err = blocked.work(t.Context(), 0, oracles[0])
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast-fuzz:")

	unknown := &campaign{counts: &counts, next: &next, toolchain: toolchain, scratch: t.TempDir(), output: t.TempDir(), selected: []string{"vax"}}
	require.Error(t, unknown.work(t.Context(), 0, oracles[0]))
	assert.Zero(t, counts.cases.Load())
}

func TestParseSettings(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		arguments []string
		expected  settings
		failure   bool
	}{
		{
			name:      "every flag",
			arguments: []string{"-arch", "amd64,wasm", "-duration", "3s", "-seed", "9", "-workers", "2", "-out", "found"},
			expected:  settings{goarches: "amd64,wasm", duration: 3 * time.Second, seed: 9, workers: 2, output: "found"},
			failure:   false,
		},
		{name: "unknown flag", arguments: []string{"-bogus"}, expected: settings{}, failure: true},
		{name: "malformed duration", arguments: []string{"-duration", "soon"}, expected: settings{}, failure: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, err := parseSettings(testCase.arguments)
			if testCase.failure {
				require.ErrorIs(t, err, errUsage)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestParseAndRunRejectsInvalidSettings(t *testing.T) {
	t.Parallel()

	err := parseAndRun(t.Context(), []string{"-workers", "0"})
	require.ErrorIs(t, err, errUsage)
	assert.NotErrorIs(t, err, errFlags, "a setting the flag package accepted is reported by exitCode")
	require.ErrorIs(t, parseAndRun(t.Context(), []string{"-bogus"}), errFlags)
	require.NoError(t, parseAndRun(t.Context(), []string{"-h"}), "help is not a failure")
	require.NoError(t, parseAndRun(t.Context(), []string{"triage", "-h"}), "help is not a failure")
}

func TestParseSettingsDefaultsWorkersToTheProcessors(t *testing.T) {
	t.Parallel()

	actual, err := parseSettings(nil)
	require.NoError(t, err)
	assert.Equal(t, min(runtime.NumCPU(), maximumWorkers), actual.workers)
	assert.Equal(t, defaultFindingsDirectory(), actual.output)
}

func TestDefaultFindingsDirectoryIsUnderTheUserCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", t.TempDir())
	assert.Equal(t, filepath.Join(cache, "asmast-fuzz", "findings"), defaultFindingsDirectory())

	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	assert.Empty(t, defaultFindingsDirectory(), "no cache directory means -out is required")
	_, err := parseSettings(nil)
	require.NoError(t, err)
	require.ErrorIs(t, runTriage(nil, &bytes.Buffer{}, &bytes.Buffer{}), errNoFindingsDirectory)
}

func TestExitCode(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 0, exitCode(nil))
	assert.Equal(t, 1, exitCode(fmt.Errorf("campaign: %w", errFindings)))
	assert.Equal(t, 2, exitCode(errUsage))
	assert.Equal(t, 2, exitCode(fmt.Errorf("%w: flag provided but not defined: -bogus", errFlags)))
}

func TestStartOraclesStopsWhenCancelled(t *testing.T) {
	if testing.Short() {
		t.Skip("an oracle needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	t.Parallel()

	oracles, err := startOracles(t.Context(), 2)
	require.NoError(t, err)
	assert.Len(t, oracles, 2)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, closeOracles(cancelled, oracles), "closing ignores the caller's cancellation")
	require.NoError(t, closeOracles(t.Context(), nil))
}
