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

package diag_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/diag"
	"piko.sh/asmast/source"
)

func makeDiagnostic(t *testing.T, location source.Location, message string, severity diag.Severity, stage diag.Stage) diag.Diagnostic {
	t.Helper()

	return diag.Diagnostic{
		Location: location,
		Code:     diag.Code("test-" + message),
		Message:  message,
		Related:  nil,
		Severity: severity,
		Stage:    stage,
	}
}

func unknownLocation() source.Location {
	return source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
}

func TestSeverityString(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		severity diag.Severity
	}{
		{name: "error", expected: "error", severity: diag.SeverityError},
		{name: "warning", expected: "warning", severity: diag.SeverityWarning},
		{name: "note", expected: "note", severity: diag.SeverityNote},
		{name: "out of range", expected: "severity(3)", severity: diag.SeverityNote + 1},
		{name: "largest value", expected: "severity(255)", severity: diag.Severity(255)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.severity.String())
		})
	}
}

func TestStageStringAndSentinel(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		sentinel error
		name     string
		expected string
		stage    diag.Stage
	}{
		{sentinel: diag.ErrScan, name: "scan", expected: "scan", stage: diag.StageScan},
		{sentinel: diag.ErrPreprocess, name: "preprocess", expected: "preprocess", stage: diag.StagePreprocess},
		{sentinel: diag.ErrParse, name: "parse", expected: "parse", stage: diag.StageParse},
		{sentinel: diag.ErrPseudo, name: "pseudo", expected: "pseudo", stage: diag.StagePseudo},
		{sentinel: diag.ErrSuffix, name: "suffix", expected: "suffix", stage: diag.StageSuffix},
		{sentinel: diag.ErrResolve, name: "resolve", expected: "resolve", stage: diag.StageResolve},
		{sentinel: diag.ErrStructure, name: "structure", expected: "structure", stage: diag.StageStructure},
		{sentinel: diag.ErrUnknownStage, name: "out of range maps to unknown stage", expected: "stage(7)", stage: diag.StageStructure + 1},
	}
	sentinels := []error{
		diag.ErrScan, diag.ErrPreprocess, diag.ErrParse, diag.ErrPseudo, diag.ErrSuffix, diag.ErrResolve, diag.ErrStructure, diag.ErrUnknownStage,
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.stage.String())

			wrapped := &diag.Error{Diagnostic: makeDiagnostic(t, unknownLocation(), "bad", diag.SeverityError, testCase.stage)}
			assert.Same(t, testCase.sentinel, wrapped.Unwrap())
			require.ErrorIs(t, wrapped, testCase.sentinel)
			for _, other := range sentinels {
				if !errors.Is(other, testCase.sentinel) {
					assert.NotErrorIs(t, wrapped, other)
				}
			}
		})
	}
}

func TestDiagnosticString(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("MOVQ AX, BX\nBAD\n#line 40 \"gen.s\"\nWORSE\n"))
	file.AddLineDirective(file.LineStart(4), "gen.s", 40)

	testCases := []struct {
		name     string
		expected string
		location source.Location
	}{
		{name: "unknown location", expected: "oops", location: unknownLocation()},
		{name: "first line", expected: "a.s:1: oops", location: source.Location{File: file, Span: source.Span{Start: 0, End: 4}}},
		{name: "second line", expected: "a.s:2: oops", location: source.Location{File: file, Span: source.Span{Start: 12, End: 15}}},
		{name: "after line directive", expected: "gen.s:40: oops", location: source.Location{File: file, Span: source.Span{Start: file.LineStart(4), End: file.LineStart(4) + 5}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			diagnostic := makeDiagnostic(t, testCase.location, "oops", diag.SeverityError, diag.StageParse)
			assert.Equal(t, testCase.expected, diagnostic.String())

			wrapped := &diag.Error{Diagnostic: diagnostic}
			assert.Equal(t, testCase.expected, wrapped.Error())
		})
	}
}

func TestListHasErrorsAndErrors(t *testing.T) {
	t.Parallel()

	warning := makeDiagnostic(t, unknownLocation(), "warn", diag.SeverityWarning, diag.StageScan)
	note := makeDiagnostic(t, unknownLocation(), "note", diag.SeverityNote, diag.StageScan)
	firstError := makeDiagnostic(t, unknownLocation(), "first", diag.SeverityError, diag.StageScan)
	secondError := makeDiagnostic(t, unknownLocation(), "second", diag.SeverityError, diag.StageResolve)

	testCases := []struct {
		name           string
		list           diag.List
		expectedErrors diag.List
		hasErrors      bool
	}{
		{name: "empty", list: nil, expectedErrors: nil, hasErrors: false},
		{name: "warnings and notes only", list: diag.List{warning, note}, expectedErrors: nil, hasErrors: false},
		{name: "mixed", list: diag.List{warning, firstError, note, secondError}, expectedErrors: diag.List{firstError, secondError}, hasErrors: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.hasErrors, testCase.list.HasErrors())
			assert.Equal(t, testCase.expectedErrors, testCase.list.Errors())
		})
	}
}

func TestListErr(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("A\nB\n"))
	warning := makeDiagnostic(t, unknownLocation(), "warn", diag.SeverityWarning, diag.StageScan)
	scanError := makeDiagnostic(t, source.Location{File: file, Span: source.Span{Start: 0, End: 1}}, "scan failed", diag.SeverityError, diag.StageScan)
	resolveError := makeDiagnostic(t, source.Location{File: file, Span: source.Span{Start: 2, End: 3}}, "resolve failed", diag.SeverityError, diag.StageResolve)

	t.Run("no errors gives nil", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, diag.List{warning}.Err())
		require.NoError(t, diag.List(nil).Err())
	})

	t.Run("errors are joined", func(t *testing.T) {
		t.Parallel()

		err := diag.List{warning, scanError, resolveError}.Err()
		require.Error(t, err)
		require.ErrorIs(t, err, diag.ErrScan)
		require.ErrorIs(t, err, diag.ErrResolve)
		assert.NotErrorIs(t, err, diag.ErrParse)
		assert.Equal(t, "a.s:1: scan failed\na.s:2: resolve failed", err.Error())

		var wrapped *diag.Error
		require.ErrorAs(t, err, &wrapped)
		assert.Equal(t, scanError, wrapped.Diagnostic)

		assert.NoError(t, errors.Unwrap(err))
		multiple, isJoined := err.(interface{ Unwrap() []error })
		require.True(t, isJoined)
		assert.Len(t, multiple.Unwrap(), 2)
	})
}

func TestListSort(t *testing.T) {
	t.Parallel()

	fileA := source.NewFile("a.s", []byte("0123456789"))
	fileB := source.NewFile("b.s", []byte("0123456789"))
	at := func(file *source.File, offset int) source.Location {
		return source.Location{File: file, Span: source.Span{Start: offset, End: offset + 1}}
	}

	list := diag.List{
		makeDiagnostic(t, at(fileB, 1), "b1", diag.SeverityError, diag.StageParse),
		makeDiagnostic(t, at(fileA, 5), "a5 first", diag.SeverityError, diag.StageParse),
		makeDiagnostic(t, unknownLocation(), "unknown", diag.SeverityWarning, diag.StageScan),
		makeDiagnostic(t, at(fileA, 2), "a2", diag.SeverityError, diag.StageParse),
		makeDiagnostic(t, at(fileA, 5), "a5 second", diag.SeverityNote, diag.StageParse),
		makeDiagnostic(t, at(fileB, 0), "b0", diag.SeverityError, diag.StageParse),
	}
	list.Sort()

	messages := make([]string, 0, len(list))
	for _, diagnostic := range list {
		messages = append(messages, diagnostic.Message)
	}
	assert.Equal(t, []string{"unknown", "a2", "a5 first", "a5 second", "b0", "b1"}, messages)
}

func TestListString(t *testing.T) {
	t.Parallel()

	file := source.NewFile("a.s", []byte("A\nB\n"))
	list := diag.List{
		makeDiagnostic(t, source.Location{File: file, Span: source.Span{Start: 2, End: 3}}, "second line", diag.SeverityError, diag.StageParse),
		makeDiagnostic(t, unknownLocation(), "nowhere", diag.SeverityWarning, diag.StageScan),
	}
	assert.Equal(t, "a.s:2: second line\nnowhere\n", list.String())
	assert.Empty(t, diag.List(nil).String())
}

func TestListWithoutLeavesOutOneSeverity(t *testing.T) {
	t.Parallel()

	warning := diag.Diagnostic{Location: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}, Code: "W", Message: "w", Related: nil, Severity: diag.SeverityWarning, Stage: diag.StageScan}
	failure := warning
	failure.Severity = diag.SeverityError
	list := diag.List{warning, failure, warning}

	assert.Equal(t, diag.List{warning, warning}, list.Without(diag.SeverityError))
	assert.Equal(t, diag.List{failure}, list.Without(diag.SeverityWarning))
	assert.Nil(t, diag.List{failure}.Without(diag.SeverityError))
	assert.Nil(t, diag.List(nil).Without(diag.SeverityError))
}
