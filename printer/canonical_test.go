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

package printer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/internal/conformance"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/printer"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

func parseFor(t *testing.T, goarch, content string) *ast.File {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "canonical.s", []byte(content),
		asmast.WithGOARCH(goarch),
		asmast.WithOpener(preprocess.MapOpener{"local.h": []byte("\tNOP\n")}))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	return file
}

func expansionAt(file *source.File, start, end int) *source.Expansion {
	return &source.Expansion{
		Parent:       nil,
		Macro:        "M",
		Site:         source.Location{File: file, Span: source.Span{Start: start, End: end}},
		Definition:   source.Location{File: nil, Span: source.Span{Start: 0, End: 0}},
		ReportedLine: 0,
	}
}

func expandedToken(text string, kind token.Kind, expansion *source.Expansion) token.Token {
	return token.Token{File: nil, Expansion: expansion, Text: text, Span: source.Span{Start: 0, End: 0}, Kind: kind}
}

func TestStatement(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		goarch   string
		content  string
		expected []string
	}{
		{name: "label", goarch: "amd64", content: "loop:\n", expected: []string{"loop:"}},
		{name: "instruction without operands", goarch: "amd64", content: "   RET   \n", expected: []string{"\tRET"}},
		{name: "operands are separated by comma and space", goarch: "amd64", content: "MOVQ  a+0(FP) ,AX\n", expected: []string{"\tMOVQ\ta+0(FP), AX"}},
		{name: "text is not indented", goarch: "amd64", content: "  TEXT ·f(SB),0,$8-16\n", expected: []string{"TEXT\t·f(SB), 0, $8-16"}},
		{name: "data and globl are not indented", goarch: "amd64", content: " DATA x<>+0(SB)/8,$1\n GLOBL x<>(SB),8,$8\n", expected: []string{"DATA\tx<>+0(SB)/8, $1", "GLOBL\tx<>(SB), 8, $8"}},
		{name: "suffixes join the word", goarch: "arm", content: "MOVM.IA [R0, R2-R3, g], (R1)\n", expected: []string{"\tMOVM.IA\t[R0,R2-R3,g], (R1)"}},
		{name: "expression spaces are removed", goarch: "amd64", content: "MOVQ $( 1 << 3 | 4 ), AX\n", expected: []string{"\tMOVQ\t$(1<<3|4), AX"}},
		{name: "adjacent minus signs stay distinct", goarch: "amd64", content: "MOVQ $(1 - -1), AX\n", expected: []string{"\tMOVQ\t$(1--1), AX"}},
		{name: "macro operand keeps its spelling", goarch: "amd64", content: "#define REG AX\n\nMOVQ REG ,BX\n", expected: []string{"\tMOVQ\tREG, BX"}},
		{name: "macro arguments keep their spelling", goarch: "amd64", content: "#define ADDR(r) 8(r)\n\nMOVQ ADDR( SI ),AX\n", expected: []string{"\tMOVQ\tADDR( SI ), AX"}},
		{name: "partly expanded operand", goarch: "amd64", content: "#define TWO 2\n\nMOVQ $(1 + TWO), AX\n", expected: []string{"\tMOVQ\t$(1 + TWO), AX"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parseFor(t, testCase.goarch, testCase.content)
			var rendered []string
			for _, statement := range file.Statements {
				rendered = append(rendered, printer.Statement(file, statement))
			}
			assert.Equal(t, testCase.expected, rendered)
		})
	}
}

func TestOperandJoinsExpandedTokens(t *testing.T) {
	t.Parallel()

	content := source.NewFile("site.s", []byte("ONE TWO\n"))
	testCases := []struct {
		name     string
		expected string
		tokens   []token.Token
	}{
		{
			name:     "tokens without a site file that would merge get a space",
			tokens:   []token.Token{expandedToken("1", token.Integer, expansionAt(nil, 0, 0)), expandedToken("2", token.Integer, expansionAt(nil, 0, 0))},
			expected: "1 2",
		},
		{
			name: "tokens without a site file that stay distinct are joined",
			tokens: []token.Token{
				expandedToken("x", token.Identifier, expansionAt(nil, 0, 0)),
				expandedToken("+", '+', expansionAt(nil, 0, 0)),
				expandedToken("8", token.Integer, expansionAt(nil, 0, 0)),
			},
			expected: "x+8",
		},
		{
			name:     "sites out of order fall back to token text",
			tokens:   []token.Token{expandedToken("A", token.Identifier, expansionAt(content, 4, 7)), expandedToken("B", token.Identifier, expansionAt(content, 0, 3))},
			expected: "A B",
		},
		{
			name:     "sites in order use the source spelling",
			tokens:   []token.Token{expandedToken("A", token.Identifier, expansionAt(content, 0, 3)), expandedToken("B", token.Identifier, expansionAt(content, 4, 7))},
			expected: "ONE TWO",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := &ast.File{
				Source:      content,
				Macros:      nil,
				GOARCH:      "amd64",
				PackagePath: "",
				Tokens:      testCase.tokens,
				Statements:  nil,
				Comments:    nil,
				Directives:  nil,
				Disabled:    nil,
				Includes:    nil,
				Diagnostics: nil,
			}
			tokenRange := ast.Range{Start: 0, End: len(testCase.tokens)}
			operand := &ast.BadOperand{Range: tokenRange}
			assert.Equal(t, testCase.expected, printer.Operand(file, operand))
		})
	}
}

func TestFormatCanonicalForm(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		content  string
		expected string
	}{
		{name: "crlf becomes lf", content: "MOVQ AX, BX\r\nRET\r\n", expected: "\tMOVQ\tAX, BX\n\tRET\n"},
		{name: "blank lines are kept", content: "\n\nNOP\n\n", expected: "\n\n\tNOP\n\n"},
		{name: "label and statements on one line", content: "loop: NOP ; NOP // c\n", expected: "loop:\n\tNOP; NOP\t// c\n"},
		{name: "label with comment", content: "loop: // only\n", expected: "loop:\t// only\n"},
		{name: "label in the middle of a line", content: "NOP; loop: NOP\n", expected: "\tNOP\nloop:\n\tNOP\n"},
		{name: "comment lines keep their text", content: "  // note   \n\tNOP\n", expected: "  // note\n\tNOP\n"},
		{name: "multi-line block comment is kept", content: "/* a\n b */ NOP\nRET  \n", expected: "/* a\n b */ NOP\n\tRET\n"},
		{name: "build constraint is kept", content: "//go:build amd64   \n\nRET\n", expected: "//go:build amd64\n\n\tRET\n"},
		{name: "disabled region is kept", content: "#ifdef NOPE\n  junk   here  \n#endif\n\nRET\n", expected: "#ifdef NOPE\n  junk   here\n#endif\n\n\tRET\n"},
		{name: "macro invocation is kept", content: "#define TWICE NOP; \\\n  NOP\n\n  TWICE   \n", expected: "#define TWICE NOP; \\\n  NOP\n\n  TWICE\n"},
		{name: "macro word is kept", content: "#define TEXTW TEXT\n\nTEXTW   f(SB), 0, $0\n", expected: "#define TEXTW TEXT\n\nTEXTW   f(SB), 0, $0\n"},
		{name: "macro operand is rewritten", content: "#define REG AX\n\n  MOVQ   REG ,BX\n", expected: "#define REG AX\n\n\tMOVQ\tREG, BX\n"},
		{name: "line straight after an include is rewritten", content: "#include \"textflag.h\"\nRET\n", expected: "#include \"textflag.h\"\n\tRET\n"},
		{name: "line straight after a define is rewritten", content: "#define REG AX\n  MOVQ   REG ,BX\n", expected: "#define REG AX\n\tMOVQ\tREG, BX\n"},
		{name: "line straight after an endif is rewritten", content: "#ifdef NOPE\n#endif\n  RET\n", expected: "#ifdef NOPE\n#endif\n\tRET\n"},
		{name: "one-line block comment is kept", content: "NOP /* c */\n", expected: "NOP /* c */\n"},
		{name: "block comment inside a statement is kept", content: "MOVQ /* src */ AX, BX\n", expected: "MOVQ /* src */ AX, BX\n"},
		{name: "included statements leave the include alone", content: "#include \"local.h\"\n\nRET\n", expected: "#include \"local.h\"\n\n\tRET\n"},
		{name: "multi-operand macro is kept verbatim", content: "#define PAIR AX, BX\nMOVQ PAIR\n", expected: "#define PAIR AX, BX\nMOVQ PAIR\n"},
		{name: "multi-line macro call preserves end line", content: "#define APPLY(a, b) MOVQ a, b\nAPPLY(AX, /*\n*/ BX); RET\nNOP\n", expected: "#define APPLY(a, b) MOVQ a, b\nAPPLY(AX, /*\n*/ BX); RET\n\tNOP\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file := parseFor(t, "amd64", testCase.content)
			assert.Equal(t, testCase.expected, string(printer.Format(file)))
		})
	}
}

func TestFormatIsIdempotent(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		content string
	}{
		{name: "amd64 function", goarch: "amd64", content: "#include \"textflag.h\"\n\nTEXT ·f(SB),NOSPLIT,$0-8\n  MOVQ x+0(FP),AX ; ADDQ $1 , AX // add\nloop: JMP loop\n"},
		{name: "arm64 operands", goarch: "arm64", content: "  ADD R1.UXTW<<2 ,R2,R3\n VLD1 (R0),[V1.B16 , V2.B16]\n"},
		{name: "arm lists", goarch: "arm", content: "MOVM.IA [R0 , R2-R3, g] , (R1)\nMOVW R1 -> R2, R3\n"},
		{name: "macros", goarch: "amd64", content: "#define REG AX\n#define TWICE NOP; NOP\n\nMOVQ REG , BX\n  TWICE\n"},
		{name: "comments", goarch: "amd64", content: "/* a\n b */\n// c\nNOP // d\n"},
		{name: "crlf", goarch: "amd64", content: "NOP\r\nRET\r\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			first := printer.Format(parseFor(t, testCase.goarch, testCase.content))
			second := printer.Format(parseFor(t, testCase.goarch, string(first)))
			assert.Equal(t, string(first), string(second))
		})
	}
}

func parse(t *testing.T, content string) *ast.File {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte(content))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	return file
}

func TestFormatCanonicalisesSpacingAndKeepsComments(t *testing.T) {
	t.Parallel()

	input := "#include \"textflag.h\"\n\n// add\nTEXT   ·add(SB),NOSPLIT,$0-24\n  MOVQ a+0(FP) ,AX   // load\nloop:   ADDQ $1,AX ; JMP loop\n\tNO_LOCAL_POINTERS\n   RET   \n"
	file := parse(t, "#include \"funcdata.h\"\n"+input)
	formatted := string(printer.Format(file))
	expected := "#include \"funcdata.h\"\n#include \"textflag.h\"\n\n// add\nTEXT\t·add(SB), NOSPLIT, $0-24\n\tMOVQ\ta+0(FP), AX\t// load\nloop:\n\tADDQ\t$1, AX; JMP\tloop\n\tNO_LOCAL_POINTERS\n\tRET\n"
	assert.Equal(t, expected, formatted)
	require.NoError(t, conformance.FormatRoundTrip(file, tables(t), func(content []byte) (*ast.File, error) {
		return asmast.ParseFile(t.Context(), "x_amd64.s", content)
	}))
}

func TestStatementAndOperandRenderTheirTokens(t *testing.T) {
	t.Parallel()

	file := parse(t, "VADDPD.RN_SAE.Z Z1 , Z2 , K1 , Z3\n")
	assert.Equal(t, "\tVADDPD.RN_SAE.Z\tZ1, Z2, K1, Z3", printer.Statement(file, file.Statements[0]))
	assert.Equal(t, "K1", printer.Operand(file, ast.OperandsOf(file.Statements[0])[2]))
}

func TestFormatKeepsAnUnterminatedLastLineUnterminated(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_386.s", []byte("RET"), asmast.WithTolerant())
	require.NoError(t, err)
	formatted := printer.Format(file)
	assert.Equal(t, "RET", string(formatted))
	again, err := asmast.ParseFile(t.Context(), "x_386.s", formatted, asmast.WithTolerant())
	require.NoError(t, err)
	assert.Equal(t, formatted, printer.Format(again))
}

func TestStatementRendersATypedNilStatementAsEmpty(t *testing.T) {
	t.Parallel()

	file := parse(t, "MOVQ AX, BX\n")
	assert.Empty(t, printer.Statement(file, (*ast.Label)(nil)))
}

func TestFormatKeepsARewrittenLastLineUnterminated(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "label after a statement", input: "TEXT ·f(SB), $0\n\tRET\nx:", expected: "TEXT\t·f(SB), $0\n\tRET\nx:"},
		{name: "statement with a trailing semicolon", input: "\tRET;", expected: "\tRET"},
		{name: "terminated last line", input: "\tRET  \n", expected: "\tRET\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte(testCase.input), asmast.WithTolerant())
			require.NoError(t, err)
			formatted := printer.Format(file)
			assert.Equal(t, testCase.expected, string(formatted))
			again, err := asmast.ParseFile(t.Context(), "x_amd64.s", formatted, asmast.WithTolerant())
			require.NoError(t, err)
			assert.Equal(t, formatted, printer.Format(again))
		})
	}
}

func TestFormatKeepsLinesWithDiagnosticsAsWritten(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_386.s", []byte("DATA )(/0,0\n\tMOVL  AX ,BX\n"), asmast.WithTolerant())
	require.NoError(t, err)
	formatted := printer.Format(file)
	assert.Equal(t, "DATA )(/0,0\n\tMOVL\tAX, BX\n", string(formatted))
	again, err := asmast.ParseFile(t.Context(), "x_386.s", formatted, asmast.WithTolerant())
	require.NoError(t, err)
	assert.Equal(t, formatted, printer.Format(again))
}
