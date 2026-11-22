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

package conformance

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
	"piko.sh/asmast/diag"
	"piko.sh/asmast/source"
)

var errReparse = errors.New("reparse refused")

func parse(t *testing.T, goarch, content string, options ...asmast.Option) *ast.File {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "conformance.s", []byte(content), append([]asmast.Option{asmast.WithGOARCH(goarch), asmast.WithPackagePath("example.com/p")}, options...)...)
	require.NoError(t, err)
	return file
}

func reparser(ctx context.Context, goarch string, options ...asmast.Option) Reparse {
	return func(content []byte) (*ast.File, error) {
		return asmast.ParseFile(ctx, "conformance.s", content, append([]asmast.Option{asmast.WithGOARCH(goarch), asmast.WithPackagePath("example.com/p")}, options...)...)
	}
}

func tablesFor(t *testing.T, goarch string) *arch.Tables {
	t.Helper()
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	return architecture.Rules().Tables
}

func TestCheckPassesOnParsedFiles(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		content string
	}{
		{name: "empty file", goarch: "amd64", content: ""},
		{name: "amd64 function", goarch: "amd64", content: "#include \"textflag.h\"\n\n// add\nTEXT ·add(SB), NOSPLIT, $0-24\n\tMOVQ a+0(FP), AX\nloop:\n\tADDQ $1, AX\n\tJMP loop\n\tRET\n"},
		{name: "amd64 data", goarch: "amd64", content: "DATA masks<>+0(SB)/8, $0x0102\nGLOBL masks<>(SB), 8, $8\n"},
		{name: "macro use", goarch: "amd64", content: "#define LOAD(r) MOVQ (r), AX\n\tLOAD(BX)\n"},
		{name: "arm64 operands", goarch: "arm64", content: "\tADD R1.UXTW<<2, R2, R3\n\tVLD1 (R0), [V1.B16, V2.B16]\n\tLDP (R0), (R1, R2)\n"},
		{name: "arm register list", goarch: "arm", content: "\tMOVM.IA [R0,R2-R3,g], (R1)\n\tMOVW R1->R2, R3\n"},
		{name: "riscv64 vector", goarch: "riscv64", content: "\tVSETVLI X10, E32, M1, TA, MA, X12\n"},
		{name: "build constraint and comments", goarch: "amd64", content: "//go:build amd64\n\n/* block\n   comment */\n\tNOP // trailing\n"},
		{name: "crlf line endings", goarch: "amd64", content: "\tNOP\r\n\tRET\r\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, testCase.goarch, testCase.content)
			require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
			tables := tablesFor(t, testCase.goarch)
			require.NoError(t, Check(file, tables, reparser(t.Context(), testCase.goarch)))
			require.NoError(t, Check(file, tables, nil))
		})
	}
}

func TestCheckSkipsFormatChecksForFilesWithErrors(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "FROB AX\n")
	require.True(t, file.Diagnostics.HasErrors())
	refusing := func([]byte) (*ast.File, error) { return nil, errReparse }
	require.NoError(t, Check(file, tablesFor(t, "amd64"), refusing))

	clean := parse(t, "amd64", "\tNOP\n")
	err := Check(clean, tablesFor(t, "amd64"), refusing)
	require.ErrorIs(t, err, errReparse)
	require.ErrorIs(t, err, ErrConformance)
}

func TestCheckJoinsFailures(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "\tNOP\n")
	file.Tokens[0].Span = source.Span{Start: 0, End: file.Source.Size() + 10}
	refusing := func([]byte) (*ast.File, error) { return nil, errReparse }

	err := Check(file, tablesFor(t, "amd64"), refusing)
	require.ErrorIs(t, err, ErrConformance)
	require.ErrorIs(t, err, errReparse)
	assert.Contains(t, err.Error(), "outside conformance.s")
	assert.Contains(t, err.Error(), "reparse")
}

func TestLossless(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		content string
	}{
		{name: "empty", content: ""},
		{name: "instructions", content: "\tMOVQ AX, BX\n\tRET\n"},
		{name: "byte order mark", content: "\xef\xbb\xbf\tNOP\n"},
		{name: "byte order mark only", content: "\xef\xbb\xbf"},
		{name: "carriage returns", content: "\tNOP\r\n\tRET\r\n"},
		{name: "trailing spaces and tabs", content: "\tNOP \t \n  \t"},
		{name: "comments", content: "// line\n/* block\n */ NOP /* inline */\n"},
		{name: "build constraint", content: "//go:build linux\n\nNOP\n"},
		{name: "disabled region", content: "#ifdef NOPE\nnot assembled at all\n#endif\nNOP\n"},
		{name: "unterminated block comment", content: "NOP /* never closed"},
		{name: "invalid bytes", content: "\xff\x00@\n"},
		{name: "form feed and vertical tab", content: "NOP\f\v\n"},
		{name: "string with continuation", content: "DATA x<>(SB)/8, $\"a\\\nb\"\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.NoError(t, Lossless(source.NewFile("lossless.s", []byte(testCase.content))))
		})
	}
}

func TestRangesPasses(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "TEXT f(SB), 0, $8-16\n\tMOVQ $(1+2*3), AX\n\tMOVQ 8(SI)(BX*8), CX\n\tRET\n")
	require.NoError(t, ranges(file))

	file.Tokens[0].File = nil
	file.Tokens[0].Span = source.Span{Start: 100, End: 1}
	assert.NoError(t, ranges(file), "tokens without a file are not checked")
}

func TestRangesFailures(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		mutate  func(t *testing.T, file *ast.File)
		message string
	}{
		{
			name:    "token past the end of its file",
			mutate:  func(_ *testing.T, file *ast.File) { file.Tokens[1].Span.End = file.Source.Size() + 1 },
			message: "token 1",
		},
		{
			name:    "token with negative start",
			mutate:  func(_ *testing.T, file *ast.File) { file.Tokens[0].Span.Start = -1 },
			message: "token 0",
		},
		{
			name:    "token ending before it starts",
			mutate:  func(_ *testing.T, file *ast.File) { file.Tokens[2].Span = source.Span{Start: 4, End: 3} },
			message: "token 2",
		},
		{
			name: "statement past the token stream",
			mutate: func(t *testing.T, file *ast.File) {
				instruction := instructionAt(t, file.Statements[0])
				instruction.Range = ast.Range{Start: 0, End: len(file.Tokens) + 1}
			},
			message: "*ast.Instruction range",
		},
		{
			name: "statement ending before it starts",
			mutate: func(t *testing.T, file *ast.File) {
				instruction := instructionAt(t, file.Statements[1])
				instruction.Range = ast.Range{Start: 3, End: 2}
			},
			message: "*ast.Instruction range 3:2",
		},
		{
			name: "operand outside its statement",
			mutate: func(t *testing.T, file *ast.File) {
				instruction := instructionAt(t, file.Statements[0])
				register, ok := instruction.Operands[1].(*ast.Register)
				require.True(t, ok)
				register.Range = ast.Range{Start: 0, End: len(file.Tokens)}
			},
			message: "*ast.Register range",
		},
		{
			name: "two bad statements report the first",
			mutate: func(t *testing.T, file *ast.File) {
				for _, statement := range file.Statements {
					instruction := instructionAt(t, statement)
					instruction.Range = ast.Range{Start: 0, End: len(file.Tokens) + 1}
				}
			},
			message: "outside parent 0:",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, "amd64", "\tMOVQ AX, BX\n\tRET\n")
			require.NoError(t, ranges(file))
			testCase.mutate(t, file)
			err := ranges(file)
			require.ErrorIs(t, err, ErrConformance)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestReachable(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		content string
	}{
		{name: "empty", goarch: "amd64", content: ""},
		{name: "expressions", goarch: "amd64", content: "\tMOVQ $(-(1+2)*3), AX\n\tMOVQ x+8(FP), BX\n"},
		{name: "labels and jumps", goarch: "amd64", content: "TEXT f(SB), 0, $0\nloop:\n\tJMP loop\n\tJMP 2(PC)\n"},
		{name: "vector length", goarch: "arm64", content: "\tZSTR Z0, (VL*1)(R27)\n"},
		{name: "data", goarch: "amd64", content: "DATA x<>+0(SB)/8, $1\nGLOBL x<>(SB), 8, $8\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, testCase.goarch, testCase.content)
			assert.NoError(t, reachable(file))
		})
	}
}

func TestFormatRoundTripPasses(t *testing.T) {
	t.Parallel()

	content := "#define REG AX\n\nTEXT   ·add(SB),0,$0-24\n  MOVQ a+0(FP) ,REG   // load\nloop:   ADDQ $1,AX ; JMP loop\n\tRET\n"
	file := parse(t, "amd64", content)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.NoError(t, FormatRoundTrip(file, tablesFor(t, "amd64"), reparser(t.Context(), "amd64")))
}

func TestFormatRoundTripFailures(t *testing.T) {
	t.Parallel()

	errorDiagnostic := diag.Diagnostic{
		Location: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}},
		Code:     "",
		Message:  "injected",
		Related:  nil,
		Severity: diag.SeverityError,
		Stage:    diag.StageParse,
	}
	testCases := []struct {
		name    string
		goarch  string
		content string
		tables  string
		reparse Reparse
		message string
	}{
		{
			name:    "reparse fails",
			goarch:  "amd64",
			content: "\tRET\n",
			tables:  "amd64",
			reparse: func([]byte) (*ast.File, error) { return nil, errReparse },
			message: "reparse: reparse refused",
		},
		{
			name:    "formatting is not idempotent",
			goarch:  "amd64",
			content: "\tRET\n",
			tables:  "amd64",
			reparse: func([]byte) (*ast.File, error) {
				return asmast.ParseFile(t.Context(), "other_amd64.s", []byte("\tNOP\n"))
			},
			message: "formatting is not idempotent",
		},
		{
			name:    "formatting changes the parse",
			goarch:  "amd64",
			content: "\tCALL ·f(SB)\n",
			tables:  "amd64",
			reparse: reparser(t.Context(), "amd64", asmast.WithPackagePath("example.com/other")),
			message: "statement 0:\n  before: *ast.Instruction CALL | example.com/p.f(SB)\n  after:  *ast.Instruction CALL | example.com/other.f(SB)",
		},
		{
			name:    "reparse loses statements",
			goarch:  "amd64",
			content: "\tRET\n",
			tables:  "amd64",
			reparse: func(content []byte) (*ast.File, error) {
				file, err := reparser(t.Context(), "amd64")(content)
				if err != nil {
					return nil, err
				}
				file.Statements = nil
				return file, nil
			},
			message: "before: *ast.Instruction RET\n  after:  ",
		},
		{
			name:    "formatting introduces errors",
			goarch:  "amd64",
			content: "loop:\n\tRET\n",
			tables:  "amd64",
			reparse: func(content []byte) (*ast.File, error) {
				file, err := reparser(t.Context(), "amd64")(content)
				if err != nil {
					return nil, err
				}
				file.Diagnostics = append(file.Diagnostics, errorDiagnostic)
				return file, nil
			},
			message: "formatting changed whether the file has errors",
		},
		{
			name:    "operand cannot be rendered before formatting",
			goarch:  "arm64",
			content: "\tVADD V1.S4, V2.S4, V3.S4\n",
			tables:  "amd64",
			reparse: reparser(t.Context(), "arm64"),
			message: "REG_V0",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, testCase.goarch, testCase.content)
			require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
			err := FormatRoundTrip(file, tablesFor(t, testCase.tables), testCase.reparse)
			require.ErrorIs(t, err, ErrConformance)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestFormatRoundTripRenderingErrorAfterFormatting(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "\tRET\n")
	reparse := func(content []byte) (*ast.File, error) {
		again, err := reparser(t.Context(), "amd64")(content)
		if err != nil {
			return nil, err
		}
		again.Statements = append(again.Statements, parse(t, "arm64", "\tVADD V1.S4, V2.S4, V3.S4\n").Statements...)
		return again, nil
	}
	err := FormatRoundTrip(file, tablesFor(t, "amd64"), reparse)
	require.ErrorIs(t, err, ErrConformance)
	require.ErrorIs(t, err, arch.ErrMissingConstant)
}

func instructionAt(t *testing.T, statement ast.Statement) *ast.Instruction {
	t.Helper()
	instruction, ok := statement.(*ast.Instruction)
	require.True(t, ok, "%T is not an instruction", statement)
	return instruction
}
