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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourcePackages(t *testing.T) {
	t.Parallel()

	goroot := t.TempDir()
	for _, directory := range []string{"fmt", "cmd/asm/internal", "cmd/asm/testdata/deep", ".git/objects", "net/http"} {
		require.NoError(t, os.MkdirAll(filepath.Join(goroot, "src", filepath.FromSlash(directory)), 0o750))
	}
	require.NoError(t, os.WriteFile(filepath.Join(goroot, "src", "fmt", "print.go"), nil, 0o600))
	toolchain := Toolchain{GoCommand: "go", GOROOT: goroot, Version: "go0.0"}

	packages, err := toolchain.sourcePackages()
	require.NoError(t, err)
	assert.Equal(t, []string{"cmd", "cmd/asm", "cmd/asm/internal", "fmt", "net", "net/http"}, packages)
}

func TestSourcePackagesMissingRoot(t *testing.T) {
	t.Parallel()

	toolchain := Toolchain{GoCommand: "go", GOROOT: filepath.Join(t.TempDir(), "absent"), Version: "go0.0"}
	_, err := toolchain.sourcePackages()
	require.ErrorIs(t, err, errBuild)
	assert.Contains(t, err.Error(), "walking GOROOT/src")
}

func TestOutput(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	toolchain := Toolchain{
		GoCommand: writeExecutable(t, directory, "go", "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$*\" \"$GOWORK\" \"$GOFLAGS\"\n"),
		GOROOT:    directory,
		Version:   "go0.0",
	}
	output, err := toolchain.output(t.Context(), "tool", "dist", "list")
	require.NoError(t, err)
	assert.Equal(t, "tool dist list|off|\n", output)

	failing := Toolchain{GoCommand: writeExecutable(t, t.TempDir(), "go", "#!/bin/sh\necho oops >&2\nexit 3\n"), GOROOT: directory, Version: "go0.0"}
	_, err = failing.output(t.Context(), "env", "GOROOT")
	require.ErrorIs(t, err, errBuild)
	assert.Contains(t, err.Error(), "go env GOROOT")
	assert.Contains(t, err.Error(), "oops")
}
