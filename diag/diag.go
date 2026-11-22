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

package diag

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"piko.sh/asmast/source"
)

// Severity grades a diagnostic.
type Severity uint8

const (
	// SeverityError marks a problem that makes the diagnostic list report an error.
	SeverityError Severity = iota

	// SeverityWarning marks a non-fatal problem, including syntax errors in tolerant mode.
	SeverityWarning

	// SeverityNote carries extra information about another diagnostic.
	SeverityNote
)

// Stage names the part of the pipeline that raised a diagnostic.
type Stage uint8

const (
	// StageScan is the tokeniser.
	StageScan Stage = iota

	// StagePreprocess identifies preprocessor directives and macro expansion.
	StagePreprocess

	// StageParse is statement and operand parsing.
	StageParse

	// StagePseudo is the checking of TEXT, DATA, GLOBL, PCDATA, FUNCDATA and PCALIGN.
	StagePseudo

	// StageSuffix is the checking of instruction suffixes such as .P or .Z.
	StageSuffix

	// StageResolve is symbol, label and function resolution.
	StageResolve

	// StageStructure is the checking of wasm block structure.
	StageStructure
)

var (
	// ErrScan is the sentinel for tokeniser diagnostics.
	ErrScan = errors.New("diag: scan error")

	// ErrPreprocess is the sentinel for preprocessor diagnostics.
	ErrPreprocess = errors.New("diag: preprocess error")

	// ErrParse is the sentinel for parse diagnostics.
	ErrParse = errors.New("diag: parse error")

	// ErrPseudo is the sentinel for pseudo-instruction diagnostics.
	ErrPseudo = errors.New("diag: pseudo-instruction error")

	// ErrSuffix is the sentinel for instruction suffix diagnostics.
	ErrSuffix = errors.New("diag: suffix error")

	// ErrResolve is the sentinel for resolution diagnostics.
	ErrResolve = errors.New("diag: resolve error")

	// ErrStructure is the sentinel for wasm structure diagnostics.
	ErrStructure = errors.New("diag: structure error")

	// ErrUnknownStage is the sentinel for diagnostics with an unrecognised Stage value.
	ErrUnknownStage = errors.New("diag: unknown stage error")
)

var (
	// severityNames names each severity, indexed by Severity.
	severityNames = [...]string{SeverityError: "error", SeverityWarning: "warning", SeverityNote: "note"}

	// stageNames names each stage, indexed by Stage.
	stageNames = [...]string{
		StageScan: "scan", StagePreprocess: "preprocess", StageParse: "parse", StagePseudo: "pseudo",
		StageSuffix: "suffix", StageResolve: "resolve", StageStructure: "structure",
	}

	// stageErrors holds each stage's sentinel, indexed by Stage.
	stageErrors = [...]error{
		StageScan: ErrScan, StagePreprocess: ErrPreprocess, StageParse: ErrParse, StagePseudo: ErrPseudo,
		StageSuffix: ErrSuffix, StageResolve: ErrResolve, StageStructure: ErrStructure,
	}
)

// String names the severity.
//
// Returns string which is "error", "warning", "note" or "severity(n)" for an unknown
// severity.
func (s Severity) String() string {
	if int(s) < len(severityNames) {
		return severityNames[s]
	}
	return fmt.Sprintf("severity(%d)", uint8(s))
}

// String names the stage.
//
// Returns string which is the lowercase stage name or "stage(n)" for an unknown stage.
func (s Stage) String() string {
	if int(s) < len(stageNames) {
		return stageNames[s]
	}
	return fmt.Sprintf("stage(%d)", uint8(s))
}

// Code is a stable identifier for a kind of diagnostic.
type Code string

// Diagnostic is one reported problem.
type Diagnostic struct {
	// Location points to the problem or the macro invocation that produced it.
	Location source.Location

	// Code is the stable identifier of the kind of problem.
	Code Code

	// Message describes the problem, in the Go assembler's wording where it has one.
	Message string

	// Related lists further locations that explain the problem.
	Related []Related

	// Severity grades the problem.
	Severity Severity

	// Stage is the part of the pipeline that raised the problem.
	Stage Stage
}

// String formats the diagnostic using its logical file name and line number.
//
// Returns string which contains "file:line: message" or just the message for an unknown
// location.
func (d Diagnostic) String() string {
	position := d.Location.Logical()
	if !d.Location.Known() {
		return d.Message
	}
	return fmt.Sprintf("%s:%d: %s", position.Filename, position.Line, d.Message)
}

// Related is a secondary location attached to a diagnostic.
type Related struct {
	// Message explains its relevance.
	Message string

	// Location is the secondary location.
	Location source.Location
}

// Error wraps a diagnostic as an error that unwraps to the sentinel of its stage.
type Error struct {
	// Diagnostic is the wrapped diagnostic.
	Diagnostic Diagnostic
}

// Error formats the wrapped diagnostic.
//
// Returns string which is the formatted diagnostic.
func (e *Error) Error() string {
	return e.Diagnostic.String()
}

// Unwrap returns the sentinel error for the diagnostic's stage.
//
// Returns error which is one of the Err sentinels.
func (e *Error) Unwrap() error {
	return stageError(e.Diagnostic.Stage)
}

// List is an ordered collection of diagnostics.
type List []Diagnostic

// HasErrors reports whether any diagnostic is an error.
//
// Returns bool which is true when an error is present.
func (l List) HasErrors() bool {
	return slices.ContainsFunc(l, func(diagnostic Diagnostic) bool {
		return diagnostic.Severity == SeverityError
	})
}

// Errors selects error diagnostics in their original order.
//
// Returns List which holds shallow copies of the errors or is nil if there are none.
func (l List) Errors() List {
	return l.only(SeverityError)
}

// Without excludes diagnostics of the given severity and preserves order.
//
// Takes severity (Severity) which is the severity to omit.
//
// Returns List which holds shallow copies of the remaining diagnostics or is nil if none
// remain.
func (l List) Without(severity Severity) List {
	var kept List
	for _, diagnostic := range l {
		if diagnostic.Severity != severity {
			kept = append(kept, diagnostic)
		}
	}
	return kept
}

// Err joins the error diagnostics into one error, or returns nil when there are none.
//
// Returns error which unwraps to each diagnostic's stage sentinel.
func (l List) Err() error {
	var joined []error
	for _, diagnostic := range l {
		if diagnostic.Severity == SeverityError {
			joined = append(joined, &Error{Diagnostic: diagnostic})
		}
	}
	return errors.Join(joined...)
}

// Sort stably orders diagnostics in place by physical file name and byte offset.
func (l List) Sort() {
	slices.SortStableFunc(l, func(left, right Diagnostic) int {
		leftName, rightName := fileName(left.Location), fileName(right.Location)
		if leftName != rightName {
			return strings.Compare(leftName, rightName)
		}
		return cmp.Compare(left.Location.Span.Start, right.Location.Span.Start)
	})
}

// String appends a newline after each formatted diagnostic.
//
// Returns string which is empty for an empty list.
func (l List) String() string {
	var builder strings.Builder
	for _, diagnostic := range l {
		builder.WriteString(diagnostic.String())
		builder.WriteByte('\n')
	}
	return builder.String()
}

// only selects diagnostics of the given severity in their original order.
//
// Takes severity (Severity) which is the severity to keep.
//
// Returns List which is nil if no diagnostics match.
func (l List) only(severity Severity) List {
	var kept List
	for _, diagnostic := range l {
		if diagnostic.Severity == severity {
			kept = append(kept, diagnostic)
		}
	}
	return kept
}

// stageError finds the sentinel for a diagnostic stage.
//
// Takes stage (Stage) which is the stage to look up.
//
// Returns error which is the stage sentinel or ErrUnknownStage for an unknown stage.
func stageError(stage Stage) error {
	if int(stage) < len(stageErrors) {
		return stageErrors[stage]
	}
	return ErrUnknownStage
}

// fileName returns the name of a location's file, or "" for an unknown location.
//
// Takes location (source.Location) which is the location to name.
//
// Returns string which is the file name.
func fileName(location source.Location) string {
	if location.File == nil {
		return ""
	}
	return location.File.Name()
}
