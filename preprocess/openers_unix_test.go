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

//go:build unix

package preprocess_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/preprocess"
)

func TestOpenersRefuseAPipeWithoutBlocking(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	pipe := filepath.Join(root, "pipe.h")
	require.NoError(t, syscall.Mkfifo(pipe, 0o600))
	rooted, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, rooted.Close()) })

	for name, opener := range map[string]preprocess.IncludeOpener{"rooted": rooted, "os": preprocess.OSOpener{}, "fs": preprocess.FSOpener{FS: os.DirFS(root)}} {
		candidate := pipe
		if name == "fs" {
			candidate = "pipe.h"
		}
		_, err := opener.OpenInclude(t.Context(), candidate, 0)
		require.ErrorIs(t, err, preprocess.ErrIncludeNotFound, name)
	}
}
