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

package preprocess

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/safedisk"
)

func TestRootedOpenerTriesTheNextRootWhenOneCannotBeOpened(t *testing.T) {
	t.Parallel()

	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	require.NoError(t, os.Mkdir(inner, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(inner, "a.h"), []byte("A"), 0o600))
	opener, err := NewRootedOpener(inner, outer)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })
	reason := errors.New("root refused by the test")
	opener.sandboxes[inner] = rootSandbox{sandbox: nil, err: reason}

	content, err := opener.OpenInclude(t.Context(), filepath.Join(inner, "a.h"), 0)
	require.NoError(t, err)
	assert.Equal(t, "A", string(content))

	only, err := NewRootedOpener(inner)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, only.Close()) })
	only.sandboxes[inner] = rootSandbox{sandbox: nil, err: reason}
	_, err = only.OpenInclude(t.Context(), filepath.Join(inner, "a.h"), 0)
	require.ErrorIs(t, err, ErrIncludeNotFound)
	require.ErrorIs(t, err, errUnavailableRoot)
	require.ErrorIs(t, err, reason)
}

func TestRootedOpenerCloseReportsEverySandboxFailure(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	opener, err := NewRootedOpener(root)
	require.NoError(t, err)
	failure := errors.New("close refused by the test")
	sandbox := safedisk.NewMockSandbox(root, safedisk.ModeReadOnly)
	sandbox.CloseErr = failure
	opener.sandboxes[root] = rootSandbox{sandbox: sandbox, err: nil}

	err = opener.Close()
	require.ErrorIs(t, err, failure)
	assert.Contains(t, err.Error(), "closing include root "+root)
	require.NoError(t, opener.Close(), "a second Close does nothing")
}

func TestRootedOpenerStoreKeepsTheFirstOutcome(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	opener, err := NewRootedOpener(root)
	require.NoError(t, err)
	first := rootSandbox{sandbox: safedisk.NewMockSandbox(root, safedisk.ModeReadOnly), err: nil}
	second := rootSandbox{sandbox: safedisk.NewMockSandbox(root, safedisk.ModeReadOnly), err: nil}

	stored, kept, closed := opener.store(root, first)
	assert.True(t, kept)
	assert.False(t, closed)
	assert.Same(t, first.sandbox, stored.sandbox)
	stored, kept, closed = opener.store(root, second)
	assert.False(t, kept, "the loser is left for the caller to close")
	assert.False(t, closed)
	assert.Same(t, first.sandbox, stored.sandbox)

	require.NoError(t, opener.Close())
	_, kept, closed = opener.store(root, second)
	assert.False(t, kept)
	assert.True(t, closed)
	_, err = opener.sandbox(root)
	require.ErrorIs(t, err, errOpenerClosed)
}
