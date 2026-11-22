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

package ast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
)

type sampleTree struct {
	file        *ast.File
	label       *ast.Label
	instruction *ast.Instruction
	sum         *ast.Immediate
	binary      *ast.BinaryExpression
	left        *ast.IntegerLiteral
	paren       *ast.ParenExpression
	unary       *ast.UnaryExpression
	char        *ast.CharLiteral
	destination *ast.Register
	text        *ast.Text
	symbol      *ast.Memory
	symbolDelta *ast.IntegerLiteral
	frame       *ast.FrameSize
}

func (tree sampleTree) preorder() []ast.Node {
	return []ast.Node{
		tree.file,
		tree.label,
		tree.instruction, tree.sum, tree.binary, tree.left, tree.paren, tree.unary, tree.char, tree.destination,
		tree.text, tree.symbol, tree.symbolDelta, tree.frame,
	}
}

func registerReference(name string, start int) ast.RegisterReference {
	return ast.RegisterReference{Name: name, Range: rangeOf(start, start+1), Number: -1, Register: 0}
}

func register(name string, start int) *ast.Register {
	return &ast.Register{RegisterReference: registerReference(name, start), Prefix: 0}
}

func integer(text string, value uint64, start int) *ast.IntegerLiteral {
	return &ast.IntegerLiteral{Text: text, Range: rangeOf(start, start+1), Value: value}
}

func memory(offset ast.Expression, start, end int) *ast.Memory {
	return &ast.Memory{
		Symbol:           nil,
		Offset:           offset,
		Base:             nil,
		Index:            nil,
		Pseudo:           "SB",
		BaseArrangement:  "",
		IndexExtension:   "",
		IndexArrangement: "",
		IndexModifier:    "",
		Range:            rangeOf(start, end),
		OffsetValue:      0,
		Scale:            0,
		IndexShift:       0,
		Prefix:           0,
		Scalable:         false,
	}
}

func immediate(expression ast.Expression, start, end int) *ast.Immediate {
	return &ast.Immediate{Expression: expression, Range: rangeOf(start, end), Value: 0, Prefix: '$'}
}

func newSampleTree(t *testing.T) sampleTree {
	t.Helper()

	char := &ast.CharLiteral{Text: "'a'", Range: rangeOf(7, 8), Value: 'a'}
	unary := &ast.UnaryExpression{Operand: char, Range: rangeOf(6, 8), Operator: '-'}
	paren := &ast.ParenExpression{Inner: unary, Range: rangeOf(5, 9)}
	left := integer("1", 1, 3)
	binary := &ast.BinaryExpression{Left: left, Right: paren, Range: rangeOf(3, 9), Operator: '+'}
	sum := immediate(binary, 2, 9)
	destination := register("AX", 10)
	instruction := &ast.Instruction{
		Mnemonic:  "MOVQ",
		Canonical: "MOVQ",
		Suffixes:  nil,
		Operands:  []ast.Operand{sum, nil, destination},
		Range:     rangeOf(1, 11),
		Jump:      false,
	}
	label := &ast.Label{Name: "loop", Range: rangeOf(0, 1)}
	symbolDelta := integer("8", 8, 13)
	symbol := memory(symbolDelta, 13, 17)
	frame := &ast.FrameSize{Range: rangeOf(18, 20), Frame: 0, Arguments: 8}
	text := &ast.Text{
		Symbol:     symbol,
		Flags:      nil,
		Frame:      frame,
		Operands:   []ast.Operand{symbol, frame},
		Range:      rangeOf(12, 20),
		FlagsValue: 0,
	}
	file := newTestFile(t, nil, nil)
	file.Statements = []ast.Statement{label, instruction, text}

	return sampleTree{
		file:        file,
		label:       label,
		instruction: instruction,
		sum:         sum,
		binary:      binary,
		left:        left,
		paren:       paren,
		unary:       unary,
		char:        char,
		destination: destination,
		text:        text,
		symbol:      symbol,
		symbolDelta: symbolDelta,
		frame:       frame,
	}
}

func TestChildren(t *testing.T) {
	t.Parallel()

	tree := newSampleTree(t)
	testCases := []struct {
		node     ast.Node
		name     string
		expected []ast.Node
	}{
		{node: tree.file, name: "file yields statements", expected: []ast.Node{tree.label, tree.instruction, tree.text}},
		{node: tree.label, name: "label has none", expected: nil},
		{node: tree.instruction, name: "instruction skips nil operands", expected: []ast.Node{tree.sum, tree.destination}},
		{node: tree.sum, name: "immediate yields its expression", expected: []ast.Node{tree.binary}},
		{node: tree.binary, name: "binary yields both sides", expected: []ast.Node{tree.left, tree.paren}},
		{node: tree.paren, name: "paren yields inner", expected: []ast.Node{tree.unary}},
		{node: tree.unary, name: "unary yields operand", expected: []ast.Node{tree.char}},
		{node: tree.char, name: "literal has none", expected: nil},
		{node: tree.destination, name: "register has none", expected: nil},
		{node: tree.text, name: "text yields operands", expected: []ast.Node{tree.symbol, tree.frame}},
		{node: tree.symbol, name: "memory yields offset", expected: []ast.Node{tree.symbolDelta}},
		{node: rangeOf(0, 1), name: "bare range has none", expected: nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, slices.Collect(ast.Children(testCase.node)))
		})
	}
}

func TestChildrenOfOperands(t *testing.T) {
	t.Parallel()

	count := integer("3", 3, 2)
	offset := integer("2", 2, 0)
	floatLiteral := &ast.FloatLiteral{Text: "1.5", Range: rangeOf(1, 2), Value: 1.5}
	inner := register("Z1", 4)
	dataMemory := memory(nil, 0, 3)

	testCases := []struct {
		node     ast.Node
		name     string
		expected []ast.Node
	}{
		{
			node: &ast.ShiftedRegister{
				Count: count, CountRegister: nil, Base: nil, Register: registerReference("R1", 0),
				Range: rangeOf(0, 3), CountValue: 3, Operator: token.LeftShift,
			},
			name:     "shifted register with count",
			expected: []ast.Node{count},
		},
		{
			node: &ast.ShiftedRegister{
				Count: nil, CountRegister: new(registerReference("R3", 2)), Base: nil, Register: registerReference("R1", 0),
				Range: rangeOf(0, 3), CountValue: 0, Operator: token.ArithmeticShift,
			},
			name:     "shifted register with count register",
			expected: nil,
		},
		{
			node:     &ast.FloatImmediate{Expression: floatLiteral, Range: rangeOf(0, 2), Value: 1.5},
			name:     "float immediate",
			expected: []ast.Node{floatLiteral},
		},
		{
			node:     immediate(nil, 0, 1),
			name:     "immediate without expression",
			expected: nil,
		},
		{
			node:     &ast.LabelReference{Offset: offset, Name: "loop", Range: rangeOf(0, 3), OffsetValue: 2},
			name:     "label reference with offset",
			expected: []ast.Node{offset},
		},
		{
			node:     &ast.LabelReference{Offset: nil, Name: "loop", Range: rangeOf(0, 1), OffsetValue: 0},
			name:     "label reference without offset",
			expected: nil,
		},
		{
			node:     &ast.BranchOffset{Offset: offset, Range: rangeOf(0, 4), OffsetValue: 2},
			name:     "branch offset",
			expected: []ast.Node{offset},
		},
		{
			node:     &ast.VectorLengthMultiple{Operand: inner, Range: rangeOf(0, 5), Multiplier: 2},
			name:     "vector length multiple",
			expected: []ast.Node{inner},
		},
		{
			node:     &ast.VectorLengthMultiple{Operand: nil, Range: rangeOf(0, 5), Multiplier: 2},
			name:     "vector length multiple without operand",
			expected: nil,
		},
		{
			node:     &ast.DataAddress{Memory: dataMemory, Range: rangeOf(0, 5), Size: 8},
			name:     "data address",
			expected: []ast.Node{dataMemory},
		},
		{
			node:     &ast.DataAddress{Memory: nil, Range: rangeOf(0, 5), Size: 8},
			name:     "data address without memory",
			expected: nil,
		},
		{
			node:     &ast.StringImmediate{Literal: `"ab"`, Value: "ab", Range: rangeOf(0, 2)},
			name:     "string immediate",
			expected: nil,
		},
		{
			node:     &ast.BadOperand{Range: rangeOf(0, 1)},
			name:     "bad operand",
			expected: nil,
		},
		{
			node:     &ast.BinaryExpression{Left: nil, Right: offset, Range: rangeOf(0, 2), Operator: '*'},
			name:     "binary expression missing a side",
			expected: []ast.Node{offset},
		},
		{
			node:     &ast.BadExpression{Range: rangeOf(0, 1)},
			name:     "bad expression",
			expected: nil,
		},
		{
			node:     &ast.BadStatement{Mnemonic: "", Operands: nil, Range: rangeOf(0, 1)},
			name:     "bad statement without operands",
			expected: nil,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, slices.Collect(ast.Children(testCase.node)))
		})
	}
}

func TestChildrenStopsEarly(t *testing.T) {
	t.Parallel()

	tree := newSampleTree(t)
	var visited []ast.Node
	for child := range ast.Children(tree.file) {
		visited = append(visited, child)
		if child == ast.Node(tree.instruction) {
			break
		}
	}
	assert.Equal(t, []ast.Node{tree.label, tree.instruction}, visited)
}

func TestPreorder(t *testing.T) {
	t.Parallel()

	tree := newSampleTree(t)
	assert.Equal(t, tree.preorder(), slices.Collect(ast.Preorder(tree.file)))
	assert.Equal(t, []ast.Node{tree.paren, tree.unary, tree.char}, slices.Collect(ast.Preorder(tree.paren)))
	assert.Empty(t, slices.Collect(ast.Preorder(nil)))
}

func TestPreorderStopsEarly(t *testing.T) {
	t.Parallel()

	tree := newSampleTree(t)
	var visited []ast.Node
	for node := range ast.Preorder(tree.file) {
		visited = append(visited, node)
		if node == ast.Node(tree.left) {
			break
		}
	}
	assert.Equal(t, []ast.Node{tree.file, tree.label, tree.instruction, tree.sum, tree.binary, tree.left}, visited)
}

func TestWalk(t *testing.T) {
	t.Parallel()

	tree := newSampleTree(t)

	t.Run("visits every node", func(t *testing.T) {
		t.Parallel()

		var visited []ast.Node
		ast.Walk(tree.file, func(node ast.Node) bool {
			visited = append(visited, node)
			return true
		})
		assert.Equal(t, tree.preorder(), visited)
	})

	t.Run("false skips the children", func(t *testing.T) {
		t.Parallel()

		var visited []ast.Node
		ast.Walk(tree.file, func(node ast.Node) bool {
			visited = append(visited, node)
			_, isImmediate := node.(*ast.Immediate)
			_, isText := node.(*ast.Text)
			return !isImmediate && !isText
		})
		assert.Equal(t, []ast.Node{tree.file, tree.label, tree.instruction, tree.sum, tree.destination, tree.text}, visited)
	})

	t.Run("nil root visits nothing", func(t *testing.T) {
		t.Parallel()

		calls := 0
		ast.Walk(nil, func(ast.Node) bool {
			calls++
			return true
		})
		assert.Zero(t, calls)
	})

	t.Run("typed nil nodes do not panic", func(t *testing.T) {
		t.Parallel()

		typedNils := []ast.Node{
			(*ast.File)(nil),
			(*ast.Instruction)(nil),
			(*ast.Memory)(nil),
			(*ast.Immediate)(nil),
			(*ast.UnaryExpression)(nil),
			(*ast.BinaryExpression)(nil),
			(*ast.ParenExpression)(nil),
		}
		for _, node := range typedNils {
			assert.Empty(t, slices.Collect(ast.Children(node)))
		}
		assert.Empty(t, ast.Word((*ast.Instruction)(nil)))
		assert.Nil(t, ast.OperandsOf((*ast.Text)(nil)))
		ast.Walk(tree.file, nil)
	})
}

func TestWalkVisitsDeeplyNestedExpressionsWithoutGrowingTheCallStack(t *testing.T) {
	t.Parallel()

	var expression ast.Expression = &ast.IntegerLiteral{}
	for range 200000 {
		expression = &ast.ParenExpression{Inner: expression}
	}
	count := 0
	deepestCallers := 0
	callers := make([]uintptr, 1024)
	ast.Walk(expression, func(ast.Node) bool {
		count++
		deepestCallers = max(deepestCallers, runtime.Callers(0, callers))
		return true
	})
	assert.Equal(t, 200001, count)
	assert.Less(t, deepestCallers, 64, "the innermost node is visited from a shallow call stack")
	preordered := 0
	for range ast.Preorder(expression) {
		preordered++
		if preordered == 10 {
			break
		}
	}
	assert.Equal(t, 10, preordered)
}

func largeGOROOTFile(b *testing.B) *ast.File {
	b.Helper()
	output, err := exec.CommandContext(b.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		b.Skip("no go command")
	}
	name := filepath.Join(strings.TrimSpace(string(output)), "src", "vendor", "golang.org", "x", "crypto", "chacha20poly1305", "chacha20poly1305_amd64.s")
	content, err := os.ReadFile(name)
	if err != nil {
		b.Skip("no GOROOT sources")
	}
	file, err := asmast.ParseFile(b.Context(), name, content, asmast.WithGOARCH("amd64"))
	require.NoError(b, err)
	return file
}

func walkRecursively(node ast.Node, visit func(ast.Node) bool) {
	if !visit(node) {
		return
	}
	for child := range ast.Children(node) {
		walkRecursively(child, visit)
	}
}

func BenchmarkWalk(b *testing.B) {
	file := largeGOROOTFile(b)
	visited := 0
	visit := func(ast.Node) bool {
		visited++
		return true
	}
	b.Run("iterative", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ast.Walk(file, visit)
		}
	})
	b.Run("recursive", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			walkRecursively(file, visit)
		}
	})
}
