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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/internal/conformance"
	"piko.sh/asmast/preprocess"
)

const fuzzMaximumBytes = 4096

func addCorpusSeeds(f *testing.F) {
	f.Helper()
	goroot := os.Getenv("GOROOT")
	if goroot == "" {
		return
	}
	paths, err := filepath.Glob(filepath.Join(goroot, "src", "cmd", "asm", "internal", "asm", "testdata", "*.s"))
	if err != nil {
		return
	}
	for _, path := range paths {
		content, readError := os.ReadFile(path)
		if readError == nil && len(content) <= fuzzMaximumBytes {
			f.Add(byte(0), content)
		}
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"", "MOVQ AX, BX\n", "TEXT ·f(SB), 4, $0-8\n\tRET\n", "loop: JMP loop\n", "VADD V1.S4, V2.S4, V3.S4\n",
		"MOVM.IA [R0,R2-R4], (R1)\n", "\tBlock\n\tBrIf $0\n\tEnd\n", "#define A(x) x\n\tA(NOP)\n", "DATA x<>+0(SB)/8, $1\n",
		"MOVQ $(1<<63>>2), AX\n", "ADD R1.UXTW<<2, R2\n", "ZLD1D (R6<<3)(R14), [Z0.D], P0.Z\n", "RET", "(\n",
	}
	for _, seed := range seeds {
		f.Add(byte(0), []byte(seed))
	}
	addCorpusSeeds(f)
	supported := architectures.Supported()
	f.Fuzz(func(t *testing.T, selector byte, data []byte) {
		if len(data) > fuzzMaximumBytes {
			return
		}
		goarch := supported[int(selector)%len(supported)]
		architecture, err := architectures.New(goarch)
		require.NoError(t, err)
		for _, mode := range [][]asmast.Option{nil, {asmast.WithTolerant()}} {
			options := append([]asmast.Option{asmast.WithGOARCH(goarch), asmast.WithMaximumTokens(1 << 16), asmast.WithOpener(preprocess.MapOpener{})}, mode...)
			file, parseError := asmast.ParseFile(t.Context(), "fuzz.s", data, options...)
			require.NoError(t, parseError)
			reparse := func(content []byte) (*ast.File, error) {
				return asmast.ParseFile(t.Context(), "fuzz.s", content, options...)
			}
			require.NoError(t, conformance.Check(file, architecture.Rules().Tables, reparse), goarch)
		}
	})
}
