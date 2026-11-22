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
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/parser"
	"piko.sh/asmast/token"
)

func immediateOf(t *testing.T, expression string) (parseOutcome, *ast.Immediate) {
	t.Helper()
	outcome, operands := cleanOperands(t, "amd64", "MOVQ $"+expression+", AX\n")
	require.Len(t, operands, 2)
	immediate, ok := operands[0].(*ast.Immediate)
	require.True(t, ok, "expected an immediate, found %T", operands[0])
	return outcome, immediate
}

func literal(text string, at int, value uint64) *ast.IntegerLiteral {
	return &ast.IntegerLiteral{Text: text, Start: at, End: at + 1, Value: value}
}

func TestExpressionValues(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		expression string
		expected   uint64
	}{
		{name: "multiplication binds tighter than addition", expression: "1+2*3", expected: 7},
		{name: "parentheses group", expression: "(1+2)*3", expected: 9},
		{name: "subtraction wraps", expression: "1-2", expected: math.MaxUint64},
		{name: "bitwise or", expression: "12|3", expected: 15},
		{name: "bitwise xor", expression: "12^4", expected: 8},
		{name: "bitwise and", expression: "12&4", expected: 4},
		{name: "division", expression: "17/5", expected: 3},
		{name: "modulo", expression: "17%5", expected: 2},
		{name: "left shift after product", expression: "2*1<<3", expected: 16},
		{name: "left shift ends the term", expression: "1<<3|4", expected: 12},
		{name: "right shift is right associative", expression: "64>>2>>1", expected: 32},
		{name: "right shift count is a whole term", expression: "256>>1*2", expected: 64},
		{name: "left shift into the high bit", expression: "1<<63", expected: 1 << 63},
		{name: "negation", expression: "-1", expected: math.MaxUint64},
		{name: "complement", expression: "~0", expected: math.MaxUint64},
		{name: "unary plus", expression: "+5", expected: 5},
		{name: "double negation", expression: "-(-3)", expected: 3},
		{name: "character", expression: "'a'", expected: 97},
		{name: "multibyte character", expression: "'é'", expected: 0xE9},
		{name: "escaped character", expression: `'é'`, expected: 0xE9},
		{name: "hexadecimal", expression: "0x10", expected: 16},
		{name: "octal", expression: "010", expected: 8},
		{name: "binary", expression: "0b101", expected: 5},
		{name: "largest unsigned value", expression: "18446744073709551615", expected: math.MaxUint64},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, immediate := immediateOf(t, testCase.expression)
			assert.Equal(t, testCase.expected, immediate.Value)
			assert.Equal(t, '$', immediate.Prefix)
		})
	}
}

func TestExpressionTreeFollowsPrecedence(t *testing.T) {
	t.Parallel()

	outcome, immediate := immediateOf(t, "(1+2*3)")
	expected := &ast.ParenExpression{
		Inner: &ast.BinaryExpression{
			Left: literal("1", 3, 1),
			Right: &ast.BinaryExpression{
				Left:  literal("2", 5, 2),
				Right: literal("3", 7, 3),
				Start: 5, End: 8,
				Operator: '*',
			},
			Start: 3, End: 8,
			Operator: '+',
		},
		Start: 2, End: 9,
	}
	assert.Equal(t, expected, immediate.Expression)
	assert.Equal(t, ast.Range{Start: 1, End: 9}, immediate.Range)
	assert.Equal(t, "$(1+2*3)", outcome.text(immediate))
	assert.Equal(t, uint64(7), immediate.Value)
}

func TestExpressionShiftQuirks(t *testing.T) {
	t.Parallel()

	_, leftShift := immediateOf(t, "1<<3|4")
	expectedLeft := &ast.BinaryExpression{
		Left: &ast.BinaryExpression{
			Left:  literal("1", 2, 1),
			Right: literal("3", 4, 3),
			Start: 2, End: 5,
			Operator: token.LeftShift,
		},
		Right: literal("4", 6, 4),
		Start: 2, End: 7,
		Operator: '|',
	}
	assert.Equal(t, expectedLeft, leftShift.Expression)

	_, rightShift := immediateOf(t, "64>>2>>1")
	expectedRight := &ast.BinaryExpression{
		Left: literal("64", 2, 64),
		Right: &ast.BinaryExpression{
			Left:  literal("2", 4, 2),
			Right: literal("1", 6, 1),
			Start: 4, End: 7,
			Operator: token.RightShift,
		},
		Start: 2, End: 7,
		Operator: token.RightShift,
	}
	assert.Equal(t, expectedRight, rightShift.Expression)
}

func TestExpressionUnaryAndCharacterNodes(t *testing.T) {
	t.Parallel()

	_, negated := immediateOf(t, "-'a'")
	expected := &ast.UnaryExpression{
		Operand: &ast.CharLiteral{Text: "'a'", Start: 3, End: 4, Value: 97},
		Start:   2, End: 4,
		Operator: '-',
	}
	assert.Equal(t, expected, negated.Expression)
	assert.Equal(t, uint64(math.MaxUint64-96), negated.Value)

	_, complemented := immediateOf(t, "~1")
	unary, ok := complemented.Expression.(*ast.UnaryExpression)
	require.True(t, ok)
	assert.Equal(t, token.Kind('~'), unary.Operator)
	assert.Equal(t, uint64(math.MaxUint64-1), complemented.Value)
}

func TestExpressionErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		expression string
		message    string
	}{
		{name: "division by zero", expression: "1/0", message: "division by zero"},
		{name: "modulo by zero", expression: "1%0", message: "modulo by zero"},
		{name: "divide of high bit value", expression: "-1/2", message: "divide of value with high bit set"},
		{name: "modulo of high bit value", expression: "-1%2", message: "modulo of value with high bit set"},
		{name: "negative left shift", expression: "1<<-1", message: "negative left shift count"},
		{name: "negative right shift", expression: "1>>-1", message: "negative right shift count"},
		{name: "right shift of high bit value", expression: "-8>>1", message: "right shift of value with high bit set"},
		{name: "chained left shift", expression: "1<<2<<3", message: "expected end of operand, found <<"},
		{name: "overflow", expression: "18446744073709551616", message: `strconv.ParseUint: parsing "18446744073709551616": value out of range`},
		{name: "missing closing paren", expression: "(1+2", message: "missing closing paren"},
		{name: "dangling operator", expression: "1+", message: "unexpected EOF evaluating expression"},
		{name: "invalid UTF-8 character", expression: `'\xff'`, message: "illegal UTF-8 encoding for character constant"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, "amd64", "MOVQ $"+testCase.expression+", AX\n")
			assert.Equal(t, []string{testCase.message}, outcome.messages())
			require.Len(t, outcome.result.Statements, 1)
			instruction, ok := outcome.result.Statements[0].(*ast.Instruction)
			require.True(t, ok)
			assert.IsType(t, &ast.BadOperand{}, instruction.Operands[0])
		})
	}
}

func TestFloatExpressions(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		node     ast.Expression
		name     string
		operand  string
		expected float64
	}{
		{
			name:     "literal",
			operand:  "$1.5",
			node:     &ast.FloatLiteral{Text: "1.5", Start: 2, End: 3, Value: 1.5},
			expected: 1.5,
		},
		{
			name:    "negated",
			operand: "$-1.5",
			node: &ast.UnaryExpression{
				Operand: &ast.FloatLiteral{Text: "1.5", Start: 3, End: 4, Value: 1.5},
				Start:   2, End: 4,
				Operator: '-',
			},
			expected: -1.5,
		},
		{
			name:    "plus and parentheses",
			operand: "$+(0.5)",
			node: &ast.UnaryExpression{
				Operand: &ast.ParenExpression{
					Inner: &ast.FloatLiteral{Text: "0.5", Start: 4, End: 5, Value: 0.5},
					Start: 3, End: 6,
				},
				Start: 2, End: 6,
				Operator: '+',
			},
			expected: 0.5,
		},
		{
			name:     "exponent",
			operand:  "$1e3",
			node:     &ast.FloatLiteral{Text: "1e3", Start: 2, End: 3, Value: 1000},
			expected: 1000,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, operands := cleanOperands(t, "amd64", "MOVSD "+testCase.operand+", X0\n")
			floatImmediate, ok := operands[0].(*ast.FloatImmediate)
			require.True(t, ok, "expected a float immediate, found %T", operands[0])
			assert.Equal(t, testCase.node, floatImmediate.Expression)
			assert.InDelta(t, testCase.expected, floatImmediate.Value, 0)
		})
	}
}

func TestFloatExpressionErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		operand string
		message string
	}{
		{name: "not an immediate", operand: "1.5", message: "floating-point constant must be an immediate"},
		{name: "operator inside parentheses", operand: "$(1.5+1)", message: "missing closing paren"},
		{name: "integer before float", operand: "$1+1.5", message: "unexpected 1 evaluating float expression"},
		{name: "operator after float", operand: "$1.5+1", message: "expected end of operand, found +"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, "amd64", "MOVSD "+testCase.operand+", X0\n")
			assert.Equal(t, []string{testCase.message}, outcome.messages())
		})
	}
}

func TestExpressionDepthLimit(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		messages []string
		depth    int
	}{
		{name: "one literal needs two levels", input: "MOVQ $1, AX\n", depth: 2, messages: []string{}},
		{name: "one literal exceeds one level", input: "MOVQ $1, AX\n", depth: 1, messages: []string{"expression nesting exceeds 1 levels; raise it with asmast.WithMaximumExpressionDepth, up to 100000"}},
		{name: "nested parentheses fit", input: "MOVQ $((1)), AX\n", depth: 6, messages: []string{}},
		{name: "nested parentheses exceed", input: "MOVQ $((1)), AX\n", depth: 5, messages: []string{"expression nesting exceeds 5 levels; raise it with asmast.WithMaximumExpressionDepth, up to 100000"}},
		{name: "float nesting fits", input: "MOVSD $((1.5)), X0\n", depth: 3, messages: []string{}},
		{name: "float nesting exceeds", input: "MOVSD $((1.5)), X0\n", depth: 2, messages: []string{"expression nesting exceeds 2 levels; raise it with asmast.WithMaximumExpressionDepth, up to 100000"}},
		{name: "zero means the default", input: "MOVQ $((((((((1)))))))), AX\n", depth: 0, messages: []string{}},
		{name: "negative means the default", input: "MOVQ $((((((((1)))))))), AX\n", depth: -1, messages: []string{}},
		{
			name:     "a depth above the ceiling is lowered to it",
			input:    "MOVQ $" + strings.Repeat("(", 50001) + "1" + strings.Repeat(")", 50001) + ", AX\n",
			depth:    2 * parser.MaximumDepthCeiling,
			messages: []string{"expression nesting exceeds 100000 levels, the most any parse allows"},
		},
		{
			name:     "the ceiling itself offers no way to raise it",
			input:    "MOVQ $" + strings.Repeat("(", 50001) + "1" + strings.Repeat(")", 50001) + ", AX\n",
			depth:    parser.MaximumDepthCeiling,
			messages: []string{"expression nesting exceeds 100000 levels, the most any parse allows"},
		},
		{
			name:     "depth recovers on the next line",
			input:    "MOVQ $((1)), AX\nMOVQ $(1), AX\n",
			depth:    5,
			messages: []string{"expression nesting exceeds 5 levels; raise it with asmast.WithMaximumExpressionDepth, up to 100000"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseConfigured(t, "amd64", testCase.input, func(options *parser.Options) {
				options.MaximumDepth = testCase.depth
			})
			assert.Equal(t, testCase.messages, outcome.messages())
		})
	}
}

func TestExpressionDepthLimitYieldsBadOperand(t *testing.T) {
	t.Parallel()

	outcome := parseConfigured(t, "amd64", "MOVQ $1, AX\n", func(options *parser.Options) {
		options.MaximumDepth = 1
	})
	require.Len(t, outcome.result.Statements, 1)
	instruction, ok := outcome.result.Statements[0].(*ast.Instruction)
	require.True(t, ok)
	assert.Equal(t, &ast.BadOperand{Start: 1, End: 3}, instruction.Operands[0])
	assert.Equal(t, parser.CodeParse, outcome.result.Diagnostics[0].Code)
}
