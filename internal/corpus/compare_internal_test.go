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

package corpus

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/internal/goasm"
)

const (
	testPath = "/corpus/x.s"
)

func amd64Tables(t *testing.T) *arch.Tables {
	t.Helper()
	architecture, err := architectures.New("amd64")
	require.NoError(t, err)
	return architecture.Rules().Tables
}

func amd64Case(path string) Case {
	return Case{Name: "x", Path: path, GOOS: "linux", GOARCH: "amd64", PackagePath: "", ObjectDirectory: "", Defines: nil, Dynlink: false, ExpectClean: true}
}

func parseSource(t *testing.T, content string) *ast.File {
	t.Helper()
	file, err := Parse(t.Context(), amd64Case(testPath), []byte(content))
	require.NoError(t, err)
	return file
}

func oracleError(stage, message string, line int) goasm.Error {
	return goasm.Error{File: testPath, Stage: stage, Message: message, Line: line}
}

func oracleStatement(word string, line int, operands []string, tokens [][]string) goasm.Statement {
	return goasm.Statement{File: testPath, Word: word, Cond: "", Prog: "", Operands: operands, Tokens: tokens, Labels: nil, Line: line, Pseudo: false, Jump: false, Appended: true}
}

func response(oracleErrors []goasm.Error, statements []goasm.Statement) goasm.Response {
	return goasm.Response{Fatal: "", Panic: "", Errors: oracleErrors, Statements: statements, Tokens: nil, AllowABI: false}
}

func kinds(mismatches []Mismatch) []string {
	result := make([]string, 0, len(mismatches))
	for _, mismatch := range mismatches {
		result = append(result, mismatch.Kind)
	}
	return result
}

func TestMismatchString(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "line 7: operand: detail", Mismatch{Kind: "operand", Detail: "detail", Line: 7}.String())
	assert.Equal(t, "token count: asmast 1, go 2", Mismatch{Kind: "token count", Detail: "asmast 1, go 2", Line: 0}.String())
}

func TestFirstLine(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "panic: boom", firstLine("panic: boom\ngoroutine 1\n"))
	assert.Equal(t, "single", firstLine("single"))
	assert.Empty(t, firstLine(""))
}

func TestIncludeDirectories(t *testing.T) {
	t.Parallel()

	shared := []string{"/object", "/goroot/pkg/include"}
	testCases := []struct {
		name        string
		directories []string
		object      string
		expected    []string
	}{
		{name: "shared object directory", directories: shared, object: "", expected: shared},
		{name: "own object directory", directories: shared, object: "/own", expected: []string{"/own", "/goroot/pkg/include"}},
		{name: "no shared directories", directories: nil, object: "/own", expected: nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			current := amd64Case(testPath)
			current.ObjectDirectory = testCase.object
			environment := Environment{Oracle: nil, IncludeDirectories: testCase.directories}
			assert.Equal(t, testCase.expected, includeDirectories(environment, current))
		})
	}
	assert.Equal(t, []string{"/object", "/goroot/pkg/include"}, shared, "the shared slice is not modified")
}

func TestCompareFatal(t *testing.T) {
	t.Parallel()

	clean := parseSource(t, "RET\n")
	redefined := parseSource(t, "#define A 1\n#define A 2\nRET\n")
	testCases := []struct {
		name     string
		file     *ast.File
		fatal    string
		expected []Mismatch
	}{
		{name: "neither", file: clean, fatal: "", expected: nil},
		{name: "missing", file: clean, fatal: "x.s:2: redefinition of macro: A", expected: []Mismatch{{Kind: "missing fatal", Detail: "x.s:2: redefinition of macro: A", Line: 0}}},
		{name: "extra", file: redefined, fatal: "", expected: []Mismatch{{Kind: "extra fatal", Detail: "redefinition of macro: A", Line: 0}}},
		{name: "same message", file: redefined, fatal: "x.s:2: redefinition of macro: A", expected: nil},
		{name: "longer message", file: redefined, fatal: "x.s:2: redefinition of macro: A (previous)", expected: nil},
		{name: "different message", file: redefined, fatal: "x.s:2: something else", expected: []Mismatch{{Kind: "fatal message", Detail: `asmast "redefinition of macro: A", go "x.s:2: something else"`, Line: 0}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			answer := response(nil, nil)
			answer.Fatal = testCase.fatal
			assert.Equal(t, testCase.expected, compareFatal(testCase.file, answer))
		})
	}
}

func TestCompareErrors(t *testing.T) {
	t.Parallel()

	unknown := parseSource(t, "TEXT ·f(SB),$0\n\tFOO AX\n\tRET\n")
	undefined := parseSource(t, "TEXT ·f(SB),$0\n\tJMP nowhere\n\tRET\n")
	testCases := []struct {
		name       string
		file       *ast.File
		errors     []goasm.Error
		statements []goasm.Statement
		expected   []string
	}{
		{name: "same line", file: unknown, errors: []goasm.Error{oracleError("parse", "unrecognized instruction", 2)}, statements: nil, expected: []string{}},
		{name: "extra error", file: unknown, errors: nil, statements: nil, expected: []string{"extra error"}},
		{name: "missing and extra", file: unknown, errors: []goasm.Error{oracleError("operand", "bad", 3)}, statements: nil, expected: []string{"extra error", "missing error"}},
		{name: "tolerated stage", file: unknown, errors: []goasm.Error{oracleError("instruction", "bad form", 2)}, statements: nil, expected: []string{}},
		{name: "matching labels", file: undefined, errors: []goasm.Error{oracleError("label", "undefined label nowhere", 4)}, statements: nil, expected: []string{}},
		{name: "different labels", file: undefined, errors: []goasm.Error{oracleError("label", "something", 4)}, statements: nil, expected: []string{"label errors"}},
		{name: "missing labels", file: undefined, errors: nil, statements: nil, expected: []string{"label errors"}},
		{
			name: "labels ignored after a rejected instruction",
			file: undefined,
			errors: []goasm.Error{
				oracleError("label", "something", 4),
				oracleError("parse", "moved", 4),
			},
			statements: []goasm.Statement{{File: testPath, Word: "JMP", Cond: "", Prog: "", Operands: nil, Tokens: nil, Labels: nil, Line: 2, Pseudo: false, Jump: true, Appended: false}},
			expected:   []string{},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, kinds(compareErrors(testCase.file, response(testCase.errors, testCase.statements))))
		})
	}
}

func TestCompareErrorsDetail(t *testing.T) {
	t.Parallel()

	file := parseSource(t, "TEXT ·f(SB),$0\n\tFOO AX\n\tRET\n")
	mismatches := compareErrors(file, response([]goasm.Error{oracleError("pseudo", "bad pseudo", 1)}, nil))
	assert.Equal(t, []Mismatch{
		{Kind: "missing error", Detail: "x.s [pseudo] bad pseudo", Line: 1},
		{Kind: "extra error", Detail: `x.s [parse] unrecognized instruction "FOO"`, Line: 2},
	}, mismatches)
}

func TestInstructionRejected(t *testing.T) {
	t.Parallel()

	pseudo := oracleStatement("TEXT", 1, nil, nil)
	pseudo.Pseudo = true
	pseudo.Appended = false
	dropped := oracleStatement("MOVQ", 2, nil, nil)
	dropped.Appended = false
	testCases := []struct {
		name     string
		answer   goasm.Response
		expected bool
	}{
		{name: "nothing", answer: response(nil, nil), expected: false},
		{name: "instruction error", answer: response([]goasm.Error{oracleError("instruction", "bad", 1)}, nil), expected: true},
		{name: "other error", answer: response([]goasm.Error{oracleError("operand", "bad", 1)}, nil), expected: false},
		{name: "pseudo not appended", answer: response(nil, []goasm.Statement{pseudo}), expected: false},
		{name: "instruction appended", answer: response(nil, []goasm.Statement{oracleStatement("MOVQ", 2, nil, nil)}), expected: false},
		{name: "instruction not appended", answer: response(nil, []goasm.Statement{dropped}), expected: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, instructionRejected(testCase.answer))
		})
	}
}

func TestCompareOperands(t *testing.T) {
	t.Parallel()

	file := parseSource(t, "loop:\n\tMOVQ $1, AX\n\tRET\n")
	movq := func(first string) goasm.Statement {
		return oracleStatement("MOVQ", 2, []string{first, "AX"}, [][]string{{"$", "1"}, {"AX"}})
	}
	ret := oracleStatement("RET", 3, nil, nil)
	pseudo := movq("$9")
	pseudo.Pseudo = true
	testCases := []struct {
		name       string
		statements []goasm.Statement
		expected   []Mismatch
		checked    int
	}{
		{name: "agree", statements: []goasm.Statement{movq("$1"), ret}, expected: nil, checked: 2},
		{
			name:       "operand differs",
			statements: []goasm.Statement{movq("$2"), ret},
			expected:   []Mismatch{{Kind: "operand", Detail: `MOVQ operand 0: asmast "$1", go "$2" (*ast.Immediate, source "$ 1")`, Line: 2}},
			checked:    2,
		},
		{name: "operands skipped when the oracle failed one", statements: []goasm.Statement{oracleStatement("MOVQ", 2, nil, nil), ret}, expected: nil, checked: 0},
		{name: "pseudo statements are skipped", statements: []goasm.Statement{pseudo, ret}, expected: nil, checked: 0},
		{
			name:       "word differs",
			statements: []goasm.Statement{oracleStatement("ADDQ", 2, nil, nil), ret},
			expected:   []Mismatch{{Kind: "statement alignment", Detail: `#0 asmast "MOVQ", go "ADDQ"`, Line: 2}},
			checked:    0,
		},
		{
			name:       "oracle has more statements",
			statements: []goasm.Statement{movq("$1"), ret, oracleStatement("NOP", 4, nil, nil)},
			expected:   []Mismatch{{Kind: "statement count", Detail: "asmast 2, go 3", Line: 4}},
			checked:    2,
		},
		{
			name:       "oracle has fewer statements",
			statements: []goasm.Statement{movq("$1")},
			expected:   []Mismatch{{Kind: "statement count", Detail: "asmast 2, go 1", Line: 0}},
			checked:    2,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			mismatches, checked := compareOperands(file, response(nil, testCase.statements), amd64Tables(t))
			assert.Equal(t, testCase.expected, mismatches)
			assert.Equal(t, testCase.checked, checked)
		})
	}
}

func TestCompareOperandsCapsMismatches(t *testing.T) {
	t.Parallel()

	var source strings.Builder
	var statements []goasm.Statement
	for line := 1; line <= 7; line++ {
		source.WriteString("\tMOVQ $1, AX\n")
		statements = append(statements, oracleStatement("MOVQ", line, []string{"$2", "AX"}, [][]string{{"$", "1"}, {"AX"}}))
	}
	mismatches, checked := compareOperands(parseSource(t, source.String()), response(nil, statements), amd64Tables(t))
	assert.Len(t, mismatches, maximumOperandMismatches)
	assert.Equal(t, 14, checked)
}

func TestCompareStructureUnknownArchitecture(t *testing.T) {
	t.Parallel()

	current := amd64Case(testPath)
	current.GOARCH = "vax"
	mismatches, checked, err := compareStructure(t.Context(), current, parseSource(t, "RET\n"), response(nil, nil))
	require.NoError(t, err)
	require.Len(t, mismatches, 1)
	assert.Equal(t, "architecture", mismatches[0].Kind)
	assert.Zero(t, checked)
}

func TestCompareStructureChecksOperands(t *testing.T) {
	t.Parallel()

	statements := []goasm.Statement{oracleStatement("MOVQ", 1, []string{"$2", "AX"}, [][]string{{"$", "1"}, {"AX"}})}
	mismatches, checked, err := compareStructure(t.Context(), amd64Case(testPath), parseSource(t, "\tMOVQ $1, AX\n"), response(nil, statements))
	require.NoError(t, err)
	assert.Equal(t, []string{"operand"}, kinds(mismatches))
	assert.Equal(t, 2, checked)
}

func TestCompareStructureReportsCancellationAsAnError(t *testing.T) {
	t.Parallel()

	file := parseSource(t, "\tMOVQ $1, AX\n")
	cause := errors.New("comparison abandoned")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	mismatches, checked, err := compareStructure(ctx, amd64Case(testPath), file, response(nil, nil))
	require.ErrorIs(t, err, cause)
	assert.Empty(t, mismatches)
	assert.Zero(t, checked)
}

func TestLineMismatchesAreOrdered(t *testing.T) {
	t.Parallel()

	comparison := newErrorComparison(response([]goasm.Error{
		{File: "/corpus/y.s", Stage: "operand", Message: "b", Line: 4},
		oracleError("parse", "a", 4),
		oracleError("operand", "c", 2),
	}, nil))
	for range 5 {
		assert.Equal(t, []Mismatch{
			{Kind: "missing error", Detail: "x.s [operand] c", Line: 2},
			{Kind: "missing error", Detail: "x.s [parse] a", Line: 4},
			{Kind: "missing error", Detail: "y.s [operand] b", Line: 4},
		}, comparison.lineMismatches())
	}
}

func TestCompareTokens(t *testing.T) {
	t.Parallel()

	file := parseSource(t, "#define N 1\nMOVQ $N, AX\n")
	expected := func() []goasm.Token {
		return []goasm.Token{
			{Kind: "'#'", Text: "#", File: testPath, Line: 1},
			{Kind: "identifier", Text: "MOVQ", File: testPath, Line: 2},
			{Kind: "'$'", Text: "$", File: testPath, Line: 2},
			{Kind: "integer constant", Text: "1", File: testPath, Line: 2},
			{Kind: "','", Text: ",", File: testPath, Line: 2},
			{Kind: "identifier", Text: "AX", File: testPath, Line: 2},
			{Kind: "'\\n'", Text: "\n", File: testPath, Line: 2},
		}
	}
	tokens := func(mutate func([]goasm.Token) []goasm.Token) goasm.Response {
		answer := response(nil, nil)
		answer.Tokens = mutate(expected())
		return answer
	}

	assert.Nil(t, compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token { return stream })))

	mismatches := compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token {
		stream[3].Text = "2"
		return stream
	}))
	assert.Equal(t, []Mismatch{{Kind: "token", Detail: `#3 asmast integer constant "1", go integer constant "2"`, Line: 2}}, mismatches)

	mismatches = compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token {
		stream[1].Kind = "'#'"
		return stream
	}))
	assert.Equal(t, []string{"token"}, kinds(mismatches))

	mismatches = compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token {
		stream[5].Line = 9
		return stream
	}))
	assert.Equal(t, []Mismatch{{Kind: "token line", Detail: `#5 "AX" asmast line 2, go line 9`, Line: 2}}, mismatches)

	assert.Nil(t, compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token {
		stream[0].Line = 9
		stream[6].Line = 9
		return stream
	})), "newline and '#' lines are not compared")

	mismatches = compareTokens(file, tokens(func(stream []goasm.Token) []goasm.Token { return stream[:5] }))
	assert.Equal(t, []Mismatch{{Kind: "token count", Detail: "asmast 7, go 5", Line: 0}}, mismatches)
}

func TestParseCase(t *testing.T) {
	t.Parallel()

	objectDirectory := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(objectDirectory, "go_asm.h"), []byte("#define const_size 16\n"), 0o600))
	current := amd64Case(filepath.Join(t.TempDir(), "x.s"))
	current.ObjectDirectory = objectDirectory
	current.Dynlink = true
	current.Defines = []string{"EXTRA=3"}
	file, err := Parse(t.Context(), current, []byte("#include \"go_asm.h\"\nMOVQ $const_size, AX\nMOVQ $EXTRA, BX\n"))
	require.NoError(t, err)
	assert.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Equal(t, "amd64", file.GOARCH)

	current.ObjectDirectory = filepath.Join(objectDirectory, "absent")
	_, err = Parse(t.Context(), current, []byte("RET\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")

	empty := t.TempDir()
	current.ObjectDirectory = empty
	_, err = Parse(t.Context(), current, []byte("RET\n"))
	require.Error(t, err)

	invalid := amd64Case(testPath)
	invalid.GOARCH = "vax"
	_, err = Parse(t.Context(), invalid, []byte("RET\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus: x:")
}

func TestReadCorpusFile(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "x.s")
	require.NoError(t, os.WriteFile(path, []byte("RET\n"), 0o600))
	content, err := readCorpusFile(path)
	require.NoError(t, err)
	assert.Equal(t, "RET\n", string(content))

	_, err = readCorpusFile(filepath.Join(directory, "missing.s"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")

	_, err = readCorpusFile(filepath.Join(directory, "absent", "x.s"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")
}

func TestCompareFailsBeforeTheOracle(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "x.s")
	require.NoError(t, os.WriteFile(path, []byte("RET\n"), 0o600))
	environment := Environment{Oracle: nil, IncludeDirectories: nil}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Compare(cancelled, environment, amd64Case(path))
	require.ErrorIs(t, err, context.Canceled)

	_, err = Compare(t.Context(), environment, amd64Case(filepath.Join(directory, "missing.s")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")

	invalid := amd64Case(path)
	invalid.GOARCH = "vax"
	_, err = Compare(t.Context(), environment, invalid)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "corpus:")
}
