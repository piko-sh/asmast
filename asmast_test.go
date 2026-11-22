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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/printer"
)

type checkLimitedContext struct {
	remaining atomic.Int64
}

func (*checkLimitedContext) Deadline() (time.Time, bool) { return time.Time{}, false }

func (*checkLimitedContext) Done() <-chan struct{} { return nil }

func (*checkLimitedContext) Value(any) any { return nil }

func (c *checkLimitedContext) Err() error {
	if c.remaining.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

func parse(t *testing.T, goarch, source string, options ...asmast.Option) *ast.File {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "test.s", []byte(source), append([]asmast.Option{asmast.WithGOARCH(goarch), asmast.WithPackagePath("example.com/p")}, options...)...)
	require.NoError(t, err)
	return file
}

func godebug(t *testing.T, file *ast.File) []string {
	t.Helper()
	architecture, err := architectures.New(file.GOARCH)
	require.NoError(t, err)
	var rendered []string
	for _, statement := range file.Statements {
		for _, operand := range ast.OperandsOf(statement) {
			text, renderError := printer.GoDebug(architecture.Rules().Tables, operand)
			require.NoError(t, renderError)
			rendered = append(rendered, text)
		}
	}
	return rendered
}

func TestOperandForms(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		goarch   string
		source   string
		kinds    []string
		rendered []string
	}{
		{name: "registers", goarch: "amd64", source: "MOVQ AX, BX\n", kinds: []string{"*ast.Register", "*ast.Register"}, rendered: []string{"AX", "BX"}},
		{name: "immediate expression", goarch: "amd64", source: "MOVQ $(1<<3|4), AX\n", kinds: []string{"*ast.Immediate", "*ast.Register"}, rendered: []string{"$12", "AX"}},
		{name: "frame argument", goarch: "amd64", source: "MOVQ a+8(FP), AX\n", kinds: []string{"*ast.Memory", "*ast.Register"}, rendered: []string{"a+8(FP)", "AX"}},
		{name: "scaled index", goarch: "amd64", source: "MOVQ 8(SI)(BX*8), AX\n", kinds: []string{"*ast.Memory", "*ast.Register"}, rendered: []string{"8(SI)(BX*8)", "AX"}},
		{name: "static symbol address", goarch: "amd64", source: "LEAQ $masks<>+16(SB), AX\n", kinds: []string{"*ast.Memory", "*ast.Register"}, rendered: []string{"$masks<>+16(SB)", "AX"}},
		{name: "qualified symbol", goarch: "amd64", source: "CALL ·helper(SB)\n", kinds: []string{"*ast.Memory"}, rendered: []string{"example.com/p.helper(SB)"}},
		{name: "float immediate", goarch: "amd64", source: "MOVSD $(1.5), X0\n", kinds: []string{"*ast.FloatImmediate", "*ast.Register"}, rendered: []string{"$(1.5)", "X0"}},
		{name: "label", goarch: "amd64", source: "loop:\n\tJMP loop\n", kinds: []string{"*ast.LabelReference"}, rendered: []string{"0"}},
		{name: "branch offset", goarch: "amd64", source: "JMP 2(PC)\n", kinds: []string{"*ast.BranchOffset"}, rendered: []string{"2(PC)"}},
		{name: "avx512 register range", goarch: "amd64", source: "VP4DPWSSD Z5, [Z10-Z13], K1, Z1\n", kinds: []string{"*ast.Register", "*ast.RegisterList", "*ast.Register", "*ast.Register"}, rendered: []string{"Z5", "[Z10-Z13]", "K1", "Z1"}},
		{name: "arm64 arrangement", goarch: "arm64", source: "VADD V1.S4, V2.S4, V3.S4\n", kinds: []string{"*ast.ExtendedRegister", "*ast.ExtendedRegister", "*ast.ExtendedRegister"}, rendered: []string{"V1.S4", "V2.S4", "V3.S4"}},
		{name: "arm64 lane", goarch: "arm64", source: "VMOV V1.S[2], R3\n", kinds: []string{"*ast.ExtendedRegister", "*ast.Register"}, rendered: []string{"V1.S[2]", "R3"}},
		{name: "arm64 extended register", goarch: "arm64", source: "ADD R1.UXTW<<2, R2, R3\n", kinds: []string{"*ast.ExtendedRegister", "*ast.Register", "*ast.Register"}, rendered: []string{"R1.UXTW<<2", "R2", "R3"}},
		{name: "arm64 shifted register", goarch: "arm64", source: "ADD R1<<3, R2, R3\n", kinds: []string{"*ast.ShiftedRegister", "*ast.Register", "*ast.Register"}, rendered: []string{"R1<<3", "R2", "R3"}},
		{name: "arm64 register list", goarch: "arm64", source: "VLD1 (R0), [V1.B16, V2.B16]\n", kinds: []string{"*ast.Memory", "*ast.RegisterList"}, rendered: []string{"(R0)", "[V1.B16,V2.B16]"}},
		{name: "arm64 register pair", goarch: "arm64", source: "LDP (R0), (R1, R2)\n", kinds: []string{"*ast.Memory", "*ast.RegisterPair"}, rendered: []string{"(R0)", "(R1, R2)"}},
		{name: "arm64 special operand", goarch: "arm64", source: "PRFM (R0), PLDL1KEEP\n", kinds: []string{"*ast.Memory", "*ast.SpecialOperand"}, rendered: []string{"(R0)", "PLDL1KEEP"}},
		{name: "arm register list", goarch: "arm", source: "MOVM.IA [R0,R2-R3,g], (R1)\n", kinds: []string{"*ast.RegisterList", "*ast.Memory"}, rendered: []string{"[R0,R2,R3,g]", "(R1)"}},
		{name: "arm register shift", goarch: "arm", source: "MOVW R1->R2, R3\n", kinds: []string{"*ast.ShiftedRegister", "*ast.Register"}, rendered: []string{"R1->R2", "R3"}},
		{name: "ppc64 plus pair", goarch: "ppc64", source: "MOVD (R3+R4), R5\n", kinds: []string{"*ast.Memory", "*ast.Register"}, rendered: []string{"(R3)(R4)", "R5"}},
		{name: "ppc64 prefix register", goarch: "ppc64", source: "MOVD SPR(269), R3\n", kinds: []string{"*ast.Register", "*ast.Register"}, rendered: []string{"SPR(269)", "R3"}},
		{name: "riscv64 vector type", goarch: "riscv64", source: "VSETVLI X10, E32, M1, TA, MA, X12\n", kinds: []string{"*ast.Register", "*ast.SpecialOperand", "*ast.SpecialOperand", "*ast.SpecialOperand", "*ast.SpecialOperand", "*ast.Register"}, rendered: []string{"X10", "E32", "M1", "TA", "MA", "X12"}},
		{name: "loong64 lasx arrangement", goarch: "loong64", source: "XVADDW X1.W8, X2.W8, X3.W8\n", kinds: []string{"*ast.ExtendedRegister", "*ast.ExtendedRegister", "*ast.ExtendedRegister"}, rendered: []string{"X1.W8", "X2.W8", "X3.W8"}},
		{name: "wasm memory offset", goarch: "wasm", source: "I64Load a+8(FP)\nI32Load $4\n", kinds: []string{"*ast.Memory", "*ast.Immediate"}, rendered: []string{"a+8(FP)", "$4"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, testCase.goarch, testCase.source)
			require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
			var kinds []string
			for _, statement := range file.Statements {
				for _, operand := range ast.OperandsOf(statement) {
					kinds = append(kinds, fmt.Sprintf("%T", operand))
				}
			}
			assert.Equal(t, testCase.kinds, kinds)
			assert.Equal(t, testCase.rendered, godebug(t, file))
		})
	}
}

func TestGoQuirks(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		source  string
		message string
		line    int
	}{
		{name: "missing final newline", goarch: "amd64", source: "RET", message: "unexpected EOF", line: 1},
		{name: "statement must start with identifier", goarch: "amd64", source: "(AX)\nFOO\n", message: "expected identifier, found \"(\"", line: 1},
		{name: "unknown instruction", goarch: "amd64", source: "FROB AX\n", message: "unrecognized instruction \"FROB\"", line: 1},
		{name: "bad scale", goarch: "amd64", source: "MOVQ (AX)(BX*3), CX\n", message: "bad scale: 3", line: 1},
		{name: "evex suffix", goarch: "amd64", source: "VADDPD.Q Z1, Z2, Z3\n", message: "unknown suffix \"Q\"", line: 1},
		{name: "suffix on suffixless architecture", goarch: "loong64", source: "ADDV.P R1, R2\n", message: "unrecognized suffix", line: 1},
		{name: "arm64 scaled index", goarch: "arm64", source: "MOVD (R1)(R2*4), R3\n", message: "arm64 doesn't support scaled register format", line: 1},
		{name: "register prefix", goarch: "amd64", source: "MOVQ $AX, BX\n", message: "prefix $ not allowed for register: $AX", line: 1},
		{name: "division by zero", goarch: "amd64", source: "MOVQ $(1/0), AX\n", message: "division by zero", line: 1},
		{name: "pseudo register without symbol", goarch: "amd64", source: "MOVQ 0(FP), AX\n", message: "cannot reference FP without a symbol", line: 1},
		{name: "label defined twice", goarch: "amd64", source: "TEXT f(SB), 0, $0\na:\n\tNOP\na:\n\tNOP\n", message: "label \"a\" multiply defined", line: 5},
		{name: "undefined label is reported where Go reports it", goarch: "amd64", source: "TEXT f(SB), 0, $0\n\tJMP nowhere\n", message: "undefined label nowhere", line: 3},
		{name: "abi selector outside runtime", goarch: "amd64", source: "CALL f<ABIInternal>(SB)\n", message: "ABI selector only permitted when compiling runtime", line: 1},
		{name: "text frame", goarch: "amd64", source: "TEXT f(SB), 0, 8\n", message: "TEXT f: frame size must be an immediate constant", line: 1},
		{name: "data overlap", goarch: "amd64", source: "DATA x<>+8(SB)/8, $1\nDATA x<>+0(SB)/8, $2\n", message: "overlapping DATA entry for x", line: 2},
		{name: "misplaced build constraint", goarch: "amd64", source: "NOP\n\n//go:build linux\n", message: "misplaced //go:build comment", line: 3},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parse(t, testCase.goarch, testCase.source)
			errorsOnly := file.Diagnostics.Errors()
			require.NotEmpty(t, errorsOnly, "expected an error")
			assert.Contains(t, errorsOnly[0].Message, testCase.message)
			assert.Equal(t, testCase.line, errorsOnly[0].Location.Start().Line)
		})
	}
}

func TestUndefinedLabelPointsAtTheJump(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "TEXT f(SB), 0, $0\n\tJMP nowhere\nTEXT g(SB), 0, $0\n\tRET\n")
	errorsOnly := file.Diagnostics.Errors()
	require.Len(t, errorsOnly, 1)
	assert.Equal(t, 3, errorsOnly[0].Location.Start().Line, "the Go assembler reports at the next TEXT")
	require.Len(t, errorsOnly[0].Related, 1)
	assert.Equal(t, 2, errorsOnly[0].Related[0].Location.Start().Line)
}

func TestOneErrorPerLine(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "FOO; BAR\nBAZ\n")
	errorsOnly := file.Diagnostics.Errors()
	require.Len(t, errorsOnly, 2)
	assert.Equal(t, 1, errorsOnly[0].Location.Start().Line)
	assert.Equal(t, 2, errorsOnly[1].Location.Start().Line)
}

func TestColonPairIsSwapped(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "IMUL3Q $3, AX:DX\n")
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Equal(t, []string{"$3", "DX", "AX"}, godebug(t, file))
}

func TestArchitectureFromFileName(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_arm64.s", []byte("ADD R1, R2\n"))
	require.NoError(t, err)
	assert.Equal(t, "arm64", file.GOARCH)

	_, err = asmast.ParseFile(t.Context(), "x.s", []byte("NOP\n"))
	require.ErrorIs(t, err, asmast.ErrNoArchitecture)

	_, err = asmast.ParseFile(t.Context(), "x.s", []byte("NOP\n"), asmast.WithGOARCH("vax"))
	require.ErrorIs(t, err, asmast.ErrInvalidOption)
}

func TestEnvironmentDefinesAndBundledHeaders(t *testing.T) {
	t.Parallel()

	source := "#include \"textflag.h\"\n#ifdef GOARCH_amd64\nTEXT ·f(SB), NOSPLIT|NOFRAME, $0-0\n#endif\n\tRET\n"
	file := parse(t, "amd64", source)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	text, ok := file.Statements[0].(*ast.Text)
	require.True(t, ok)
	assert.Equal(t, int64(4|512), text.FlagsValue)
	assert.Equal(t, "example.com/p.f", text.Symbol.Symbol.Qualified)
}

func TestGoAsmHeader(t *testing.T) {
	t.Parallel()

	source := "#include \"go_asm.h\"\nMOVQ $const_size, AX\n"
	file := parse(t, "amd64", source, asmast.WithGoAsmHeader([]byte("#define const_size 24\n")))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Equal(t, []string{"$24", "AX"}, godebug(t, file))

	withoutHeader := parse(t, "amd64", source)
	assert.True(t, withoutHeader.Diagnostics.HasErrors(), "an unknown go_asm.h constant is a symbol without (SB)")
}

func TestParseFSIncludesFromFS(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"pkg/a_amd64.s":   {Data: []byte("#include \"macros.h\"\n\tTWICE\n")},
		"pkg/macros.h":    {Data: []byte("#define TWICE NOP; NOP\n")},
		"other/ignored.h": {Data: []byte("")},
	}
	file, err := asmast.ParseFS(t.Context(), fsys, "pkg/a_amd64.s")
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Len(t, file.Statements, 2)
	require.Len(t, file.Includes, 1)
	assert.Equal(t, "macros.h", file.Includes[0].Name())
}

func TestShiftedTokensKeepProvenance(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "#define LOAD(r) MOVQ (r), AX\n\tLOAD(BX)\n")
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	require.Len(t, file.Statements, 1)
	location := file.Location(file.Statements[0])
	assert.Equal(t, 2, location.Start().Line, "a macro-expanded statement is located at its use")
	first := file.TokensOf(file.Statements[0])[0]
	require.NotNil(t, first.Expansion)
	assert.Equal(t, "LOAD", first.Expansion.Macro)
	assert.Equal(t, 1, first.Location().Start().Line, "the token's own spelling is in the #define")
}

func TestTolerantMode(t *testing.T) {
	t.Parallel()

	source := "(AX)\nFROB AX, $1\nMOVQ (AX)(BX*3), CX\nMOVQ AX, BX\n"
	strict := parse(t, "amd64", source)
	assert.True(t, strict.Diagnostics.HasErrors())
	assert.Empty(t, strict.Statements, "the Go assembler stops at a line that does not start with an identifier")

	tolerant := parse(t, "amd64", source, asmast.WithTolerant())
	assert.False(t, tolerant.Diagnostics.HasErrors())
	assert.Len(t, tolerant.Diagnostics, 3)
	require.Len(t, tolerant.Statements, 3)
	frob, ok := tolerant.Statements[0].(*ast.Instruction)
	require.True(t, ok)
	assert.Equal(t, "FROB", frob.Mnemonic)
	assert.Empty(t, frob.Canonical)
	assert.Len(t, frob.Operands, 2)
}

func TestResourceLimits(t *testing.T) {
	t.Parallel()

	_, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte("NOP\nNOP\n"), asmast.WithMaximumFileSize(4))
	require.ErrorIs(t, err, asmast.ErrInputTooLarge)

	_, err = asmast.ParseFS(t.Context(), fstest.MapFS{"x_amd64.s": {Data: []byte("NOP\nNOP\n")}}, "x_amd64.s", asmast.WithMaximumFileSize(4))
	require.ErrorIs(t, err, asmast.ErrInputTooLarge)

	_, err = asmast.ParseFile(t.Context(), "x_amd64.s", []byte("NOP\n"), asmast.WithMaximumTokens(-1))
	require.ErrorIs(t, err, asmast.ErrInvalidOption)

	deep := "MOVQ $" + strings.Repeat("(", 50) + "1" + strings.Repeat(")", 50) + ", AX\n"
	file := parse(t, "amd64", deep, asmast.WithMaximumExpressionDepth(20))
	require.True(t, file.Diagnostics.HasErrors())
	assert.Contains(t, file.Diagnostics.Errors()[0].Message, "expression nesting exceeds 20 levels")
	assert.False(t, parse(t, "amd64", deep).Diagnostics.HasErrors(), "the default depth allows ordinary nesting")

	include := parse(t, "amd64", "#include \"big.h\"\nNOP\n", asmast.WithOpener(preprocess.MapOpener{"big.h": []byte(strings.Repeat("// padding\n", 100))}), asmast.WithMaximumFileSize(64))
	require.True(t, include.Diagnostics.HasErrors())
	assert.Contains(t, include.Diagnostics.Errors()[0].Message, "exceeds the size limit")

	tokens := parse(t, "amd64", strings.Repeat("NOP\n", 100), asmast.WithMaximumTokens(10))
	require.True(t, tokens.Diagnostics.HasErrors())
	assert.Contains(t, tokens.Diagnostics.Errors()[0].Message, "token limit of 10 exceeded; raise it with asmast.WithMaximumTokens")

	reads := parse(t, "amd64", "#define A B B\n#define B C C\n#define C NOP\nA\n", asmast.WithMaximumTokenReads(5))
	require.True(t, reads.Diagnostics.HasErrors())
	assert.Contains(t, reads.Diagnostics.Errors()[0].Message, "token read limit of 5 exceeded")

	pad := preprocess.MapOpener{"pad.h": []byte(strings.Repeat(" ", 60) + "\n")}
	total := parse(t, "amd64", strings.Repeat("#include \"pad.h\"\n", 10), asmast.WithOpener(pad), asmast.WithMaximumTotalIncludeBytes(256))
	require.True(t, total.Diagnostics.HasErrors())
	assert.Contains(t, total.Diagnostics.Errors()[0].Message, "would exceed 256 bytes in total; raise it with asmast.WithMaximumTotalIncludeBytes")

	_, err = asmast.ParseFile(t.Context(), "x_amd64.s", []byte("NOP\n"), asmast.WithMaximumExpressionDepth(asmast.MaximumExpressionDepthCeiling+1))
	require.ErrorIs(t, err, asmast.ErrInvalidOption)
	for _, option := range []asmast.Option{asmast.WithMaximumTokenReads(-1), asmast.WithMaximumScanWarnings(-1), asmast.WithMaximumTotalIncludeBytes(-1)} {
		_, err = asmast.ParseFile(t.Context(), "x_amd64.s", []byte("NOP\n"), option)
		require.ErrorIs(t, err, asmast.ErrInvalidOption)
	}
}

func TestArchitectureSelection(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		file     string
		expected string
		options  []asmast.Option
	}{
		{name: "architecture suffix", file: "x_arm64.s", options: nil, expected: "arm64"},
		{name: "operating system and architecture suffix", file: "sys_linux_arm64.s", options: nil, expected: "arm64"},
		{name: "directory is ignored", file: "pkg/sub/x_riscv64.s", options: nil, expected: "riscv64"},
		{name: "386", file: "x_386.s", options: nil, expected: "386"},
		{name: "arm", file: "x_arm.s", options: nil, expected: "arm"},
		{name: "loong64", file: "x_loong64.s", options: nil, expected: "loong64"},
		{name: "mips64le", file: "x_mips64le.s", options: nil, expected: "mips64le"},
		{name: "ppc64le", file: "x_ppc64le.s", options: nil, expected: "ppc64le"},
		{name: "s390x", file: "x_s390x.s", options: nil, expected: "s390x"},
		{name: "wasm", file: "x_wasm.s", options: nil, expected: "wasm"},
		{name: "option wins over the name", file: "x_arm64.s", options: []asmast.Option{asmast.WithGOARCH("amd64")}, expected: "amd64"},
		{name: "option without a suffix", file: "plain.s", options: []asmast.Option{asmast.WithGOARCH("mips")}, expected: "mips"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			content := "#ifdef GOARCH_" + testCase.expected + "\n#define CHOSEN 1\n#endif\n"
			file, err := asmast.ParseFile(t.Context(), testCase.file, []byte(content), testCase.options...)
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, file.GOARCH)
			require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
			assert.Contains(t, file.Macros, "CHOSEN", "the GOARCH_ macro names the chosen architecture")
		})
	}
}

func TestParseFileResult(t *testing.T) {
	t.Parallel()

	content := "// header\n#include \"defs.h\"\n#ifdef NOPE\nignored\n#endif\n#define LATE 1\nTEXT ·f(SB), 0, $0\n\tMOVQ $WIDTH, AX // load\n\tRET\n"
	file := parse(t, "amd64", content, asmast.WithOpener(preprocess.MapOpener{"defs.h": []byte("#define WIDTH 8\n")}))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())

	assert.Equal(t, "test.s", file.Source.Name())
	assert.Equal(t, content, string(file.Source.Content()))
	assert.Equal(t, "amd64", file.GOARCH)
	assert.Equal(t, "example.com/p", file.PackagePath)
	require.Len(t, file.Statements, 3)
	instruction, ok := file.Statements[1].(*ast.Instruction)
	require.True(t, ok)
	immediate, ok := instruction.Operands[0].(*ast.Immediate)
	require.True(t, ok)
	assert.Equal(t, uint64(8), immediate.Value, "a macro from the include is expanded")
	assert.Contains(t, file.Macros, "LATE")
	assert.Contains(t, file.Macros, "WIDTH")
	require.Len(t, file.Includes, 1)
	assert.Equal(t, "defs.h", file.Includes[0].Name())
	require.Len(t, file.Disabled, 1)
	assert.Equal(t, 4, file.Disabled[0].Start().Line)
	require.Len(t, file.Comments, 2)
	assert.Equal(t, "// header", file.Comments[0].Text)
	assert.Equal(t, "// load", file.Comments[1].Text)
	assert.NotEmpty(t, file.Directives)
	assert.NotEmpty(t, file.Tokens)
}

func TestParseFileDiagnosticsAreSorted(t *testing.T) {
	t.Parallel()

	file := parse(t, "amd64", "\tMOVQ $0x, AX\n\tFROB\n", asmast.WithTolerant())
	require.GreaterOrEqual(t, len(file.Diagnostics), 2)
	for index := 1; index < len(file.Diagnostics); index++ {
		assert.LessOrEqual(t, file.Diagnostics[index-1].Location.Span.Start, file.Diagnostics[index].Location.Span.Start)
	}
}

func TestPreprocessorErrorsPastTheParserStopAreDropped(t *testing.T) {
	t.Parallel()

	stopped := parse(t, "amd64", "(AX)\n#undef MISSING\n")
	errorsOnly := stopped.Diagnostics.Errors()
	require.Len(t, errorsOnly, 1, stopped.Diagnostics.String())
	assert.Equal(t, diag.StageParse, errorsOnly[0].Stage)
	assert.Contains(t, errorsOnly[0].Message, "expected identifier")

	reached := parse(t, "amd64", "\tNOP\n#undef MISSING\n")
	errorsOnly = reached.Diagnostics.Errors()
	require.Len(t, errorsOnly, 1, reached.Diagnostics.String())
	assert.Equal(t, diag.StagePreprocess, errorsOnly[0].Stage)
	assert.Equal(t, "#undef for undefined macro: MISSING", errorsOnly[0].Message)
	assert.Len(t, reached.Statements, 1)
}

func TestParseFSWithOpener(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"pkg/a_amd64.s": {Data: []byte("#include \"macros.h\"\n\tTWICE\n")},
		"pkg/macros.h":  {Data: []byte("#define TWICE NOP; NOP\n")},
	}
	file, err := asmast.ParseFS(t.Context(), fsys, "pkg/a_amd64.s", asmast.WithOpener(preprocess.MapOpener{"pkg/macros.h": []byte("#define TWICE NOP\n")}))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Len(t, file.Statements, 1, "a given opener replaces the file system")
	assert.Equal(t, "pkg/a_amd64.s", file.Source.Name())
	assert.Equal(t, "amd64", file.GOARCH)

	escaping := fstest.MapFS{"pkg/a_amd64.s": {Data: []byte("#include \"../outside.h\"\n\tNOP\n")}}
	escaped, err := asmast.ParseFS(t.Context(), escaping, "pkg/a_amd64.s")
	require.NoError(t, err)
	assert.True(t, escaped.Diagnostics.HasErrors(), "an include missing from the file system is a diagnostic")
}

func TestParseHardeningAndConfinement(t *testing.T) {
	t.Parallel()

	_, err := asmast.ParseFile(t.Context(), "a_amd64.s", []byte("NOP\n"), nil)
	require.ErrorIs(t, err, asmast.ErrInvalidOption)

	_, err = asmast.ParseFS(t.Context(), nil, "a_amd64.s")
	require.ErrorIs(t, err, asmast.ErrInvalidOption)

	shadow := preprocess.MapOpener{
		"$GOROOT/pkg/include/textflag.h": []byte("#define NOSPLIT 999\n"),
		"$WORK/b001/go_asm.h":            []byte("#define FOO 999\n"),
	}
	file, err := asmast.ParseFile(t.Context(),
		"a_amd64.s",
		[]byte("#include \"textflag.h\"\n#include \"go_asm.h\"\nTEXT ·f(SB), NOSPLIT, $0\n\tRET\n"),
		asmast.WithOpener(shadow),
		asmast.WithGoAsmHeader([]byte("#define FOO 1\n")),
	)
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	require.NotNil(t, file.Macros["NOSPLIT"])
	assert.Equal(t, "4", file.Macros["NOSPLIT"].Body[0].Text)
	require.NotNil(t, file.Macros["FOO"])
	assert.Equal(t, "1", file.Macros["FOO"].Body[0].Text)

	fsys := fstest.MapFS{"a_amd64.s": {Data: []byte("#include \"go.mod\"\n\tNOP\n")}}
	confined, err := asmast.ParseFS(t.Context(), fsys, "a_amd64.s", asmast.WithOpener(nil))
	require.NoError(t, err)
	assert.True(t, confined.Diagnostics.HasErrors())
}

func TestExponentialMacroExpansionStopsAtTheTokenLimit(t *testing.T) {
	t.Parallel()

	var builder strings.Builder
	builder.WriteString("#define A0 x x x x x x x x\n")
	for level := 1; level < 12; level++ {
		previous := "A" + strconv.Itoa(level-1)
		builder.WriteString("#define A" + strconv.Itoa(level) + strings.Repeat(" "+previous, 8) + "\n")
	}
	builder.WriteString("A11\n")
	file := parse(t, "amd64", builder.String())
	require.True(t, file.Diagnostics.HasErrors())
	assert.Equal(t, "token limit of 1048576 exceeded; raise it with asmast.WithMaximumTokens (preprocess.Options.MaximumTokens)", file.Diagnostics.Errors()[0].Message)
	assert.LessOrEqual(t, len(file.Tokens), asmast.DefaultMaximumTokens+1)
}

func TestDefaultIncludesStayInsideTheFileDirectory(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "tree")
	require.NoError(t, os.Mkdir(root, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(parent, "x.h"), []byte("#define X NOP\n"), 0o600))
	for _, include := range []string{"/etc/passwd", "../x.h", filepath.Join(parent, "x.h"), "/dev/stdin", "/dev/zero"} {
		file, err := asmast.ParseFile(t.Context(), filepath.Join(root, "a_amd64.s"), []byte("#include \""+include+"\"\n\tNOP\n"))
		require.NoError(t, err, include)
		require.True(t, file.Diagnostics.HasErrors(), include)
		errorsOnly := file.Diagnostics.Errors()
		require.Len(t, errorsOnly, 1, include)
		assert.Contains(t, errorsOnly[0].Message, "include file not found", include)
		assert.Empty(t, file.Includes, include)
	}

	escaping, err := asmast.ParseFile(t.Context(), filepath.Join(root, "a_amd64.s"), []byte("#include \"../x.h\"\n\tX\n"))
	require.NoError(t, err)
	errorsOnly := escaping.Diagnostics.Errors()
	require.Len(t, errorsOnly, 1)
	assert.Contains(t, errorsOnly[0].Message, `"../x.h" is outside the include roots; add its directory with asmast.WithIncludeDirectories`)
	assert.Contains(t, errorsOnly[0].Message, "asmast.WithOpener(preprocess.OSOpener{})", "every candidate is outside, so both remedies are named")
}

func TestDefaultIncludesNeverRootAtTheFileSystemRoot(t *testing.T) {
	t.Parallel()

	header := filepath.Join(t.TempDir(), "x.h")
	require.NoError(t, os.WriteFile(header, []byte("#define X NOP\n"), 0o600))
	volume := filepath.VolumeName(header) + string(filepath.Separator)
	for _, include := range []string{filepath.ToSlash(header), filepath.ToSlash(strings.TrimPrefix(header, volume))} {
		file, err := asmast.ParseFile(t.Context(), volume+"x_amd64.s", []byte("#include \""+include+"\"\n\tX\n"))
		require.NoError(t, err, include)
		require.True(t, file.Diagnostics.HasErrors(), include)
		assert.Contains(t, file.Diagnostics.Errors()[0].Message, "outside the include roots", include)
		assert.Empty(t, file.Includes, include)
	}
}

func TestDefaultIncludesOfABareNameAreRootedAtTheWorkingDirectory(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "a_amd64.s", []byte("#include \"go.mod\"\n"))
	require.NoError(t, err)
	require.Len(t, file.Includes, 1, "go.mod sits in the working directory of this package's tests")
	assert.Equal(t, "go.mod", file.Includes[0].Name())
}

func TestParseReturnsTheCauseWhenTheContextEndsAfterPreprocessing(t *testing.T) {
	t.Parallel()

	ctx := &checkLimitedContext{remaining: atomic.Int64{}}
	ctx.remaining.Store(1)
	_, err := asmast.ParseFile(ctx, "x_amd64.s", []byte("\tNOP\n"))
	require.ErrorIs(t, err, asmast.ErrCancelled)
	require.ErrorIs(t, err, context.Canceled)
}

func TestParseReturnsTheCauseWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	_, err := asmast.ParseFile(ctx, "x_amd64.s", []byte("\tNOP\n"))
	require.ErrorIs(t, err, asmast.ErrCancelled)
	require.ErrorIs(t, err, cause)
	_, err = asmast.ParseFS(ctx, fstest.MapFS{"x_amd64.s": {Data: []byte("\tNOP\n")}}, "x_amd64.s")
	require.ErrorIs(t, err, asmast.ErrCancelled)
}

func TestParseFSRefusesADirectory(t *testing.T) {
	t.Parallel()

	_, err := asmast.ParseFS(t.Context(), fstest.MapFS{"x_amd64.s/inner": {Data: nil}}, "x_amd64.s")
	require.ErrorIs(t, err, asmast.ErrRead)
}
