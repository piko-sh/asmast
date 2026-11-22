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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/parser"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

type parseOutcome struct {
	tokens []token.Token
	result parser.Result
}

func (o parseOutcome) messages() []string {
	texts := make([]string, 0, len(o.result.Diagnostics))
	for _, diagnostic := range o.result.Diagnostics {
		texts = append(texts, diagnostic.Message)
	}
	return texts
}

func (o parseOutcome) text(node ast.Node) string {
	tokenRange := node.TokenRange()
	var builder strings.Builder
	for _, current := range o.tokens[tokenRange.Start:tokenRange.End] {
		builder.WriteString(current.Text)
	}
	return builder.String()
}

func (o parseOutcome) instructionAt(t *testing.T, index int) *ast.Instruction {
	t.Helper()
	require.Greater(t, len(o.result.Statements), index)
	instruction, ok := o.result.Statements[index].(*ast.Instruction)
	require.True(t, ok, "expected an instruction, found %T", o.result.Statements[index])
	return instruction
}

func parseSource(t *testing.T, goarch, input string) parseOutcome {
	t.Helper()
	return parseConfigured(t, goarch, input, nil)
}

func parseConfigured(t *testing.T, goarch, input string, configure func(*parser.Options)) parseOutcome {
	t.Helper()
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	preprocessed, err := preprocess.Run(t.Context(), source.NewFile("test.s", []byte(input)), preprocess.Options{
		Opener:                   preprocess.MapOpener{},
		Defines:                  nil,
		IncludeDirectories:       nil,
		MaximumTokens:            0,
		MaximumTokenReads:        0,
		MaximumScanWarnings:      0,
		MaximumIncludeBytes:      0,
		MaximumTotalIncludeBytes: 0,
	})
	require.NoError(t, err)
	require.Empty(t, preprocessed.Diagnostics, "the input must preprocess cleanly")
	options := parser.Options{
		Architecture:      architecture,
		PackagePath:       "example.com/p",
		AllowABISelectors: false,
		Truncated:         preprocessed.Fatal,
		Mode:              parser.Strict,
		MaximumDepth:      0,
	}
	if configure != nil {
		configure(&options)
	}
	result, err := parser.Parse(preprocessed.Tokens, options)
	require.NoError(t, err)
	return parseOutcome{tokens: preprocessed.Tokens, result: result}
}

func cleanOperands(t *testing.T, goarch, input string) (parseOutcome, []ast.Operand) {
	t.Helper()
	outcome := parseSource(t, goarch, input)
	require.Empty(t, outcome.result.Diagnostics, outcome.messages())
	require.Len(t, outcome.result.Statements, 1)
	instruction, ok := outcome.result.Statements[0].(*ast.Instruction)
	require.True(t, ok, "expected an instruction, found %T", outcome.result.Statements[0])
	return outcome, instruction.Operands
}

func TestInstructionStatement(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "\n\n\tMOVQ AX, BX ; NOP\n")
	require.Empty(t, outcome.messages())
	require.Len(t, outcome.result.Statements, 2)
	move := outcome.instructionAt(t, 0)
	assert.Equal(t, "MOVQ", move.Mnemonic)
	assert.Equal(t, "MOVQ", move.Canonical)
	assert.False(t, move.Jump)
	assert.Empty(t, move.Suffixes)
	assert.Equal(t, "MOVQAX,BX", outcome.text(move))
	nop := outcome.instructionAt(t, 1)
	assert.Equal(t, "NOP", nop.Mnemonic)
	assert.Empty(t, nop.Operands)
	assert.False(t, outcome.result.Stopped)
}

func TestLabelsAttachToTheNextStatementAndResolveForwardJumps(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "TEXT f(SB), $0\na: b: NOP\n\tJMP a\n\tJMP c\nc:\n\tRET\n")
	require.Empty(t, outcome.messages())
	require.Len(t, outcome.result.Statements, 8)
	first, ok := outcome.result.Statements[1].(*ast.Label)
	require.True(t, ok, "found %T", outcome.result.Statements[1])
	assert.Equal(t, "a", first.Name)
	assert.Equal(t, "a:", outcome.text(first))
	second, ok := outcome.result.Statements[2].(*ast.Label)
	require.True(t, ok)
	assert.Equal(t, "b", second.Name)
	jump := outcome.instructionAt(t, 4)
	assert.True(t, jump.Jump)
	label, ok := jump.Operands[0].(*ast.LabelReference)
	require.True(t, ok, "found %T", jump.Operands[0])
	assert.Equal(t, "a", label.Name)
	assert.Equal(t, int64(0), label.OffsetValue)
}

func TestLabelErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		goarch   string
		input    string
		messages []string
		lines    []int
	}{
		{
			name:     "duplicate label is reported again at the next instruction",
			goarch:   "amd64",
			input:    "a:\nPCDATA $1, $2\na:\nNOP\nNOP\n",
			messages: []string{`label "a" multiply defined`, `label "a" multiply defined`},
			lines:    []int{4, 5},
		},
		{name: "undefined label at end of file", goarch: "amd64", input: "JMP l(SP)\n", messages: []string{"undefined label l"}, lines: []int{2}},
		{name: "undefined label at next text", goarch: "amd64", input: "NOP\n\tJMP l\nTEXT f(SB), $0\nl:\nRET\n", messages: []string{"undefined label l"}, lines: []int{3}},
		{name: "arm64 address of label", goarch: "arm64", input: "ADRP lbl, R1\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "arm64 test bit branch", goarch: "arm64", input: "TBZ $1, R1, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "arm64 three operands without constant", goarch: "arm64", input: "CBZ R1, R2, lbl\n", messages: []string{}, lines: []int{}},
		{name: "ppc64 three operand branch", goarch: "ppc64", input: "BC 12, 2, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "ppc64 four operand branch", goarch: "ppc64", input: "BC 12, 2, R1, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "s390x four operand branch", goarch: "s390x", input: "CMPBEQ R1, R2, R3, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "mips64 branch", goarch: "mips64", input: "BEQ R1, R2, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "riscv64 branch", goarch: "riscv64", input: "BEQ X1, X2, lbl\n", messages: []string{"undefined label lbl"}, lines: []int{2}},
		{name: "jump to symbol", goarch: "amd64", input: "JMP x(SB)\n", messages: []string{}, lines: []int{}},
		{name: "jump through memory", goarch: "amd64", input: "JMP 4(AX)\n", messages: []string{}, lines: []int{}},
		{name: "jump to label with offset", goarch: "amd64", input: "JMP l+4\n", messages: []string{}, lines: []int{}},
		{name: "jump through register", goarch: "amd64", input: "JMP AX\n", messages: []string{}, lines: []int{}},
		{name: "jump with five operands", goarch: "amd64", input: "JMP 1, 2, 3, 4, 5\n", messages: []string{}, lines: []int{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, testCase.goarch, testCase.input)
			assert.Equal(t, testCase.messages, outcome.messages())
			lines := make([]int, 0, len(outcome.result.Diagnostics))
			for _, diagnostic := range outcome.result.Diagnostics {
				lines = append(lines, diagnostic.Location.Start().Line)
				assert.Equal(t, parser.CodeLabel, diagnostic.Code)
				assert.Equal(t, diag.StageResolve, diagnostic.Stage)
			}
			assert.Equal(t, testCase.lines, lines)
		})
	}
}

func TestUndefinedLabelRelatesToTheJump(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "TEXT f(SB), $0\n\tJMP nowhere\nTEXT g(SB), $0\n\tRET\n")
	require.Len(t, outcome.result.Diagnostics, 1)
	diagnostic := outcome.result.Diagnostics[0]
	assert.Equal(t, 3, diagnostic.Location.Start().Line)
	require.Len(t, diagnostic.Related, 1)
	assert.Equal(t, "jump to the label", diagnostic.Related[0].Message)
	assert.Equal(t, 2, diagnostic.Related[0].Location.Start().Line)
}

func TestSuffixesAreValidatedPerArchitecture(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		goarch   string
		input    string
		code     diag.Code
		suffixes []string
		messages []string
	}{
		{name: "arm condition", goarch: "arm", input: "MOVW.P R1, R2", suffixes: []string{"P"}, messages: []string{}},
		{name: "arm two suffixes", goarch: "arm", input: "ADD.S.P R1, R2", suffixes: []string{"S", "P"}, messages: []string{}},
		{name: "amd64 broadcast", goarch: "amd64", input: "VADDPD.BCST Z1, Z2, Z3", suffixes: []string{"BCST"}, messages: []string{}},
		{name: "arm unknown condition", goarch: "arm", input: "MOVW.Q R1, R2", suffixes: []string{"Q"}, messages: []string{`unrecognized condition code .".Q"`}, code: parser.CodeSuffix},
		{name: "architecture without suffix hook", goarch: "loong64", input: "ADDV.P R1, R2", suffixes: []string{"P"}, messages: []string{`unrecognized suffix .".P"`}, code: parser.CodeSuffix},
		{name: "suffix must be an identifier", goarch: "arm", input: "MOVW.$1 R1, R2", suffixes: nil, messages: []string{"instruction suffix expected identifier, found $"}, code: parser.CodeParse},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, testCase.goarch, testCase.input+"\n")
			assert.Equal(t, testCase.messages, outcome.messages())
			if len(testCase.messages) > 0 {
				assert.Equal(t, testCase.code, outcome.result.Diagnostics[0].Code)
			}
			if testCase.suffixes != nil {
				assert.Equal(t, testCase.suffixes, outcome.instructionAt(t, 0).Suffixes)
			}
		})
	}
}

func TestStatementErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		messages []string
		stopped  bool
	}{
		{name: "missing final newline", input: "RET", messages: []string{"unexpected EOF"}, stopped: false},
		{name: "statement must start with identifier", input: "(AX)\nFOO\n", messages: []string{`expected identifier, found "("`}, stopped: true},
		{name: "unknown instruction", input: "FROB AX\n", messages: []string{`unrecognized instruction "FROB"`}, stopped: false},
		{name: "one error per line", input: "FOO; BAR\nBAZ\n", messages: []string{`unrecognized instruction "FOO"`, `unrecognized instruction "BAZ"`}, stopped: false},
		{name: "second colon", input: "MOVQ AX, BX:CX:DX\n", messages: []string{"invalid ':' in operand"}, stopped: false},
		{name: "empty operand between commas", input: "MOVQ AX,, BX\n", messages: []string{"missing operand"}, stopped: false},
		{name: "trailing comma", input: "MOVQ AX,\n", messages: []string{"missing operand"}, stopped: false},
		{name: "word before colon is a label", input: "MOVQ :AX\n", messages: []string{`unrecognized instruction "AX"`}, stopped: false},
		{name: "misplaced build comment", input: "NOP\n\n//go:build linux\n", messages: []string{"misplaced //go:build comment"}, stopped: false},
		{name: "leading build comment", input: "//go:build linux\n\nNOP\n", messages: []string{}, stopped: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, "amd64", testCase.input)
			assert.Equal(t, testCase.messages, outcome.messages())
			assert.Equal(t, testCase.stopped, outcome.result.Stopped)
		})
	}
}

func TestUnknownInstructionIsBadStatement(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "FROB AX, $1\n")
	require.Len(t, outcome.result.Statements, 1)
	expected := &ast.BadStatement{Mnemonic: "FROB", Operands: nil, Start: 0, End: 5}
	assert.Equal(t, expected, outcome.result.Statements[0])
	assert.Equal(t, 1, outcome.result.Diagnostics[0].Location.Start().Line)
	assert.Equal(t, diag.SeverityError, outcome.result.Diagnostics[0].Severity)
}

func TestColonPairIsSwapped(t *testing.T) {
	t.Parallel()

	outcome, operands := cleanOperands(t, "amd64", "IMUL3Q $3, AX:DX\n")
	require.Len(t, operands, 3)
	assert.Equal(t, "DX", outcome.text(operands[1]))
	assert.Equal(t, "AX", outcome.text(operands[2]))
}

func TestMacroExpansionLines(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "amd64", "#define BAD FROB\nNOP\nBAD\n")
	assert.Equal(t, []string{`unrecognized instruction "FROB"`}, outcome.messages())
	assert.Equal(t, 3, outcome.result.Diagnostics[0].Location.Start().Line)
}

func TestTolerantMode(t *testing.T) {
	t.Parallel()

	input := "(AX)\nFROB AX, $1\nMOVQ (AX)(BX*3), CX\nMOVQ AX, BX\n"
	strict := parseSource(t, "amd64", input)
	assert.Equal(t, []string{`expected identifier, found "("`}, strict.messages())
	assert.Empty(t, strict.result.Statements)
	assert.True(t, strict.result.Stopped)

	tolerant := parseConfigured(t, "amd64", input, func(options *parser.Options) {
		options.Mode = parser.Tolerant
	})
	assert.Equal(t, []string{`expected identifier, found "("`, `unrecognized instruction "FROB"`, "bad scale: 3"}, tolerant.messages())
	for _, diagnostic := range tolerant.result.Diagnostics {
		assert.Equal(t, diag.SeverityWarning, diagnostic.Severity)
	}
	assert.False(t, tolerant.result.Stopped)
	require.Len(t, tolerant.result.Statements, 3)
	frob := tolerant.instructionAt(t, 0)
	assert.Equal(t, "FROB", frob.Mnemonic)
	assert.Empty(t, frob.Canonical)
	require.Len(t, frob.Operands, 2)
	assert.IsType(t, &ast.Register{}, frob.Operands[0])
	assert.IsType(t, &ast.Immediate{}, frob.Operands[1])
	move := tolerant.instructionAt(t, 1)
	assert.IsType(t, &ast.BadOperand{}, move.Operands[0])
	assert.IsType(t, &ast.Register{}, tolerant.instructionAt(t, 2).Operands[0])
}

func TestTruncatedStreamSuppressesEndErrors(t *testing.T) {
	t.Parallel()

	strict := parseSource(t, "amd64", "NOP\nRET")
	assert.Equal(t, []string{"unexpected EOF"}, strict.messages())

	truncated := parseConfigured(t, "amd64", "NOP\nRET", func(options *parser.Options) {
		options.Truncated = true
	})
	assert.Empty(t, truncated.messages())
	assert.Len(t, truncated.result.Statements, 1)

	pending := parseConfigured(t, "amd64", "JMP l\nRET", func(options *parser.Options) {
		options.Truncated = true
	})
	assert.Empty(t, pending.messages(), "nothing is reported once the cut-short stream has been read to its end")
}

func TestParseSafetyAndEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("missing architecture is an error", func(t *testing.T) {
		t.Parallel()

		for _, architecture := range []*arch.Architecture{nil, new(arch.Architecture)} {
			result, err := parser.Parse(nil, parser.Options{
				Architecture:      architecture,
				PackagePath:       "",
				AllowABISelectors: false,
				Truncated:         false,
				Mode:              parser.Strict,
				MaximumDepth:      0,
			})
			require.ErrorIs(t, err, parser.ErrMissingArchitecture)
			assert.True(t, result.Stopped)
			assert.Empty(t, result.Diagnostics)
		}
	})

	t.Run("empty and non-EOF streams terminate cleanly", func(t *testing.T) {
		t.Parallel()

		architecture, err := architectures.New("amd64")
		require.NoError(t, err)
		empty, err := parser.Parse(nil, parser.Options{
			Architecture:      architecture,
			PackagePath:       "",
			AllowABISelectors: false,
			Truncated:         false,
			Mode:              parser.Strict,
			MaximumDepth:      0,
		})
		require.NoError(t, err)
		assert.False(t, empty.Stopped)
		assert.Empty(t, empty.Diagnostics)

		nonEOF, err := parser.Parse([]token.Token{
			{File: nil, Expansion: nil, Text: "NOP", Span: source.Span{Start: 0, End: 3}, Kind: token.Identifier},
		}, parser.Options{
			Architecture:      architecture,
			PackagePath:       "",
			AllowABISelectors: false,
			Truncated:         false,
			Mode:              parser.Strict,
			MaximumDepth:      0,
		})
		require.NoError(t, err)
		assert.False(t, nonEOF.Stopped)
		require.Len(t, nonEOF.Diagnostics, 1)
		assert.Equal(t, "unexpected EOF", nonEOF.Diagnostics[0].Message)
	})

	t.Run("nested vector length multiple respects depth and avoids panic", func(t *testing.T) {
		t.Parallel()

		emptyTail := parseSource(t, "arm64", "MOVD (VL*1)(VL*2), R0\n")
		assert.Equal(t, []string{"empty operand: cannot happen"}, emptyTail.messages())

		deep := parseConfigured(t, "arm64", "MOVD "+strings.Repeat("(VL*1)", 32)+"(R0), R1\n", func(options *parser.Options) {
			options.MaximumDepth = 8
		})
		assert.Contains(t, deep.messages(), "expression nesting exceeds 8 levels; raise it with asmast.WithMaximumExpressionDepth, up to 100000")
	})

	t.Run("failed symbol attribute in TEXT returns BadStatement", func(t *testing.T) {
		t.Parallel()

		parsed := parseSource(t, "amd64", "TEXT ·f<ABIInternal>(SB), $0\n")
		require.Len(t, parsed.result.Statements, 1)
		assert.IsType(t, &ast.BadStatement{}, parsed.result.Statements[0])
		require.NotEmpty(t, parsed.result.Diagnostics)
	})
}
