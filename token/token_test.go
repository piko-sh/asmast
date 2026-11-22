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

package token_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

func TestKindString(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		kind     token.Kind
	}{
		{name: "EOF", expected: "EOF", kind: token.EOF},
		{name: "identifier", expected: "identifier", kind: token.Identifier},
		{name: "integer", expected: "integer constant", kind: token.Integer},
		{name: "float", expected: "float constant", kind: token.Float},
		{name: "char", expected: "rune constant", kind: token.Char},
		{name: "string", expected: "string constant", kind: token.String},
		{name: "raw string", expected: "raw string constant", kind: token.RawString},
		{name: "comment", expected: "comment", kind: token.Comment},
		{name: "left shift", expected: "'<<'", kind: token.LeftShift},
		{name: "right shift", expected: "'>>'", kind: token.RightShift},
		{name: "arithmetic shift", expected: "'->'", kind: token.ArithmeticShift},
		{name: "rotate", expected: "'@>'", kind: token.Rotate},
		{name: "build comment", expected: "build comment", kind: token.BuildComment},
		{name: "macro name", expected: "macro name", kind: token.MacroName},
		{name: "left parenthesis", expected: "'('", kind: '('},
		{name: "comma", expected: "','", kind: ','},
		{name: "newline", expected: `'\n'`, kind: token.Newline},
		{name: "unnamed negative kind", expected: "'�'", kind: token.MacroName - 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.kind.String())
		})
	}
}

func TestKindGoString(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		kind     token.Kind
	}{
		{name: "EOF", expected: "EOF", kind: token.EOF},
		{name: "identifier", expected: "identifier", kind: token.Identifier},
		{name: "comment", expected: "comment", kind: token.Comment},
		{name: "left shift quotes an invalid rune", expected: "'�'", kind: token.LeftShift},
		{name: "rotate quotes an invalid rune", expected: "'�'", kind: token.Rotate},
		{name: "macro name quotes an invalid rune", expected: "'�'", kind: token.MacroName},
		{name: "plus", expected: "'+'", kind: '+'},
		{name: "newline", expected: `'\n'`, kind: token.Newline},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.kind.GoString())
		})
	}
}

func TestKindIsShift(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		kind     token.Kind
		expected bool
	}{
		{name: "left shift", kind: token.LeftShift, expected: true},
		{name: "right shift", kind: token.RightShift, expected: true},
		{name: "arithmetic shift", kind: token.ArithmeticShift, expected: true},
		{name: "rotate", kind: token.Rotate, expected: true},
		{name: "identifier", kind: token.Identifier, expected: false},
		{name: "less than", kind: '<', expected: false},
		{name: "build comment", kind: token.BuildComment, expected: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.kind.IsShift())
		})
	}
}

func TestTokenLocationAndSite(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("#define A B\n#define B MOVQ\nA\n"))
	macroFile := source.NewFile("m.h", []byte("MOVQ"))
	outerSite := source.Location{File: file, Span: source.Span{Start: 27, End: 28}}
	outer := &source.Expansion{
		Parent:       nil,
		Macro:        "A",
		Site:         outerSite,
		Definition:   source.Location{File: file, Span: source.Span{Start: 8, End: 9}},
		ReportedLine: 0,
	}
	inner := &source.Expansion{
		Parent:       outer,
		Macro:        "B",
		Site:         source.Location{File: file, Span: source.Span{Start: 10, End: 11}},
		Definition:   source.Location{File: file, Span: source.Span{Start: 20, End: 21}},
		ReportedLine: 0,
	}

	direct := token.Token{File: file, Expansion: nil, Text: "A", Span: source.Span{Start: 27, End: 28}, Kind: token.Identifier}
	assert.Equal(t, source.Location{File: file, Span: source.Span{Start: 27, End: 28}}, direct.Location())
	assert.Equal(t, direct.Location(), direct.Site())

	expanded := token.Token{File: macroFile, Expansion: inner, Text: "MOVQ", Span: source.Span{Start: 0, End: 4}, Kind: token.Identifier}
	assert.Equal(t, source.Location{File: macroFile, Span: source.Span{Start: 0, End: 4}}, expanded.Location())
	assert.Equal(t, outerSite, expanded.Site())
	assert.Equal(t, "A", expanded.Site().Text())
}

func TestTokenValueAndString(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		text           string
		expectedValue  string
		expectedString string
		kind           token.Kind
	}{
		{name: "plain identifier", text: "runtime.add", expectedValue: "runtime.add", expectedString: "runtime.add", kind: token.Identifier},
		{name: "middle dot", text: "·add", expectedValue: ".add", expectedString: "·add", kind: token.Identifier},
		{name: "division slash", text: "a∕b·c", expectedValue: "a/b.c", expectedString: "a∕b·c", kind: token.Identifier},
		{name: "end of stream", text: "anything", expectedValue: "anything", expectedString: "EOF", kind: token.EOF},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			next := token.Token{File: nil, Expansion: nil, Text: testCase.text, Span: source.Span{Start: 0, End: 0}, Kind: testCase.kind}
			assert.Equal(t, testCase.expectedValue, next.Value())
			assert.Equal(t, testCase.expectedString, next.String())
		})
	}
}

func TestSubstitute(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{name: "empty", text: "", expected: ""},
		{name: "unchanged", text: "a.b/c", expected: "a.b/c"},
		{name: "every substitute", text: "∕p∕q·r·s", expected: "/p/q.r.s"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, token.Substitute(testCase.text))
		})
	}
}

func TestEOFToken(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("RET\n"))
	location := source.Location{File: file, Span: source.Span{Start: 4, End: 4}}
	actual := token.EOFToken(location)

	expected := token.Token{File: file, Expansion: nil, Text: "EOF", Span: source.Span{Start: 4, End: 4}, Kind: token.EOF}
	assert.Equal(t, expected, actual)
	assert.Equal(t, location, actual.Location())
	assert.Equal(t, "EOF", actual.String())
}
