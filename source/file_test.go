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

package source_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/source"
)

func TestFilePosition(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("ab\ncd\n\nef"))
	testCases := []struct {
		name   string
		offset int
		line   int
		column int
	}{
		{name: "start", offset: 0, line: 1, column: 1},
		{name: "newline belongs to its line", offset: 2, line: 1, column: 3},
		{name: "second line", offset: 3, line: 2, column: 1},
		{name: "empty line", offset: 6, line: 3, column: 1},
		{name: "last line without newline", offset: 8, line: 4, column: 2},
		{name: "past end clamps", offset: 99, line: 4, column: 3},
		{name: "negative clamps", offset: -4, line: 1, column: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			position := file.Position(testCase.offset)
			assert.Equal(t, testCase.line, position.Line)
			assert.Equal(t, testCase.column, position.Column)
			assert.Equal(t, "a.s", position.Filename)
		})
	}
	assert.Equal(t, 4, file.LineCount())
	assert.Equal(t, 3, file.LineStart(2))
	assert.Equal(t, "cd", file.Text(source.Span{Start: 3, End: 5}))
}

func TestFileLineDirective(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("one\n#line 100 \"b.s\"\ntwo\nthree\n"))
	file.AddLineDirective(file.LineStart(3), "b.s", 100)

	before := file.LogicalPosition(0)
	assert.Equal(t, "a.s", before.Filename)
	assert.Equal(t, 1, before.Line)

	after := file.LogicalPosition(file.LineStart(4))
	assert.Equal(t, "b.s", after.Filename)
	assert.Equal(t, 101, after.Line)
	assert.Equal(t, 4, file.Position(file.LineStart(4)).Line)
}

func TestExpansionChain(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("A\n"))
	outer := &source.Expansion{Parent: nil, Macro: "A", Site: source.Location{File: file, Span: source.Span{Start: 0, End: 1}}, Definition: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}}
	inner := &source.Expansion{Parent: outer, Macro: "B", Site: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}, Definition: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}}

	require.Same(t, outer, inner.Outermost())
	assert.Equal(t, 2, inner.Depth())
	assert.Equal(t, "A -> B", inner.String())
}

func TestFileReportsItsNameContentAndLines(t *testing.T) {
	t.Parallel()

	content := []byte("TEXT ·f(SB), 0, $0\nRET")
	file := source.NewFile("top.s", content)
	assert.Equal(t, "top.s", file.Name())
	assert.Equal(t, content, file.Content())
	assert.Equal(t, len(content), file.Size())
	assert.Equal(t, 2, file.LineCount())
	assert.False(t, file.IncludedAt().Known())
	assert.Equal(t, "top.s", file.String())
	assert.Equal(t, `source.File("top.s", 23 bytes)`, file.GoString())

	site := source.Location{File: file, Span: source.Span{Start: 0, End: 4}}
	header := source.NewIncludedFile("textflag.h", []byte("#define NOSPLIT 4\n"), site)
	assert.Equal(t, "textflag.h", header.Name())
	assert.Equal(t, site, header.IncludedAt())
	assert.Equal(t, 1, header.LineCount())

	var missing *source.File
	assert.Equal(t, "<nil file>", missing.String())
	assert.Equal(t, "source.File(<nil>)", missing.GoString())

	var zero source.File
	assert.Equal(t, source.Position{Filename: "", Offset: 0, Line: 1, Column: 1}, zero.Position(0))
	assert.Equal(t, 0, zero.LineCount())
	assert.Equal(t, 0, zero.LineStart(1))

	copied := file.Content()
	copied[0] = 'X'
	assert.Equal(t, "TEXT", file.Text(source.Span{Start: 0, End: 4}))
}

func TestFileEmpty(t *testing.T) {
	t.Parallel()

	file := source.NewFile("empty.s", nil)
	assert.Equal(t, 0, file.Size())
	assert.Equal(t, 0, file.LineCount())
	assert.Equal(t, source.Position{Filename: "empty.s", Offset: 0, Line: 1, Column: 1}, file.Position(5))
	assert.Empty(t, file.Text(source.Span{Start: 0, End: 10}))
}

func TestFileLineStart(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("ab\ncd\n"))
	testCases := []struct {
		name     string
		line     int
		expected int
	}{
		{name: "zero is the start", line: 0, expected: 0},
		{name: "negative is the start", line: -3, expected: 0},
		{name: "first line", line: 1, expected: 0},
		{name: "second line", line: 2, expected: 3},
		{name: "empty line after final newline", line: 3, expected: 6},
		{name: "past the end is the size", line: 4, expected: 6},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, file.LineStart(testCase.line))
		})
	}
}

func TestFileText(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("MOVQ AX, BX"))
	testCases := []struct {
		name     string
		expected string
		span     source.Span
	}{
		{name: "inside", expected: "AX", span: source.Span{Start: 5, End: 7}},
		{name: "negative start clamps", expected: "MOVQ", span: source.Span{Start: -5, End: 4}},
		{name: "end past size clamps", expected: "BX", span: source.Span{Start: 9, End: 100}},
		{name: "reversed span is empty", expected: "", span: source.Span{Start: 7, End: 5}},
		{name: "start past size is empty", expected: "", span: source.Span{Start: 50, End: 60}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, file.Text(testCase.span))
		})
	}
}

func TestFileLineDirectiveOrder(t *testing.T) {
	t.Parallel()

	content := []byte("l1\nl2\nl3\nl4\nl5\nl6\n")
	inOrder := source.NewFile("a.s", content)
	inOrder.AddLineDirective(inOrder.LineStart(2), "x.s", 10)
	inOrder.AddLineDirective(inOrder.LineStart(4), "y.s", 1)

	outOfOrder := source.NewFile("a.s", content)
	outOfOrder.AddLineDirective(outOfOrder.LineStart(4), "y.s", 1)
	outOfOrder.AddLineDirective(outOfOrder.LineStart(2), "x.s", 10)

	testCases := []struct {
		name     string
		filename string
		line     int
		column   int
		physical int
	}{
		{name: "before any directive", filename: "a.s", line: 1, column: 1, physical: 1},
		{name: "first directive line", filename: "x.s", line: 10, column: 1, physical: 2},
		{name: "counts on under the first directive", filename: "x.s", line: 11, column: 2, physical: 3},
		{name: "second directive line", filename: "y.s", line: 1, column: 1, physical: 4},
		{name: "counts on under the second directive", filename: "y.s", line: 3, column: 3, physical: 6},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			offset := inOrder.LineStart(testCase.physical) + testCase.column - 1
			for _, file := range []*source.File{inOrder, outOfOrder} {
				position := file.LogicalPosition(offset)
				assert.Equal(t, testCase.filename, position.Filename)
				assert.Equal(t, testCase.line, position.Line)
				assert.Equal(t, testCase.column, position.Column)
				assert.Equal(t, offset, position.Offset)
				assert.Equal(t, testCase.physical, file.Position(offset).Line)
				assert.Equal(t, "a.s", file.Position(offset).Filename)
			}
		})
	}
}

func TestFileLineDirectiveSameOffset(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("l1\nl2\nl3\n"))
	file.AddLineDirective(file.LineStart(2), "first.s", 50)
	file.AddLineDirective(file.LineStart(2), "second.s", 70)

	position := file.LogicalPosition(file.LineStart(3))
	assert.Equal(t, "second.s", position.Filename)
	assert.Equal(t, 71, position.Line)
}

func TestFileLineDirectiveClampsOffset(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("l1\nl2"))
	file.AddLineDirective(-10, "start.s", 7)
	file.AddLineDirective(1000, "end.s", 90)

	start := file.LogicalPosition(1)
	assert.Equal(t, "start.s", start.Filename)
	assert.Equal(t, 7, start.Line)

	middle := file.LogicalPosition(file.LineStart(2))
	assert.Equal(t, "start.s", middle.Filename)
	assert.Equal(t, 8, middle.Line)

	end := file.LogicalPosition(file.Size())
	assert.Equal(t, "end.s", end.Filename)
	assert.Equal(t, 90, end.Line)
}

func TestFileLineDirectiveOverflowSaturates(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("one\ntwo\nthree\n"))
	file.AddLineDirective(file.LineStart(1), "gen.s", int(^uint(0)>>1))
	assert.Equal(t, int(^uint(0)>>1), file.LogicalPosition(file.LineStart(3)).Line)
}
