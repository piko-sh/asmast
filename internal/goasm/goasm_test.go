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

package goasm_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	errCloseTimeout = errors.New("oracle did not close in time")
)

func oracle(t *testing.T) *goasm.Oracle {
	t.Helper()
	if testing.Short() {
		t.Skip("oracle needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	started, err := goasm.StartOracle(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeoutCause(context.WithoutCancel(t.Context()), closeTimeout, errCloseTimeout)
		defer cancel()
		require.NoError(t, started.Close(ctx))
	})
	return started
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.s")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestDetectCaches(t *testing.T) {
	first, err := goasm.Detect(t.Context())
	if err != nil {
		t.Skip(err)
	}
	assert.NotEmpty(t, first.GoCommand)
	assert.True(t, strings.HasPrefix(first.Version, "go"), first.Version)
	_, statError := os.Stat(filepath.Join(first.GOROOT, "src", "cmd", "asm"))
	require.NoError(t, statError)

	t.Setenv("PATH", t.TempDir())
	second, err := goasm.Detect(t.Context())
	require.NoError(t, err)
	assert.Equal(t, first, second)
}
