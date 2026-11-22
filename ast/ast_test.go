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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

func newTestFile(t *testing.T, sourceFile *source.File, tokens []token.Token) *ast.File {
	t.Helper()

	return &ast.File{
		Source:      sourceFile,
		Macros:      nil,
		GOARCH:      "amd64",
		PackagePath: "example",
		Tokens:      tokens,
		Statements:  nil,
		Comments:    nil,
		Directives:  nil,
		Disabled:    nil,
		Includes:    nil,
		Diagnostics: nil,
	}
}

func spelled(file *source.File, start, end int, kind token.Kind) token.Token {
	return token.Token{File: file, Expansion: nil, Text: file.Text(source.Span{Start: start, End: end}), Span: source.Span{Start: start, End: end}, Kind: kind}
}

func rangeOf(start, end int) ast.Range {
	return ast.Range{Start: start, End: end}
}

func TestRange(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		tokenRange  ast.Range
		expectedLen int
	}{
		{name: "empty", tokenRange: rangeOf(3, 3), expectedLen: 0},
		{name: "several tokens", tokenRange: rangeOf(2, 7), expectedLen: 5},
		{name: "reversed is empty", tokenRange: rangeOf(7, 2), expectedLen: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expectedLen, testCase.tokenRange.Len())
			assert.Equal(t, testCase.tokenRange, testCase.tokenRange.TokenRange())
		})
	}
}

func TestFileLocationTextAndTokens(t *testing.T) {
	t.Parallel()

	sourceFile := source.NewFile("a.s", []byte("MOVQ $1, AX\nRET\n"))
	tokens := []token.Token{
		spelled(sourceFile, 0, 4, token.Identifier),
		spelled(sourceFile, 5, 6, '$'),
		spelled(sourceFile, 6, 7, token.Integer),
		spelled(sourceFile, 7, 8, ','),
		spelled(sourceFile, 9, 11, token.Identifier),
		spelled(sourceFile, 11, 12, token.Newline),
		spelled(sourceFile, 12, 15, token.Identifier),
	}
	file := newTestFile(t, sourceFile, tokens)

	assert.Equal(t, rangeOf(0, len(tokens)), file.TokenRange())

	testCases := []struct {
		name             string
		expectedText     string
		node             ast.Node
		expectedLocation source.Location
		expectedTokens   []token.Token
	}{
		{
			name:             "operands of the first statement",
			expectedText:     "$1, AX",
			node:             rangeOf(1, 5),
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 5, End: 11}},
			expectedTokens:   tokens[1:5],
		},
		{
			name:             "single token",
			expectedText:     "RET",
			node:             rangeOf(6, 7),
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 12, End: 15}},
			expectedTokens:   tokens[6:7],
		},
		{
			name:             "empty range locates its start token",
			expectedText:     "",
			node:             rangeOf(4, 4),
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 9, End: 11}},
			expectedTokens:   nil,
		},
		{
			name:             "empty range at the end locates the end of the file",
			expectedText:     "",
			node:             rangeOf(7, 7),
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 16, End: 16}},
			expectedTokens:   nil,
		},
		{
			name:             "range past the tokens locates its start token",
			expectedText:     "",
			node:             rangeOf(6, 20),
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 12, End: 15}},
			expectedTokens:   nil,
		},
		{
			name:             "whole file",
			expectedText:     "MOVQ $1, AX\nRET",
			node:             file,
			expectedLocation: source.Location{File: sourceFile, Span: source.Span{Start: 0, End: 15}},
			expectedTokens:   tokens,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expectedLocation, file.Location(testCase.node))
			assert.Equal(t, testCase.expectedText, file.Text(testCase.node))
			assert.Equal(t, testCase.expectedTokens, file.TokensOf(testCase.node))
		})
	}
}

func TestFileLocationThroughMacro(t *testing.T) {
	t.Parallel()

	sourceFile := source.NewFile("a.s", []byte("#define LOAD MOVQ $1, AX\nLOAD\n"))
	site := source.Location{File: sourceFile, Span: source.Span{Start: 25, End: 29}}
	expansion := &source.Expansion{
		Parent:       nil,
		Macro:        "LOAD",
		Site:         site,
		Definition:   source.Location{File: sourceFile, Span: source.Span{Start: 8, End: 12}},
		ReportedLine: 0,
	}
	expand := func(start, end int, kind token.Kind) token.Token {
		next := spelled(sourceFile, start, end, kind)
		next.Expansion = expansion
		return next
	}
	tokens := []token.Token{
		expand(13, 17, token.Identifier),
		expand(18, 19, '$'),
		expand(19, 20, token.Integer),
		expand(20, 21, ','),
		expand(22, 24, token.Identifier),
		spelled(sourceFile, 29, 30, token.Newline),
	}
	file := newTestFile(t, sourceFile, tokens)

	node := rangeOf(1, 5)
	assert.Equal(t, site, file.Location(node))
	assert.Equal(t, "$ 1 , AX", file.Text(node))
	assert.Equal(t, tokens[1:5], file.TokensOf(node))
}

func TestFileTextWithMacroInside(t *testing.T) {
	t.Parallel()

	sourceFile := source.NewFile("a.s", []byte("#define X $1\nMOVQ X, AX\n"))
	site := source.Location{File: sourceFile, Span: source.Span{Start: 18, End: 19}}
	expansion := &source.Expansion{
		Parent:       nil,
		Macro:        "X",
		Site:         site,
		Definition:   source.Location{File: sourceFile, Span: source.Span{Start: 8, End: 9}},
		ReportedLine: 0,
	}
	dollar := spelled(sourceFile, 10, 11, '$')
	dollar.Expansion = expansion
	one := spelled(sourceFile, 11, 12, token.Integer)
	one.Expansion = expansion
	tokens := []token.Token{
		spelled(sourceFile, 13, 17, token.Identifier),
		dollar,
		one,
		spelled(sourceFile, 19, 20, ','),
		spelled(sourceFile, 21, 23, token.Identifier),
	}
	file := newTestFile(t, sourceFile, tokens)

	node := rangeOf(0, 5)
	assert.Equal(t, source.Location{File: sourceFile, Span: source.Span{Start: 13, End: 23}}, file.Location(node))
	assert.Equal(t, "MOVQ X, AX", file.Text(node))
}

func TestFileTextWhenTokensAreNotContiguous(t *testing.T) {
	t.Parallel()

	mainFile := source.NewFile("a.s", []byte("#define X AX\nMOVQ $1, X\n"))
	included := source.NewFile("b.h", []byte("CX\n"))
	expansion := &source.Expansion{
		Parent:       nil,
		Macro:        "X",
		Site:         source.Location{File: mainFile, Span: source.Span{Start: 22, End: 23}},
		Definition:   source.Location{File: mainFile, Span: source.Span{Start: 8, End: 9}},
		ReportedLine: 0,
	}
	register := spelled(mainFile, 10, 12, token.Identifier)
	register.Expansion = expansion

	testCases := []struct {
		name     string
		expected string
		last     token.Token
	}{
		{name: "last token from a macro", last: register, expected: "MOVQ $ 1 , AX"},
		{name: "last token from another file", last: spelled(included, 0, 2, token.Identifier), expected: "MOVQ $ 1 , CX"},
		{name: "last token before the first", last: spelled(mainFile, 10, 12, token.Identifier), expected: "MOVQ $ 1 , AX"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tokens := []token.Token{
				spelled(mainFile, 13, 17, token.Identifier),
				spelled(mainFile, 18, 19, '$'),
				spelled(mainFile, 19, 20, token.Integer),
				spelled(mainFile, 20, 21, ','),
				testCase.last,
			}
			file := newTestFile(t, mainFile, tokens)

			assert.Equal(t, testCase.expected, file.Text(rangeOf(0, 5)))
		})
	}
}

func TestFileNilAndBoundsSafety(t *testing.T) {
	t.Parallel()

	var nilFile *ast.File
	assert.Equal(t, ast.Range{Start: 0, End: 0}, nilFile.TokenRange())
	assert.Equal(t, source.Location{}, nilFile.Location(rangeOf(0, 1)))
	assert.Empty(t, nilFile.Text(rangeOf(0, 1)))
	assert.Nil(t, nilFile.TokensOf(rangeOf(0, 1)))

	sourceFile := source.NewFile("a.s", []byte("NOP\n"))
	otherFile := source.NewFile("b.h", []byte("X"))
	file := newTestFile(t, sourceFile, []token.Token{
		spelled(sourceFile, 0, 3, token.Identifier),
		spelled(otherFile, 0, 1, token.Identifier),
		spelled(sourceFile, 3, 4, token.Newline),
	})
	assert.Equal(t, source.Location{}, file.Location(nil))
	assert.Empty(t, file.Text(nil))
	assert.Nil(t, file.TokensOf(nil))
	assert.Empty(t, file.Text(rangeOf(-1, 1)))
	assert.Nil(t, file.TokensOf(rangeOf(-1, 1)))
	assert.Equal(t, "NOP X \n", file.Text(rangeOf(0, 3)))
	slice := file.TokensOf(rangeOf(0, 1))
	assert.Equal(t, 1, cap(slice))
}

func TestTypedNilNodesAreHandledWithoutPanicking(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte("\tMOVQ AX, BX\n"))
	require.NoError(t, err)
	nilRegister := (*ast.Register)(nil)
	nilMemory := (*ast.Memory)(nil)
	nilLabel := (*ast.Label)(nil)
	for _, node := range []ast.Node{nil, nilRegister, nilMemory, nilLabel, (*ast.Immediate)(nil)} {
		assert.True(t, ast.IsNil(node))
		assert.Empty(t, file.Text(node))
		assert.Nil(t, file.TokensOf(node))
		assert.False(t, file.Location(node).Known())
		children := 0
		for range ast.Children(node) {
			children++
		}
		assert.Zero(t, children)
		visited := 0
		ast.Walk(node, func(ast.Node) bool { visited++; return true })
		assert.Zero(t, visited)
	}
	assert.False(t, ast.IsNil(file.Statements[0]))

	instruction := &ast.Instruction{Mnemonic: "MOVQ", Canonical: "MOVQ", Operands: []ast.Operand{nilRegister, nil}}
	visited := 0
	ast.Walk(instruction, func(ast.Node) bool { visited++; return true })
	assert.Equal(t, 1, visited, "typed nil operands are skipped")
}
