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

package resolve_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/resolve"
)

const source = `#include "textflag.h"

DATA masks<>+0(SB)/8, $0xff
DATA masks<>+8(SB)/8, $0xff00
GLOBL masks<>(SB), RODATA|NOPTR, $16

// func add(a, b int64) int64
TEXT ·add(SB), NOSPLIT, $0-24
	MOVQ a+0(FP), AX
	MOVQ b+8(FP), BX
loop:
	ADDQ BX, AX
	JNE loop
	MOVQ masks<>+8(SB), CX
	CALL runtime·memmove(SB)
	MOVQ AX, ret+16(FP)
	RET

TEXT ·nop(SB), NOSPLIT|NOFRAME, $0
	RET
`

func TestResolve(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "add_amd64.s", []byte(source), asmast.WithPackagePath("example.com/add"))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	program := resolve.Resolve(file)

	require.Len(t, program.Functions, 2)
	add := program.Function("example.com/add.add")
	require.NotNil(t, add)
	assert.Equal(t, "example.com/add", add.Symbol.PackagePath())
	assert.Equal(t, "add", add.Symbol.LocalName())
	assert.Equal(t, int64(0), add.FrameSize)
	assert.Equal(t, int64(24), add.ArgumentSize)
	assert.Equal(t, []string{"NOSPLIT"}, add.FlagNames)
	assert.True(t, add.HasFlag("NOSPLIT"))
	assert.False(t, add.HasFlag("NOFRAME"))
	assert.Contains(t, add.Labels, "loop")
	assert.Len(t, add.Instructions(), 8)

	var frames []string
	for _, reference := range add.FrameReferences {
		frames = append(frames, reference.Name)
	}
	assert.Equal(t, []string{"a", "b", "ret"}, frames)

	var symbols []string
	for _, reference := range add.References {
		symbols = append(symbols, reference.Symbol.Qualified)
	}
	assert.Equal(t, []string{"masks", "runtime.memmove"}, symbols)

	nop := program.Function("example.com/add.nop")
	require.NotNil(t, nop)
	assert.Equal(t, ast.ArgumentSizeUnknown, nop.ArgumentSize)
	assert.Equal(t, []string{"NOSPLIT", "NOFRAME"}, nop.FlagNames)

	require.Len(t, program.Data, 1)
	masks := program.Data[0]
	assert.True(t, masks.Symbol.Static)
	assert.Equal(t, int64(16), masks.Size)
	assert.Len(t, masks.Data, 2)
	assert.Equal(t, []string{"RODATA", "NOPTR"}, masks.FlagNames)
}

func TestTextFlags(t *testing.T) {
	t.Parallel()

	flags, err := resolve.TextFlags()
	require.NoError(t, err)
	assert.Equal(t, int64(4), flags["NOSPLIT"])
	assert.Equal(t, int64(512), flags["NOFRAME"])
}

func TestBadTextEndsTheFunction(t *testing.T) {
	t.Parallel()

	const broken = `TEXT ·first(SB), $0-0
	RET

TEXT ·second(SB), notaframe
	MOVQ AX, BX
	RET
`
	file, err := asmast.ParseFile(t.Context(), "broken_amd64.s", []byte(broken), asmast.WithPackagePath("example.com/broken"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	require.Len(t, program.Functions, 1)
	assert.Len(t, program.Functions[0].Instructions(), 1, "the body after the bad TEXT is not first's")
	assert.Len(t, program.BadTexts, 1)
}

func TestDataSymbolFlags(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "add_amd64.s", []byte(source), asmast.WithPackagePath("example.com/add"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	require.Len(t, program.Data, 1)
	assert.True(t, program.Data[0].HasFlag("RODATA"))
	assert.True(t, program.Data[0].HasFlag("NOPTR"))
	assert.False(t, program.Data[0].HasFlag("DUPOK"))
	assert.False(t, program.Data[0].HasFlag("NOSUCHFLAG"))
}

func TestResolveEdgeCases(t *testing.T) {
	t.Parallel()

	assert.Empty(t, resolve.Resolve(nil).Functions)

	flags, err := resolve.TextFlags()
	require.NoError(t, err)
	flags["NOSPLIT"] = 999
	again, err := resolve.TextFlags()
	require.NoError(t, err)
	assert.Equal(t, int64(4), again["NOSPLIT"])

	generic := resolve.Symbol{Name: "main.fn[example.com/pkg.T]", Qualified: "main.fn[example.com/pkg.T]", ABI: "", Static: false}
	assert.Equal(t, "main", generic.PackagePath())
	assert.Equal(t, "fn[example.com/pkg.T]", generic.LocalName())

	nestedGeneric := resolve.Symbol{Name: "a.com/p.fn[b.com/q.T]", Qualified: "a.com/p.fn[b.com/q.T]", ABI: "", Static: false}
	assert.Equal(t, "a.com/p", nestedGeneric.PackagePath())
	assert.Equal(t, "fn[b.com/q.T]", nestedGeneric.LocalName())

	leadingDot := resolve.Symbol{Name: "example.com/.foo", Qualified: "example.com/.foo", ABI: "", Static: false}
	assert.Empty(t, leadingDot.PackagePath())
	assert.Equal(t, "example.com/.foo", leadingDot.LocalName())

	const interleaved = `TEXT ·first(SB), $0-0
	RET
DATA table<>+0(SB)/8, $1
GLOBL table<>(SB), $8
entry:
TEXT ·second(SB), $0-0
	RET
`
	file, err := asmast.ParseFile(t.Context(), "interleaved_amd64.s", []byte(interleaved), asmast.WithPackagePath("example.com/p"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	require.Len(t, program.Functions, 2)
	assert.Len(t, program.Functions[0].Body, 1)
	assert.Empty(t, program.Functions[0].References)
	assert.NotContains(t, program.Functions[0].Labels, "entry")
	assert.Contains(t, program.Functions[1].Labels, "entry")
	assert.Len(t, program.Data, 1)
}
