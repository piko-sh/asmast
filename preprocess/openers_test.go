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
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/preprocess"
	"piko.sh/safedisk"
)

type stubInfo struct {
	mode fs.FileMode
}

func (stubInfo) Name() string { return "x.h" }

func (stubInfo) Size() int64 { return 0 }

func (i stubInfo) Mode() fs.FileMode { return i.mode }

func (stubInfo) ModTime() time.Time { return time.Time{} }

func (i stubInfo) IsDir() bool { return i.mode.IsDir() }

func (stubInfo) Sys() any { return nil }

type stubFile struct {
	statError  error
	readError  error
	closeError error
	reader     io.Reader
	mode       fs.FileMode
}

func (f *stubFile) Stat() (fs.FileInfo, error) {
	if f.statError != nil {
		return nil, f.statError
	}
	return stubInfo{mode: f.mode}, nil
}

func (f *stubFile) Read(buffer []byte) (int, error) {
	if f.readError != nil {
		return 0, f.readError
	}
	return f.reader.Read(buffer)
}

func (f *stubFile) Close() error {
	return f.closeError
}

type stubFS struct {
	file *stubFile
}

func (s stubFS) Open(string) (fs.File, error) {
	return s.file, nil
}

func (stubFS) Stat(string) (fs.FileInfo, error) {
	return stubInfo{mode: 0}, nil
}

func TestFSOpenerChecksTheOpenFileAndReportsEveryFailure(t *testing.T) {
	t.Parallel()

	statFailure := errors.New("stat refused by the test")
	readFailure := errors.New("read refused by the test")
	closeFailure := errors.New("close refused by the test")
	testCases := []struct {
		file     *stubFile
		sentinel error
		name     string
		message  string
	}{
		{name: "a pipe swapped in after the check", file: &stubFile{mode: fs.ModeNamedPipe}, sentinel: preprocess.ErrIncludeNotFound, message: "not a regular file"},
		{name: "the open file cannot be described", file: &stubFile{statError: statFailure}, sentinel: statFailure, message: "stat refused"},
		{name: "the read fails", file: &stubFile{readError: readFailure}, sentinel: readFailure, message: "read refused"},
		{name: "the close fails", file: &stubFile{reader: strings.NewReader("A"), closeError: closeFailure}, sentinel: closeFailure, message: "preprocess: closing x.h"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, err := preprocess.FSOpener{FS: stubFS{file: testCase.file}}.OpenInclude(t.Context(), "x.h", 0)
			require.ErrorIs(t, err, testCase.sentinel)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestSandboxOpenerConfinesIncludesToItsRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "inside.h"), []byte("#define INSIDE 1\n"), 0o600))
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.h"), []byte("#define SECRET 1\n"), 0o600))
	sandbox, err := safedisk.NewSandbox(root, safedisk.ModeReadOnly)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sandbox.Close()) })
	opener := preprocess.SandboxOpener{Sandbox: sandbox}

	content, err := opener.OpenInclude(t.Context(), "inside.h", 0)
	require.NoError(t, err)
	assert.Contains(t, string(content), "INSIDE")
	_, err = opener.OpenInclude(t.Context(), filepath.Join(root, "inside.h"), 0)
	require.NoError(t, err, "an absolute path under the root is accepted")
	_, err = opener.OpenInclude(t.Context(), filepath.Join(outside, "secret.h"), 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	relative, err := filepath.Rel(root, filepath.Join(outside, "secret.h"))
	require.NoError(t, err)
	_, err = opener.OpenInclude(t.Context(), relative, 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	_, err = opener.OpenInclude(t.Context(), "inside.h", 4)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)
	_, err = preprocess.SandboxOpener{Sandbox: nil}.OpenInclude(t.Context(), "inside.h", 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
}

func TestOpenersRespectTheirLimits(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "x.h")
	require.NoError(t, os.WriteFile(path, []byte("0123456789"), 0o600))

	content, err := preprocess.OSOpener{}.OpenInclude(t.Context(), path, 10)
	require.NoError(t, err)
	assert.Len(t, content, 10)
	_, err = preprocess.OSOpener{}.OpenInclude(t.Context(), path, 9)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)
	_, err = preprocess.OSOpener{}.OpenInclude(t.Context(), filepath.Join(directory, "missing.h"), 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)

	fsOpener := preprocess.FSOpener{FS: os.DirFS(directory)}
	_, err = fsOpener.OpenInclude(t.Context(), "x.h", 9)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)
	_, err = fsOpener.OpenInclude(t.Context(), "../escape.h", 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	_, err = preprocess.FSOpener{FS: nil}.OpenInclude(t.Context(), "x.h", 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)

	_, err = preprocess.MapOpener{"x.h": []byte("0123456789")}.OpenInclude(t.Context(), "x.h", 5)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)

	chain := preprocess.ChainOpener{nil, preprocess.MapOpener{}, preprocess.MapOpener{"x.h": []byte("big")}}
	content, err = chain.OpenInclude(t.Context(), "x.h", 0)
	require.NoError(t, err)
	assert.Equal(t, "big", string(content))
	_, err = preprocess.ChainOpener{preprocess.MapOpener{"x.h": []byte("big")}, preprocess.MapOpener{"x.h": []byte("b")}}.OpenInclude(t.Context(), "x.h", 2)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge, "a file that is too large stops the search")

	_, err = fsOpener.OpenInclude(t.Context(), "/x.h", 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
	_, err = fsOpener.OpenInclude(t.Context(), ".", 0)
	require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
}

func TestOpenersStopWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.h"), []byte("A"), 0o600))
	rooted, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, rooted.Close()) })
	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)

	for name, opener := range map[string]preprocess.IncludeOpener{
		"rooted": rooted,
		"os":     preprocess.OSOpener{},
		"fs":     preprocess.FSOpener{FS: os.DirFS(root)},
		"map":    preprocess.MapOpener{"a.h": []byte("A")},
		"chain":  preprocess.ChainOpener{preprocess.MapOpener{"a.h": []byte("A")}},
	} {
		_, err := opener.OpenInclude(ctx, filepath.Join(root, "a.h"), 0)
		require.ErrorIs(t, err, cause, name)
	}
}
