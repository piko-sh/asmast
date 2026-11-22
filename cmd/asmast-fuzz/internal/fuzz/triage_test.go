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

package fuzz_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/cmd/asmast-fuzz/internal/fuzz"
)

func TestTriageGroupsFindingsBySignatureLargestFirst(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	writeFinding(t, directory, "arm64", "aaaa", "\tRET\n\tRET\n", "seed 7\nline 1: extra error: fuzz_arm64.s [parse] bad\n")
	writeFinding(t, directory, "amd64", "bbbb", "\tRET\n", "seed 8\nline 4: extra error: fuzz_amd64.s [parse] bad\n")
	writeFinding(t, directory, "wasm", "cccc", "\tEnd\n", "seed 9\nline 2: missing error: fuzz_wasm.s [pseudo] other\n")

	groups, err := fuzz.Triage(directory)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	assert.Equal(t, "line N: extra error: FILE [parse] bad", groups[0].Signature)
	require.Len(t, groups[0].Findings, 2)
	assert.Equal(t, "amd64", groups[0].Findings[0].GOARCH, "shortest source first")
	assert.Equal(t, "8", groups[0].Findings[0].Seed)
	assert.Equal(t, []string{"line 4: extra error: fuzz_amd64.s [parse] bad"}, groups[0].Findings[0].Mismatches)
	assert.Len(t, groups[1].Findings, 1)
}

func TestReadSavedAcceptsAFindingWithoutADescription(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	writeFinding(t, directory, "386", "dddd", "\tRET\n", "")
	require.NoError(t, os.Remove(filepath.Join(directory, "386", "dddd.txt")))

	saved, err := fuzz.ReadSaved(filepath.Join(directory, "386", "dddd.s"))
	require.NoError(t, err)
	assert.Equal(t, "386", saved.GOARCH)
	assert.Empty(t, saved.Seed)
	assert.Empty(t, saved.Mismatches)
}

func TestReadSavedRejectsAMissingSource(t *testing.T) {
	t.Parallel()

	_, err := fuzz.ReadSaved(filepath.Join(t.TempDir(), "amd64", "missing.s"))
	require.ErrorIs(t, err, fuzz.ErrInvalidFinding)
}

func TestReadSavedRejectsAnUnsupportedArchitectureDirectory(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	writeFinding(t, directory, "vax", "eeee", "\tRET\n", "seed 1\n")

	_, err := fuzz.ReadSaved(filepath.Join(directory, "vax", "eeee.s"))
	require.ErrorIs(t, err, fuzz.ErrInvalidFinding)
	assert.Contains(t, err.Error(), `"vax"`)
	_, err = fuzz.Triage(directory)
	require.ErrorIs(t, err, fuzz.ErrInvalidFinding)
}

func writeFinding(t *testing.T, directory, goarch, name, source, description string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(directory, goarch), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(directory, goarch, name+".s"), []byte(source), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, goarch, name+".txt"), []byte(description), 0o600))
}
