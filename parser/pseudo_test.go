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

package parser_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/parser"
)

func cleanStatements(t *testing.T, input string) []ast.Statement {
	t.Helper()
	outcome := parseSource(t, "amd64", input)
	require.Empty(t, outcome.result.Diagnostics, outcome.messages())
	return outcome.result.Statements
}

func TestTextRecordsSymbolFlagsAndFrame(t *testing.T) {
	t.Parallel()

	statements := cleanStatements(t, "TEXT ·f(SB), 4, $16-8\n")
	require.Len(t, statements, 1)
	text, ok := statements[0].(*ast.Text)
	require.True(t, ok, "found %T", statements[0])
	require.NotNil(t, text.Symbol)
	assert.Equal(t, "example.com/p.f", text.Symbol.Symbol.Qualified)
	assert.Equal(t, int64(4), text.FlagsValue)
	assert.Equal(t, &ast.FrameSize{Start: 8, End: 12, Frame: 16, Arguments: 8}, text.Frame)
	assert.True(t, text.Frame.HasArguments())
	assert.Len(t, text.Operands, 3)
	assert.Equal(t, ast.Range{Start: 0, End: 12}, text.Range)
	flags, ok := text.Flags.(*ast.Immediate)
	require.True(t, ok)
	assert.Equal(t, uint64(4), flags.Value)
}

func TestTextFrameForms(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		input     string
		frame     int64
		arguments int64
	}{
		{name: "frame only", input: "TEXT f(SB), $32\n", frame: 32, arguments: ast.ArgumentSizeUnknown},
		{name: "negative frame", input: "TEXT f(SB), $-8\n", frame: -8, arguments: ast.ArgumentSizeUnknown},
		{name: "frame and arguments", input: "TEXT f(SB), $8-16\n", frame: 8, arguments: 16},
		{name: "abi internal with nosplit", input: "TEXT f<ABIInternal>(SB), 4, $0\n", frame: 0, arguments: ast.ArgumentSizeUnknown},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseConfigured(t, "amd64", testCase.input, func(options *parser.Options) {
				options.AllowABISelectors = true
			})
			require.Empty(t, outcome.messages())
			text, ok := outcome.result.Statements[0].(*ast.Text)
			require.True(t, ok)
			assert.Equal(t, testCase.frame, text.Frame.Frame)
			assert.Equal(t, testCase.arguments, text.Frame.Arguments)
			assert.Equal(t, text.Flags != nil, len(text.Operands) == 3, "flags are present exactly when written")
		})
	}
}

func TestDataRecordsTargetSizeAndValue(t *testing.T) {
	t.Parallel()

	statements := cleanStatements(t, "DATA x<>+0(SB)/4, $1\nDATA x<>+4(SB)/4, $\"abcd\"\nDATA x<>+8(SB)/8, $1.5\nDATA x<>+16(SB)/8, $y(SB)\n")
	require.Len(t, statements, 4)
	data, ok := statements[0].(*ast.Data)
	require.True(t, ok, "found %T", statements[0])
	assert.Equal(t, 4, data.Target.Size)
	assert.Equal(t, ast.Range{Start: 1, End: 11}, data.Target.Range)
	assert.Equal(t, "x", data.Target.Memory.Symbol.Qualified)
	assert.True(t, data.Target.Memory.Symbol.Static)
	assert.Equal(t, uint64(1), data.Value.(*ast.Immediate).Value)
	assert.Len(t, data.Operands, 2)
	assert.IsType(t, &ast.StringImmediate{}, statements[1].(*ast.Data).Value)
	assert.IsType(t, &ast.FloatImmediate{}, statements[2].(*ast.Data).Value)
	assert.IsType(t, &ast.Memory{}, statements[3].(*ast.Data).Value)
}

func TestGloblRecordsSymbolFlagsAndSize(t *testing.T) {
	t.Parallel()

	statements := cleanStatements(t, "GLOBL x<>(SB), 8, $16\nGLOBL y(SB), $24\n")
	require.Len(t, statements, 2)
	withFlags, ok := statements[0].(*ast.Globl)
	require.True(t, ok, "found %T", statements[0])
	assert.Equal(t, int64(8), withFlags.FlagsValue)
	assert.Equal(t, int64(16), withFlags.SizeValue)
	assert.NotNil(t, withFlags.Flags)
	assert.Len(t, withFlags.Operands, 3)
	assert.Equal(t, "x", withFlags.Symbol.Symbol.Name)
	withoutFlags, ok := statements[1].(*ast.Globl)
	require.True(t, ok)
	assert.Nil(t, withoutFlags.Flags)
	assert.Equal(t, int64(24), withoutFlags.SizeValue)
	assert.Len(t, withoutFlags.Operands, 2)
}

func TestFunctionDataPseudoInstructions(t *testing.T) {
	t.Parallel()

	statements := cleanStatements(t, "PCDATA $1, $2\nFUNCDATA $3, x+8(SB)\nPCALIGN $16\n")
	require.Len(t, statements, 3)
	pcdata, ok := statements[0].(*ast.Pcdata)
	require.True(t, ok, "found %T", statements[0])
	assert.Equal(t, uint64(1), pcdata.Key.(*ast.Immediate).Value)
	assert.Equal(t, uint64(2), pcdata.Value.(*ast.Immediate).Value)
	assert.Equal(t, ast.Range{Start: 0, End: 6}, pcdata.Range)
	funcdata, ok := statements[1].(*ast.Funcdata)
	require.True(t, ok, "found %T", statements[1])
	assert.Equal(t, uint64(3), funcdata.Index.(*ast.Immediate).Value)
	assert.Equal(t, int64(8), funcdata.Symbol.(*ast.Memory).OffsetValue)
	pcalign, ok := statements[2].(*ast.Pcalign)
	require.True(t, ok, "found %T", statements[2])
	assert.Equal(t, uint64(16), pcalign.Alignment.(*ast.Immediate).Value)
	assert.Len(t, pcalign.Operands, 1)
}

func TestPseudoErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		input   string
		message string
	}{
		{name: "text operand count", input: "TEXT f(SB)", message: "expect two or three operands for TEXT"},
		{name: "text flags immediate", input: "TEXT f(SB), $0, $0", message: "TEXT: expected integer constant; found $0"},
		{name: "text flags register", input: "TEXT f(SB), AX, $0", message: "TEXT: expected integer constant; found AX"},
		{name: "text register symbol", input: "TEXT AX, $0", message: `TEXT symbol "<erroneous symbol>" must be a symbol(SB)`},
		{name: "text offset symbol", input: "TEXT f+8(SB), $0", message: `TEXT symbol "f" must not be offset from SB`},
		{name: "text frame symbol", input: "TEXT f(SB), $x", message: "TEXT f: frame size must be an immediate constant"},
		{name: "text frame without prefix", input: "TEXT f(SB), 0, 8", message: "TEXT f: frame size must be an immediate constant"},
		{name: "text frame lone minus", input: "TEXT f(SB), $-", message: "TEXT f: frame size must be an immediate constant"},
		{name: "text argument sign", input: "TEXT f(SB), $8+16", message: "TEXT f: argument size must be of form -integer"},
		{name: "text frame overflow", input: "TEXT f(SB), $99999999999999999999", message: `strconv.ParseInt: parsing "99999999999999999999": value out of range`},
		{name: "text argument overflow", input: "TEXT f(SB), $8-99999999999999999999", message: `strconv.ParseInt: parsing "99999999999999999999": value out of range`},
		{name: "data size missing", input: "DATA x(SB), $1", message: "expect /size for DATA argument"},
		{name: "data operand count", input: "DATA x(SB)/8", message: "expect two operands for DATA"},
		{name: "data size overflow", input: "DATA x(SB)/99999999999999999999, $1", message: `bad size for DATA argument: "99999999999999999999"`},
		{name: "data register symbol", input: "DATA AX/8, $1", message: `DATA symbol "<erroneous symbol>" must be a symbol(SB)`},
		{name: "data register value", input: "DATA x(SB)/8, AX", message: "DATA value must be an immediate constant or address"},
		{name: "data int size", input: "DATA x(SB)/3, $1", message: "bad int size for DATA argument: 3"},
		{name: "data float size", input: "DATA x(SB)/2, $1.5", message: "bad float size for DATA argument: 2"},
		{name: "data address size", input: "DATA x(SB)/4, $y(SB)", message: "bad addr size for DATA argument: 4"},
		{name: "data overlap", input: "DATA x<>+8(SB)/8, $1\nDATA x<>+0(SB)/8, $2", message: "overlapping DATA entry for x"},
		{name: "globl operand count", input: "GLOBL x(SB)", message: "expect two or three operands for GLOBL"},
		{name: "globl size without prefix", input: "GLOBL x(SB), 16", message: "GLOBL: expected immediate constant; found 16"},
		{name: "globl flags register", input: "GLOBL x(SB), AX, $16", message: "GLOBL: expected integer constant; found AX"},
		{name: "globl offset", input: "GLOBL x+8(SB), $16", message: `GLOBL symbol "x" must not be offset from SB`},
		{name: "globl parameter", input: "GLOBL x(FP), $16", message: `GLOBL symbol "x" must be a symbol(SB)`},
		{name: "globl scaled", input: "GLOBL x(SB)(AX*2), $16", message: `GLOBL symbol "x" must be a symbol(SB)`},
		{name: "pcdata operand count", input: "PCDATA $1", message: "expect two operands for PCDATA"},
		{name: "pcdata key without prefix", input: "PCDATA 1, $2", message: "PCDATA: expected immediate constant; found 1"},
		{name: "pcdata register value", input: "PCDATA $1, AX", message: "PCDATA: expected immediate constant; found AX"},
		{name: "pcdata symbol value", input: "PCDATA $1, x(SB)", message: "PCDATA: expected immediate constant; found x(SB)"},
		{name: "funcdata operand count", input: "FUNCDATA $1", message: "expect two operands for FUNCDATA"},
		{name: "funcdata register index", input: "FUNCDATA AX, x(SB)", message: "FUNCDATA: expected immediate constant; found AX"},
		{name: "funcdata immediate symbol", input: "FUNCDATA $1, $2", message: `FUNCDATA symbol "<erroneous symbol>" must be a symbol(SB)`},
		{name: "pcalign operand count", input: "PCALIGN $16, $8", message: "expect one operand for PCALIGN"},
		{name: "pcalign register", input: "PCALIGN AX", message: "PCALIGN: expected immediate constant; found AX"},
		{name: "pcalign memory", input: "PCALIGN 8(AX)(BX*2)", message: "PCALIGN: expected immediate constant; found 8(AX)(BX*2)"},
		{name: "pcalign register list", input: "PCALIGN [X0-X3]", message: "PCALIGN: expected immediate constant; found [X0-X3]"},
		{name: "pcalign label after jump", input: "JMP l\nPCALIGN l", message: "PCALIGN: expected immediate constant; found l"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, "amd64", testCase.input+"\n")
			assert.Equal(t, []string{testCase.message}, outcome.messages())
			last := outcome.result.Diagnostics[len(outcome.result.Diagnostics)-1]
			assert.Equal(t, parser.CodePseudo, last.Code)
			assert.Equal(t, diag.StagePseudo, last.Stage)
			assert.Equal(t, diag.SeverityError, last.Severity)
		})
	}
}

func TestPseudoFailuresYieldBadStatements(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "GLOBL x(SB), 16\nTEXT f(SB)\n")
	require.Len(t, outcome.result.Statements, 2)
	globl, ok := outcome.result.Statements[0].(*ast.BadStatement)
	require.True(t, ok, "found %T", outcome.result.Statements[0])
	assert.Equal(t, "GLOBL", globl.Mnemonic)
	assert.Len(t, globl.Operands, 2)
	assert.Equal(t, ast.Range{Start: 0, End: 7}, globl.Range)
	text, ok := outcome.result.Statements[1].(*ast.BadStatement)
	require.True(t, ok, "found %T", outcome.result.Statements[1])
	assert.Equal(t, "TEXT", text.Mnemonic)
	assert.Empty(t, text.Operands)
}

func TestPseudoAfterJumpTakesLabels(t *testing.T) {
	t.Parallel()

	statements := cleanStatements(t, "JMP l\nGLOBL x(SB), l, $8\nl: RET\n")
	require.Len(t, statements, 4)
	globl, ok := statements[1].(*ast.Globl)
	require.True(t, ok, "found %T", statements[1])
	assert.IsType(t, &ast.LabelReference{}, globl.Flags)
	assert.Equal(t, int64(0), globl.FlagsValue)
}

func TestABIInternalRequiresNosplit(t *testing.T) {
	t.Parallel()

	outcome := parseConfigured(t, "amd64", "TEXT ·f<ABIInternal>(SB), 0, $0\n", func(options *parser.Options) {
		options.AllowABISelectors = true
	})
	assert.Equal(t, []string{`TEXT "example.com/p.f": ABIInternal requires NOSPLIT`}, outcome.messages())
}
