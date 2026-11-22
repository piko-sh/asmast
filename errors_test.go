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

package asmast_test

import (
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/diag"
)

var (
	errDiskRead  = errors.New("disk read failed")
	errDiskClose = errors.New("disk close failed")
)

type faultyFS struct {
	file *faultyFile
}

func (f faultyFS) Open(string) (fs.File, error) {
	return f.file, nil
}

type faultyFile struct {
	readError  error
	closeError error
	content    []byte
	offset     int
}

func (f *faultyFile) Stat() (fs.FileInfo, error) {
	return regularInfo{}, nil
}

type regularInfo struct{}

func (regularInfo) Name() string       { return "x_amd64.s" }
func (regularInfo) Size() int64        { return 0 }
func (regularInfo) Mode() fs.FileMode  { return 0 }
func (regularInfo) ModTime() time.Time { return time.Time{} }
func (regularInfo) IsDir() bool        { return false }
func (regularInfo) Sys() any           { return nil }

func (f *faultyFile) Read(buffer []byte) (int, error) {
	if f.readError != nil {
		return 0, f.readError
	}
	if f.offset >= len(f.content) {
		return 0, io.EOF
	}
	count := copy(buffer, f.content[f.offset:])
	f.offset += count
	return count, nil
}

func (f *faultyFile) Close() error {
	return f.closeError
}

func TestParseFSErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		fsys      fs.FS
		sentinel  error
		cause     error
		name      string
		options   []asmast.Option
		notReadOf bool
	}{
		{name: "missing file", fsys: fstest.MapFS{}, options: nil, sentinel: asmast.ErrRead, cause: fs.ErrNotExist, notReadOf: false},
		{
			name:      "read failure",
			fsys:      faultyFS{file: &faultyFile{readError: errDiskRead, closeError: nil, content: nil, offset: 0}},
			options:   nil,
			sentinel:  asmast.ErrRead,
			cause:     errDiskRead,
			notReadOf: false,
		},
		{
			name:      "close failure",
			fsys:      faultyFS{file: &faultyFile{readError: nil, closeError: errDiskClose, content: []byte("\tNOP\n"), offset: 0}},
			options:   nil,
			sentinel:  asmast.ErrRead,
			cause:     errDiskClose,
			notReadOf: false,
		},
		{
			name:      "unlimited read failure",
			fsys:      faultyFS{file: &faultyFile{readError: errDiskRead, closeError: nil, content: nil, offset: 0}},
			options:   []asmast.Option{asmast.WithMaximumFileSize(0)},
			sentinel:  asmast.ErrRead,
			cause:     errDiskRead,
			notReadOf: false,
		},
		{
			name:      "oversize input",
			fsys:      fstest.MapFS{"x_amd64.s": {Data: []byte("\tNOP\n\tNOP\n")}},
			options:   []asmast.Option{asmast.WithMaximumFileSize(4)},
			sentinel:  asmast.ErrInputTooLarge,
			cause:     nil,
			notReadOf: true,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFS(t.Context(), testCase.fsys, "x_amd64.s", testCase.options...)
			require.ErrorIs(t, err, testCase.sentinel)
			assert.Nil(t, file)
			if testCase.cause != nil {
				require.ErrorIs(t, err, testCase.cause)
			}
			if testCase.notReadOf {
				assert.NotErrorIs(t, err, asmast.ErrRead)
				assert.Contains(t, err.Error(), "x_amd64.s is more than 4 bytes")
			}
		})
	}
}

func TestParseFSAtTheSizeLimit(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"x_amd64.s": {Data: []byte("\tNOP\n")}}
	file, err := asmast.ParseFS(t.Context(), fsys, "x_amd64.s", asmast.WithMaximumFileSize(5))
	require.NoError(t, err)
	assert.Len(t, file.Statements, 1)
}

func TestParseFileErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		sentinel error
		name     string
		file     string
		content  string
		message  string
		options  []asmast.Option
	}{
		{name: "no architecture in the name", file: "plain.s", content: "\tNOP\n", options: nil, sentinel: asmast.ErrNoArchitecture, message: "plain.s"},
		{name: "operating system suffix only", file: "sys_linux.s", content: "\tNOP\n", options: nil, sentinel: asmast.ErrNoArchitecture, message: "sys_linux.s"},
		{name: "unknown architecture suffix", file: "x_vax.s", content: "\tNOP\n", options: nil, sentinel: asmast.ErrNoArchitecture, message: "x_vax.s"},
		{name: "unknown architecture option", file: "x.s", content: "\tNOP\n", options: []asmast.Option{asmast.WithGOARCH("vax")}, sentinel: asmast.ErrInvalidOption, message: "vax"},
		{name: "input too large", file: "x_amd64.s", content: "\tNOP\n", options: []asmast.Option{asmast.WithMaximumFileSize(1)}, sentinel: asmast.ErrInputTooLarge, message: "more than 1"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFile(t.Context(), testCase.file, []byte(testCase.content), testCase.options...)
			require.ErrorIs(t, err, testCase.sentinel)
			assert.Nil(t, file)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestDiagnosticsUnwrapToTheirStageSentinel(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		sentinel error
		name     string
		content  string
		stage    diag.Stage
	}{
		{name: "preprocessor", content: "#define A 1\n#define A 2\n", sentinel: diag.ErrPreprocess, stage: diag.StagePreprocess},
		{name: "parser", content: "\tFROB AX\n", sentinel: diag.ErrParse, stage: diag.StageParse},
		{name: "suffix", content: "\tVADDPD.Q Z1, Z2, Z3\n", sentinel: diag.ErrSuffix, stage: diag.StageSuffix},
		{name: "pseudo instruction", content: "TEXT f(SB), 0, 8\n", sentinel: diag.ErrPseudo, stage: diag.StagePseudo},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte(testCase.content))
			require.NoError(t, err, "problems in the source are diagnostics, not errors")
			joined := file.Diagnostics.Err()
			require.ErrorIs(t, joined, testCase.sentinel)
			assert.Equal(t, testCase.stage, file.Diagnostics.Errors()[0].Stage)
		})
	}
}

func TestSentinelsAreDistinct(t *testing.T) {
	t.Parallel()

	sentinels := []error{asmast.ErrNoArchitecture, asmast.ErrInvalidOption, asmast.ErrInputTooLarge, asmast.ErrRead, asmast.ErrCancelled}
	for index, sentinel := range sentinels {
		assert.Contains(t, sentinel.Error(), "asmast")
		for _, other := range sentinels[index+1:] {
			assert.NotErrorIs(t, sentinel, other)
		}
	}
}

func TestScanWarningsUnwrapToErrScan(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte("\tMOVQ $0x, AX\n"))
	require.NoError(t, err)
	var warning *diag.Diagnostic
	for index := range file.Diagnostics {
		if file.Diagnostics[index].Stage == diag.StageScan {
			warning = &file.Diagnostics[index]
		}
	}
	require.NotNil(t, warning, file.Diagnostics.String())
	assert.Equal(t, diag.SeverityWarning, warning.Severity)
	assert.Equal(t, "hexadecimal literal has no digits", warning.Message)
	require.ErrorIs(t, &diag.Error{Diagnostic: *warning}, diag.ErrScan)
	assert.NotErrorIs(t, file.Diagnostics.Err(), diag.ErrScan, "warnings are not part of the joined error")
}
