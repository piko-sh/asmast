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

	"piko.sh/asmast/source"
)

func TestSpanJoinsMeasuresAndFormats(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		expectedString string
		span           source.Span
		other          source.Span
		expectedJoin   source.Span
		expectedLength int
		contains       bool
	}{
		{
			name:           "other inside",
			expectedString: "2:10",
			span:           source.Span{Start: 2, End: 10},
			other:          source.Span{Start: 3, End: 5},
			expectedJoin:   source.Span{Start: 2, End: 10},
			expectedLength: 8,
			contains:       true,
		},
		{
			name:           "equal spans",
			expectedString: "4:6",
			span:           source.Span{Start: 4, End: 6},
			other:          source.Span{Start: 4, End: 6},
			expectedJoin:   source.Span{Start: 4, End: 6},
			expectedLength: 2,
			contains:       true,
		},
		{
			name:           "overlapping",
			expectedString: "0:4",
			span:           source.Span{Start: 0, End: 4},
			other:          source.Span{Start: 3, End: 9},
			expectedJoin:   source.Span{Start: 0, End: 9},
			expectedLength: 4,
			contains:       false,
		},
		{
			name:           "disjoint before",
			expectedString: "10:12",
			span:           source.Span{Start: 10, End: 12},
			other:          source.Span{Start: 1, End: 2},
			expectedJoin:   source.Span{Start: 1, End: 12},
			expectedLength: 2,
			contains:       false,
		},
		{
			name:           "reversed has zero length",
			expectedString: "7:3",
			span:           source.Span{Start: 7, End: 3},
			other:          source.Span{Start: 5, End: 5},
			expectedJoin:   source.Span{Start: 5, End: 5},
			expectedLength: 0,
			contains:       false,
		},
		{
			name:           "inverted other is not contained",
			expectedString: "0:10",
			span:           source.Span{Start: 0, End: 10},
			other:          source.Span{Start: 8, End: 2},
			expectedJoin:   source.Span{Start: 0, End: 10},
			expectedLength: 10,
			contains:       false,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expectedLength, testCase.span.Len())
			assert.Equal(t, testCase.contains, testCase.span.Contains(testCase.other))
			assert.Equal(t, testCase.expectedJoin, testCase.span.Join(testCase.other))
			assert.Equal(t, testCase.expectedString, testCase.span.String())
		})
	}
}

func TestPositionString(t *testing.T) {
	t.Parallel()

	position := source.Position{Filename: "a.s", Offset: 17, Line: 3, Column: 5}
	assert.Equal(t, "a.s:3:5", position.String())
}

func TestLocationReportsPhysicalAndLogicalPositions(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("MOVQ AX, BX\nRET\n"))
	file.AddLineDirective(file.LineStart(2), "gen.s", 30)
	location := source.Location{File: file, Span: source.Span{Start: 12, End: 15}}

	assert.True(t, location.Known())
	assert.Equal(t, source.Position{Filename: "a.s", Offset: 12, Line: 2, Column: 1}, location.Start())
	assert.Equal(t, source.Position{Filename: "a.s", Offset: 15, Line: 2, Column: 4}, location.End())
	assert.Equal(t, source.Position{Filename: "gen.s", Offset: 12, Line: 30, Column: 1}, location.Logical())
	assert.Equal(t, "RET", location.Text())
	assert.Equal(t, "a.s:2:1", location.String())

	var missing *source.Expansion
	assert.Nil(t, missing.Outermost())
	assert.Equal(t, 0, missing.GoLine())
}

func TestLocationUnknown(t *testing.T) {
	t.Parallel()

	location := source.Location{File: nil, Span: source.Span{Start: 3, End: 8}}
	zero := source.Position{Filename: "", Offset: 0, Line: 0, Column: 0}

	assert.False(t, location.Known())
	assert.Equal(t, zero, location.Start())
	assert.Equal(t, zero, location.End())
	assert.Equal(t, zero, location.Logical())
	assert.Empty(t, location.Text())
	assert.Equal(t, "<unknown>", location.String())
}

func TestExpansionGoLine(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("#define A B\n#define B C\n\nA\n"))
	siteLine := 4
	outerSite := source.Location{File: file, Span: source.Span{Start: file.LineStart(siteLine), End: file.LineStart(siteLine) + 1}}
	unknown := source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
	makeChain := func(outerReported, innerReported int) *source.Expansion {
		outer := &source.Expansion{Parent: nil, Macro: "A", Site: outerSite, Definition: unknown, ReportedLine: outerReported}
		middle := &source.Expansion{Parent: outer, Macro: "B", Site: unknown, Definition: unknown, ReportedLine: 0}
		return &source.Expansion{Parent: middle, Macro: "C", Site: unknown, Definition: unknown, ReportedLine: innerReported}
	}

	testCases := []struct {
		name          string
		outerReported int
		innerReported int
		expected      int
	}{
		{name: "site line of the outermost invocation", outerReported: 0, innerReported: 0, expected: siteLine},
		{name: "outer override", outerReported: 9, innerReported: 0, expected: 9},
		{name: "innermost override wins", outerReported: 9, innerReported: 5, expected: 5},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			chain := makeChain(testCase.outerReported, testCase.innerReported)
			assert.Equal(t, testCase.expected, chain.GoLine())
			assert.Equal(t, 3, chain.Depth())
			assert.Equal(t, "A -> B -> C", chain.String())
			assert.Equal(t, "A", chain.Outermost().Macro)
		})
	}
}

func TestExpansionSingle(t *testing.T) {
	t.Parallel()

	unknown := source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
	single := &source.Expansion{Parent: nil, Macro: "ONLY", Site: unknown, Definition: unknown, ReportedLine: 0}
	assert.Same(t, single, single.Outermost())
	assert.Equal(t, 1, single.Depth())
	assert.Equal(t, "ONLY", single.String())
	assert.Equal(t, 0, single.GoLine())
}
