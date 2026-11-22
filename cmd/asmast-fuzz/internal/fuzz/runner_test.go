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
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/cmd/asmast-fuzz/internal/fuzz"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/goasm"
)

var (
	errCloseTimeout = errors.New("oracle did not close in time")
)

func environment(t *testing.T) corpus.Environment {
	t.Helper()
	if testing.Short() {
		t.Skip("differential fuzzing needs a Go toolchain build")
	}
	toolchain, err := goasm.Detect(t.Context())
	if err != nil {
		t.Skip(err)
	}
	oracle, err := goasm.StartOracle(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeoutCause(context.WithoutCancel(t.Context()), 30*time.Second, errCloseTimeout)
		defer cancel()
		require.NoError(t, oracle.Close(ctx))
	})
	scratch := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(scratch, "go_asm.h"), nil, 0o600))
	return corpus.Environment{Oracle: oracle, IncludeDirectories: []string{scratch, filepath.Join(toolchain.GOROOT, "pkg", "include")}}
}

func TestDifferentialSmoke(t *testing.T) {
	current := environment(t)
	scratch := t.TempDir()
	for _, goarch := range architectures.Supported() {
		runner, err := fuzz.NewRunner(goarch, current, scratch)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, runner.Close()) })
		for seed := uint64(1); seed <= 150; seed++ {
			finding, _, runError := runner.Run(t.Context(), seed)
			require.NoError(t, runError)
			if finding != nil {
				assert.Failf(t, "asmast disagrees with the Go assembler", "%s seed %d: %s\n%s",
					goarch, seed, finding.Mismatches[0], finding.Source())
			}
		}
	}
}
