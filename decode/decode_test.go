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

package decode_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/decode"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/resolve"
)

func expand(t *testing.T, goarch, source string) []decode.Run {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "f_"+goarch+".s", []byte(source), asmast.WithGOARCH(goarch), asmast.WithPackagePath("example.com/f"))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	program := resolve.Resolve(file)
	require.Len(t, program.Functions, 1)
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	runs, err := decode.Expand(t.Context(), program.Functions[0], architecture.Rules().Tables)
	require.NoError(t, err)
	return runs
}

func texts(run decode.Run) []string {
	var out []string
	for _, decoded := range run.Decoded {
		if decoded.Err != nil {
			out = append(out, "error: "+decoded.Err.Error())
			continue
		}
		out = append(out, decoded.Instruction.Canonical)
	}
	return out
}

func TestARM64WordsDecodeToTheStackAdjustment(t *testing.T) {
	t.Parallel()

	runs := expand(t, "arm64", `TEXT ·add(SB), $0-24
	MOVD a+0(FP), R0
	WORD $0xd10043ff // sub sp, sp, #16
	WORD $0xf90007e0 // str x0, [sp, #8]
	WORD $0x910043ff // add sp, sp, #16
	RET
`)
	require.Len(t, runs, 1)
	assert.Equal(t, 1, runs[0].First)
	require.Len(t, runs[0].Decoded, 3)
	sub := runs[0].Decoded[0]
	require.NoError(t, sub.Err)
	assert.Equal(t, "SUB", sub.Instruction.Canonical, sub.Text)
	assert.Contains(t, sub.Text, "RSP")
	assert.Same(t, runs[0].Directives[0], sub.Origin[0])
	assert.Equal(t, runs[0].Directives[0].Range, sub.Instruction.Range, "the decoded instruction stands at its directive")
	assert.Equal(t, "MOVD", runs[0].Decoded[1].Instruction.Canonical)
	assert.Equal(t, "ADD", runs[0].Decoded[2].Instruction.Canonical)
}

func TestARM64BranchTargets(t *testing.T) {
	t.Parallel()

	runs := expand(t, "arm64", `TEXT ·f(SB), $0-0
	WORD $0xb4000040 // cbz x0, +8
	WORD $0xd503201f // nop
	WORD $0x94000000 // bl 0
	RET
`)
	require.Len(t, runs, 1)
	assert.Equal(t, 8, runs[0].Decoded[0].Target)
	assert.False(t, runs[0].Decoded[0].External)
	assert.Equal(t, "CALL", runs[0].Decoded[2].Instruction.Canonical)
}

func TestAMD64BytesJoinAcrossDirectives(t *testing.T) {
	t.Parallel()

	runs := expand(t, "amd64", `TEXT ·f(SB), $0-0
	BYTE $0x48; BYTE $0x83; BYTE $0xEC; BYTE $0x10
	BYTE $0xE8; BYTE $0; BYTE $0; BYTE $0; BYTE $0
	RET
`)
	require.Len(t, runs, 1)
	assert.Equal(t, []string{"SUBQ", "CALL"}, texts(runs[0]))
	assert.Len(t, runs[0].Decoded[0].Origin, 4)
	assert.Equal(t, 9, runs[0].Decoded[1].Target, "a call to the next instruction")
	assert.False(t, runs[0].Decoded[1].External, "the target is the instruction after the run")
}

func TestAMD64LongIsLittleEndian(t *testing.T) {
	t.Parallel()

	runs := expand(t, "amd64", `TEXT ·f(SB), $0-0
	LONG $0x10ec8348 // subq $16, sp
	RET
`)
	require.Len(t, runs, 1)
	assert.Equal(t, []string{"SUBQ"}, texts(runs[0]))
}

func TestInvalidBytesAreReported(t *testing.T) {
	t.Parallel()

	runs := expand(t, "arm64", `TEXT ·f(SB), $0-0
	WORD $0x00000000
	RET
`)
	require.Len(t, runs, 1)
	require.Len(t, runs[0].Decoded, 1)
	assert.ErrorIs(t, runs[0].Decoded[0].Err, decode.ErrInvalid)
}

func TestNoRawDirectivesNoRuns(t *testing.T) {
	t.Parallel()

	assert.Empty(t, expand(t, "amd64", "TEXT ·f(SB), $0-0\n\tRET\n"))
}

func FuzzExpandNeverPanics(f *testing.F) {
	f.Add(uint32(0xd10043ff), uint32(0x94000000), uint8(0x48))
	f.Add(uint32(0), uint32(0xffffffff), uint8(0xe8))
	f.Fuzz(func(t *testing.T, first, second uint32, prefix uint8) {
		for _, goarch := range []string{"arm64", "arm", "loong64", "ppc64le", "riscv64", "s390x"} {
			source := "TEXT ·f(SB), $0-0\n\tWORD $" + hexLiteral(first) + "\n\tWORD $" + hexLiteral(second) + "\n\tRET\n"
			file, err := asmast.ParseFile(t.Context(), "f_"+goarch+".s", []byte(source), asmast.WithGOARCH(goarch))
			require.NoError(t, err)
			program := resolve.Resolve(file)
			architecture, err := architectures.New(goarch)
			require.NoError(t, err)
			for _, function := range program.Functions {
				_, _ = decode.Expand(t.Context(), function, architecture.Rules().Tables)
			}
		}
		source := "TEXT ·f(SB), $0-0\n\tBYTE $" + hexLiteral(uint32(prefix)) + "\n\tLONG $" + hexLiteral(first) + "\n\tRET\n"
		file, err := asmast.ParseFile(t.Context(), "f_amd64.s", []byte(source), asmast.WithGOARCH("amd64"))
		require.NoError(t, err)
		architecture, err := architectures.New("amd64")
		require.NoError(t, err)
		for _, function := range resolve.Resolve(file).Functions {
			_, _ = decode.Expand(t.Context(), function, architecture.Rules().Tables)
		}
	})
}

func hexLiteral(value uint32) string {
	const digits = "0123456789abcdef"
	out := []byte("0x00000000")
	for index := 9; index >= 2; index-- {
		out[index] = digits[value&0xf]
		value >>= 4
	}
	return string(out)
}

func TestJumpOverEmbeddedData(t *testing.T) {
	t.Parallel()

	runs := expand(t, "amd64", `TEXT ·f(SB), $0-0
	BYTE $0xEB; BYTE $0x03; BYTE $0xF4; BYTE $0x48; BYTE $0xF4
	BYTE $0xC3
`)
	require.Len(t, runs, 1)
	assert.Equal(t, []string{"JMP", "RET"}, texts(runs[0]), "the jumped-over bytes are data")
	assert.Equal(t, 5, runs[0].Decoded[0].Target)
	assert.Equal(t, 5, runs[0].Decoded[1].Offset)

	arm := expand(t, "arm64", `TEXT ·f(SB), $0-0
	WORD $0x14000002 // b +8
	WORD $0x00000000 // data
	WORD $0xd65f03c0 // ret
`)
	require.Len(t, arm, 1)
	assert.Equal(t, []string{"JMP", "RET"}, texts(arm[0]))
}

func TestNegativeDisplacementsAreSigned(t *testing.T) {
	t.Parallel()

	runs := expand(t, "amd64", "TEXT ·f(SB), $0-0\n\tQUAD $0xfffffe04b2100ff3\n\tRET\n")
	require.Len(t, runs, 1)
	memory, ok := runs[0].Decoded[0].Instruction.Operands[0].(*ast.Memory)
	require.True(t, ok)
	assert.Equal(t, int64(-508), memory.OffsetValue, runs[0].Decoded[0].Text)
}

func TestNilSafetyAndRunBoundaries(t *testing.T) {
	t.Parallel()

	assert.False(t, decode.IsRaw(nil))
	runs, err := decode.Expand(t.Context(), nil, nil)
	require.NoError(t, err)
	assert.Nil(t, runs)

	file, err := asmast.ParseFile(t.Context(), "f_arm64.s", []byte("TEXT ·f(SB), $0-0\n\tWORD $0xd503201f\nmid:\n\tWORD $0xd503201f\n\tRET\n"), asmast.WithGOARCH("arm64"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	_, err = decode.Expand(t.Context(), program.Functions[0], nil)
	require.ErrorIs(t, err, decode.ErrUnsupported)

	architecture, err := architectures.New("arm64")
	require.NoError(t, err)
	runs, err = decode.Expand(t.Context(), program.Functions[0], architecture.Rules().Tables)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, 0, runs[0].First)
	assert.Equal(t, 1, runs[1].First)

	backward := expand(t, "arm64", "TEXT ·f(SB), $0-0\n\tWORD $0x17ffffff // b -4\n\tRET\n")
	require.Len(t, backward, 1)
	require.Len(t, backward[0].Decoded, 1)
	assert.True(t, backward[0].Decoded[0].External)
	assert.Equal(t, -1, backward[0].Decoded[0].Target)
}

func function(t *testing.T, goarch, source string) (*resolve.Function, *arch.Tables) {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "f_"+goarch+".s", []byte(source), asmast.WithGOARCH(goarch), asmast.WithPackagePath("example.com/f"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	require.Len(t, program.Functions, 1)
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	return program.Functions[0], architecture.Rules().Tables
}

func TestRunsOverTheSizeCapAreLeftUndecoded(t *testing.T) {
	t.Parallel()

	body, tables := function(t, "arm64", "TEXT ·f(SB), $0\n\tWORD $0xd10043ff\n\tWORD $0x910043ff\n\tRET\n")
	runs, err := decode.Expand(t.Context(), body, tables, decode.WithMaximumRunBytes(4))
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.ErrorIs(t, runs[0].Err, decode.ErrRunTooLarge)
	assert.Contains(t, runs[0].Err.Error(), "raise it with decode.WithMaximumRunBytes")
	assert.Len(t, runs[0].Bytes, 8, "the bytes are kept")
	assert.Empty(t, runs[0].Decoded)

	runs, err = decode.Expand(t.Context(), body, tables, decode.WithMaximumRunBytes(0), nil)
	require.NoError(t, err)
	require.NoError(t, runs[0].Err, "zero keeps the default")
	assert.Len(t, runs[0].Decoded, 2)
}

func TestExpandStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	body, tables := function(t, "arm64", "TEXT ·f(SB), $0\n\tWORD $0xd10043ff\n\tRET\n")
	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	_, err := decode.Expand(ctx, body, tables)
	require.ErrorIs(t, err, decode.ErrCancelled)
	require.ErrorIs(t, err, cause)
}

func TestParseLimitsReachTheDecodedParse(t *testing.T) {
	t.Parallel()

	body, tables := function(t, "arm64", "TEXT ·f(SB), $0\n\tWORD $0xd10043ff\n\tWORD $0x910043ff\n\tRET\n")
	runs, err := decode.Expand(t.Context(), body, tables, decode.WithParseLimits(decode.ParseLimits{MaximumTokens: 3, MaximumTokenReads: 0, MaximumExpressionDepth: 0}))
	require.NoError(t, err)
	require.Len(t, runs[0].Decoded, 2)
	for _, decoded := range runs[0].Decoded {
		require.ErrorIs(t, decoded.Err, decode.ErrUnparsed)
		require.ErrorIs(t, decoded.Err, decode.ErrParseLimit)
		require.ErrorIs(t, decoded.Err, diag.ErrPreprocess, "the preprocessor's diagnostic stays in the chain")
		assert.Contains(t, decoded.Err.Error(), "token limit of 3 exceeded")
		assert.Contains(t, decoded.Err.Error(), "WithMaximumTokens")
	}

	runs, err = decode.Expand(t.Context(), body, tables, decode.WithParseLimits(decode.ParseLimits{MaximumTokens: 0, MaximumTokenReads: 0, MaximumExpressionDepth: 0}))
	require.NoError(t, err)
	for _, decoded := range runs[0].Decoded {
		require.NoError(t, decoded.Err, "zero limits keep the defaults")
	}
}

func TestNegativeParseLimitsLeaveEveryInstructionUnparsed(t *testing.T) {
	t.Parallel()

	body, tables := function(t, "arm64", "TEXT ·f(SB), $0\n\tWORD $0xd10043ff\n\tWORD $0x910043ff\n\tRET\n")
	runs, err := decode.Expand(t.Context(), body, tables, decode.WithParseLimits(decode.ParseLimits{MaximumTokens: 0, MaximumTokenReads: -1, MaximumExpressionDepth: 0}))
	require.NoError(t, err)
	require.Len(t, runs[0].Decoded, 2)
	for _, decoded := range runs[0].Decoded {
		require.ErrorIs(t, decoded.Err, decode.ErrUnparsed)
		require.ErrorIs(t, decoded.Err, asmast.ErrInvalidOption, "the parse error stays in the chain")
	}
}
