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
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/cmd/asmast-fuzz/internal/fuzz"
	"piko.sh/asmast/internal/snippets"
)

func TestRunTriageReportsGroups(t *testing.T) {
	t.Parallel()

	findings := t.TempDir()
	saveTestFinding(t, findings, "arm64", "aaaa", "\tRET\n", "seed 3\nline 1: extra error: fuzz_arm64.s [parse] bad\n")
	var output, errorOutput bytes.Buffer
	require.NoError(t, runTriage([]string{"-out", findings}, &output, &errorOutput))
	assert.Contains(t, output.String(), "1  line N: extra error: FILE [parse] bad")
	assert.Contains(t, output.String(), "1 groups")
	assert.Empty(t, errorOutput.String())
}

func TestFlagErrorsAndUsageGoToTheErrorOutput(t *testing.T) {
	t.Parallel()

	var output, errorOutput bytes.Buffer
	require.ErrorIs(t, runTriage([]string{"-bogus"}, &output, &errorOutput), errFlags)
	assert.Empty(t, output.String())
	assert.Contains(t, errorOutput.String(), "flag provided but not defined: -bogus")

	output.Reset()
	errorOutput.Reset()
	require.ErrorIs(t, runPromote(t.Context(), []string{"-h"}, &output, &errorOutput), flag.ErrHelp)
	assert.Empty(t, output.String())
	assert.Contains(t, errorOutput.String(), "-slug")
}

func TestRunPromoteWritesAKnownBugSnippet(t *testing.T) {
	t.Parallel()

	findings, suite := t.TempDir(), t.TempDir()
	finding := saveTestFinding(t, findings, "arm64", "aaaa", "\tRET\n", "seed 3\nline 1: extra error: fuzz_arm64.s [parse] bad\n")
	var output bytes.Buffer
	arguments := []string{"-slug", "parse_arm64_return", "-description", "A return parses.", "-suite", suite, finding}
	require.NoError(t, runPromote(t.Context(), arguments, &output, &bytes.Buffer{}))
	assert.Equal(t, filepath.Join(suite, "0001_parse_arm64_return")+"\n", output.String())

	loaded, err := snippets.Load(suite)
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	assert.Equal(t, snippets.Spec{
		Description: "A return parses.",
		GOARCH:      "arm64",
		Origin:      "differential fuzzer, arm64 seed 3",
		KnownBug:    "fuzz finding not yet fixed: line 1: extra error: fuzz_arm64.s [parse] bad",
	}, loaded[0].Spec)
}

func TestRunPromotePrintsATableRow(t *testing.T) {
	t.Parallel()

	finding := saveTestFinding(t, t.TempDir(), "amd64", "bbbb", "\tRET\n", "seed 4\n")
	var output bytes.Buffer
	require.NoError(t, runPromote(t.Context(), []string{"-as", "table", "-slug", "parse_amd64_return", finding}, &output, &bytes.Buffer{}))
	want := "diagnostics:\nstatements:\nL1 \tRET\ntokens:\nL1 \"RET\"\n"
	assert.Equal(t, "{\n\tname:   \"parse_amd64_return\",\n\tgoarch: \"amd64\",\n\tsource: `\tRET\n`,\n\twant:   `"+want+"`,\n},\n", output.String())
}

func TestTableRowQuotesTextHoldingABackquote(t *testing.T) {
	t.Parallel()

	row := tableRow("a", fuzz.Saved{Path: "", GOARCH: "amd64", Seed: "", Source: []byte("x`y\n"), Mismatches: nil}, "r`s\n")
	assert.Contains(t, row, "source: \"x`y\\n\",")
	assert.Contains(t, row, "want:   \"r`s\\n\",")
}

func TestDefaultSuiteDirectoryIsInTheModule(t *testing.T) {
	t.Parallel()

	suite := defaultSuiteDirectory()
	require.NotEmpty(t, suite)
	_, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(suite))), "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("internal", "snippets", "testdata"), filepath.Join(filepath.Base(filepath.Dir(filepath.Dir(suite))), filepath.Base(filepath.Dir(suite)), filepath.Base(suite)))
}

func TestRunPromoteRejectsBadArguments(t *testing.T) {
	t.Parallel()

	finding := saveTestFinding(t, t.TempDir(), "wasm", "bbbb", "\tEnd\n", "seed 4\n")
	for name, arguments := range map[string][]string{
		"no slug":        {finding},
		"no finding":     {"-slug", "a"},
		"no description": {"-slug", "a", finding},
		"unknown form":   {"-as", "golden", "-slug", "a", finding},
		"unknown flag":   {"-bogus"},
		"no suite":       {"-slug", "a", "-description", "d", "-suite", "", finding},
	} {
		require.ErrorIs(t, runPromote(t.Context(), arguments, &bytes.Buffer{}, &bytes.Buffer{}), errUsage, name)
	}
}

func saveTestFinding(t *testing.T, directory, goarch, name, source, description string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(directory, goarch), 0o750))
	path := filepath.Join(directory, goarch, name+".s")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, goarch, name+".txt"), []byte(description), 0o600))
	return path
}
