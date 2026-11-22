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

package preprocess_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/preprocess"
)

func TestRootedOpenerReadsRegularFilesInsideItsRoots(t *testing.T) {
	t.Parallel()

	first, second := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(first, "a.h"), []byte("A"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(second, "b.h"), []byte("B"), 0o600))
	opener, err := preprocess.NewRootedOpener(first, "", second, first)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })

	content, err := opener.OpenInclude(t.Context(), filepath.Join(first, "a.h"), 0)
	require.NoError(t, err)
	assert.Equal(t, "A", string(content))
	content, err = opener.OpenInclude(t.Context(), filepath.Join(second, "b.h"), 0)
	require.NoError(t, err)
	assert.Equal(t, "B", string(content))
	_, err = opener.OpenInclude(t.Context(), filepath.Join(first, "a.h"), 0)
	require.NoError(t, err, "a root's sandbox is reused")
}

func TestRootedOpenerRefusesPathsOutsideItsRoots(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "tree")
	require.NoError(t, os.Mkdir(root, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(parent, "secret.h"), []byte("S"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(parent, "secret.h"), filepath.Join(root, "link.h")))
	opener, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })

	for _, candidate := range []string{
		filepath.Join(root, "..", "secret.h"),
		filepath.Join(parent, "secret.h"),
		filepath.Join(root, "link.h"),
		filepath.Join(root, "missing.h"),
		"/etc/passwd",
	} {
		_, err := opener.OpenInclude(t.Context(), candidate, 0)
		require.ErrorIs(t, err, preprocess.ErrIncludeNotFound, candidate)
	}
}

func TestRootedOpenerRefusesDirectoriesAndHonoursTheLimit(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "directory.h"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "big.h"), []byte("0123456789"), 0o600))
	opener, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })

	_, err = opener.OpenInclude(t.Context(), filepath.Join(root, "directory.h"), 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	assert.Contains(t, err.Error(), "not a regular file")
	_, err = opener.OpenInclude(t.Context(), filepath.Join(root, "big.h"), 4)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)
}

func TestRootedOpenerReportsAMissingRootAsNotFound(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "absent")
	opener, err := preprocess.NewRootedOpener(missing)
	require.NoError(t, err, "roots are not opened until used")
	_, err = opener.OpenInclude(t.Context(), filepath.Join(missing, "a.h"), 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	assert.Contains(t, err.Error(), "include root is not an accessible directory")
	assert.Contains(t, err.Error(), "safedisk", "the reason the root could not be opened is kept")
	require.NoError(t, opener.Close())
}

func TestRootedOpenerNeverRootsAtTheFileSystemRoot(t *testing.T) {
	t.Parallel()

	header := filepath.Join(t.TempDir(), "x.h")
	require.NoError(t, os.WriteFile(header, []byte("X"), 0o600))
	volume := filepath.VolumeName(header) + string(filepath.Separator)
	opener, err := preprocess.NewRootedOpener(volume)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })

	_, err = opener.OpenInclude(t.Context(), header, 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	assert.Contains(t, err.Error(), "outside the include roots")
}

func TestRootedOpenerCloseIsIdempotentAndStopsReads(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.h"), []byte("A"), 0o600))
	opener, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	_, err = opener.OpenInclude(t.Context(), filepath.Join(root, "a.h"), 0)
	require.NoError(t, err)
	require.NoError(t, opener.Close())
	require.NoError(t, opener.Close())
	_, err = opener.OpenInclude(t.Context(), filepath.Join(root, "a.h"), 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
}
