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

package include_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/include"
	"piko.sh/asmast/preprocess"
)

func TestOpenerOpenIncludeFound(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		candidate string
		header    string
		limit     int64
	}{
		{name: "textflag without limit", candidate: include.Directory + "/textflag.h", header: "textflag.h", limit: 0},
		{name: "funcdata with negative limit", candidate: include.Directory + "/funcdata.h", header: "funcdata.h", limit: -1},
		{name: "limit equal to size", candidate: include.Directory + "/asm_amd64.h", header: "asm_amd64.h", limit: 631},
		{name: "path is cleaned", candidate: include.Directory + "/sub/../asm_riscv64.h", header: "asm_riscv64.h", limit: 1 << 20},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			content, err := include.Opener{}.OpenInclude(t.Context(), testCase.candidate, testCase.limit)
			require.NoError(t, err)

			expected, err := os.ReadFile("goroot/" + testCase.header)
			require.NoError(t, err)
			assert.Equal(t, expected, content)
		})
	}
}

func TestOpenerOpenIncludeNotFound(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		candidate string
	}{
		{name: "outside the directory", candidate: "textflag.h"},
		{name: "other directory", candidate: "/usr/include/textflag.h"},
		{name: "directory without separator", candidate: include.Directory + "textflag.h"},
		{name: "missing header", candidate: include.Directory + "/missing.h"},
		{name: "escape from the directory", candidate: include.Directory + "/../include.go"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			content, err := include.Opener{}.OpenInclude(t.Context(), testCase.candidate, 0)
			require.ErrorIs(t, err, preprocess.ErrIncludeNotFound)
			assert.NotErrorIs(t, err, preprocess.ErrIncludeTooLarge)
			assert.Nil(t, content)
		})
	}
}

func TestOpenerOpenIncludeTooLarge(t *testing.T) {
	t.Parallel()

	candidate := include.Directory + "/textflag.h"
	content, err := include.Opener{}.OpenInclude(t.Context(), candidate, 10)
	require.ErrorIs(t, err, preprocess.ErrIncludeTooLarge)
	assert.NotErrorIs(t, err, preprocess.ErrIncludeNotFound)
	assert.Contains(t, err.Error(), candidate)
	assert.Nil(t, content)
}

func TestReadReturnsABundledHeader(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		header   string
		contains string
	}{
		{name: "textflag", header: "textflag.h", contains: "#define NOSPLIT"},
		{name: "funcdata", header: "funcdata.h", contains: "#define FUNCDATA_ArgsPointerMaps"},
		{name: "amd64", header: "asm_amd64.h", contains: "#define"},
		{name: "ppc64x", header: "asm_ppc64x.h", contains: "#define"},
		{name: "riscv64", header: "asm_riscv64.h", contains: "#define"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			content, err := include.Read(testCase.header)
			require.NoError(t, err)
			assert.Contains(t, string(content), testCase.contains)
		})
	}
}

func TestReadRejectsAnUnknownHeader(t *testing.T) {
	t.Parallel()

	content, err := include.Read("missing.h")
	require.Error(t, err)
	assert.Nil(t, content)
}

func TestOpenerStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	_, err := include.Opener{}.OpenInclude(ctx, include.Directory+"/textflag.h", 0)
	require.ErrorIs(t, err, cause)
}
