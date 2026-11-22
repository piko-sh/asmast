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

package conformance

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/printer"
	"piko.sh/asmast/scanner"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

var (
	// ErrConformance identifies failures of the conformance checks.
	ErrConformance = errors.New("conformance: failure")
)

// Reparse parses formatted source with the original options.
//
// Takes content ([]byte) which holds the formatted source.
//
// Returns *ast.File which holds the new parse.
// Returns error when parsing fails.
type Reparse func(content []byte) (*ast.File, error)

// Check joins failures from the source, range and traversal checks. Formatting is checked
// only when reparse is non-nil and the file has no errors.
//
// Takes file (*ast.File) which is the parsed file.
// Takes tables (*arch.Tables) which supplies register names for operand comparison.
// Takes reparse (Reparse) which parses formatted source.
//
// Returns error which joins every failure, or nil.
func Check(file *ast.File, tables *arch.Tables, reparse Reparse) error {
	if file == nil {
		return fmt.Errorf("%w: nil AST file", ErrConformance)
	}
	failures := []error{
		Lossless(file.Source),
		ranges(file),
		reachable(file),
	}
	if reparse != nil && !file.Diagnostics.HasErrors() {
		failures = append(failures, FormatRoundTrip(file, tables, reparse))
	}
	return errors.Join(failures...)
}

// Lossless checks that a file's tokens and comments, with whitespace between them,
// reproduce it byte for byte.
//
// Takes file (*source.File) which is the file to scan.
//
// Returns error when the file is nil, spans are invalid or non-whitespace goes unscanned.
func Lossless(file *source.File) error {
	if file == nil {
		return fmt.Errorf("%w: nil source file", ErrConformance)
	}
	result := scanner.ScanFile(file)
	type piece struct{ start, end int }
	pieces := make([]piece, 0, len(result.Tokens)+len(result.Comments))
	for _, current := range result.Tokens {
		if current.Kind != token.EOF && current.Kind != token.BuildComment {
			pieces = append(pieces, piece{start: current.Span.Start, end: current.Span.End})
		}
	}
	for _, comment := range result.Comments {
		pieces = append(pieces, piece{start: comment.Span.Start, end: comment.Span.End})
	}
	slices.SortFunc(pieces, func(left, right piece) int { return cmp.Compare(left.start, right.start) })
	content := file.Content()
	position := 0
	if bytes.HasPrefix(content, []byte("\uFEFF")) {
		position = len("\uFEFF")
	}
	var rebuilt bytes.Buffer
	_, _ = rebuilt.Write(content[:position])
	for _, current := range pieces {
		if current.start < position || current.end < current.start || current.end > len(content) {
			return fmt.Errorf("%w: %s: piece %d:%d overlaps or leaves the file", ErrConformance, file.Name(), current.start, current.end)
		}
		gap := content[position:current.start]
		if strings.Trim(string(gap), " \t\r") != "" {
			return fmt.Errorf("%w: %s: non-whitespace %q between tokens at %d", ErrConformance, file.Name(), gap, position)
		}
		_, _ = rebuilt.Write(gap)
		_, _ = rebuilt.Write(content[current.start:current.end])
		position = current.end
	}
	tail := content[position:]
	if strings.Trim(string(tail), " \t\r") != "" {
		return fmt.Errorf("%w: %s: unscanned tail %q", ErrConformance, file.Name(), tail)
	}
	_, _ = rebuilt.Write(tail)
	if !bytes.Equal(rebuilt.Bytes(), content) {
		return fmt.Errorf("%w: %s: rebuilt file differs", ErrConformance, file.Name())
	}
	return nil
}

// FormatRoundTrip checks that formatting is idempotent and preserves the statement
// summary and error status.
//
// A nil reparse causes a panic when both file and its source are present.
//
// Takes file (*ast.File) which is the parsed file.
// Takes tables (*arch.Tables) which supplies register names.
// Takes reparse (Reparse) which parses formatted source.
//
// Returns error when input is missing, reparsing or rendering fails, or formatting
// changes the output, summary or error status.
func FormatRoundTrip(file *ast.File, tables *arch.Tables, reparse Reparse) error {
	if file == nil || file.Source == nil {
		return fmt.Errorf("%w: nil AST or source file", ErrConformance)
	}
	formatted := printer.Format(file)
	again, err := reparse(formatted)
	if err != nil {
		return fmt.Errorf("%w: reparse: %w", ErrConformance, err)
	}
	if twice := printer.Format(again); !bytes.Equal(twice, formatted) {
		return fmt.Errorf("%w: %s: formatting is not idempotent", ErrConformance, file.Source.Name())
	}
	before, err := summary(file, tables)
	if err != nil {
		return err
	}
	after, err := summary(again, tables)
	if err != nil {
		return err
	}
	if before != after {
		return fmt.Errorf("%w: %s: formatting changed the parse:\n%s", ErrConformance, file.Source.Name(), firstDifference(before, after))
	}
	if file.Diagnostics.HasErrors() != again.Diagnostics.HasErrors() {
		return fmt.Errorf("%w: %s: formatting changed whether the file has errors", ErrConformance, file.Source.Name())
	}
	return nil
}

// ranges checks that every node's token range lies inside the token stream and inside its
// parent's range, and that every token's span lies inside its file.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns error when the file is nil or a span or range is invalid.
func ranges(file *ast.File) error {
	if file == nil {
		return fmt.Errorf("%w: nil AST file", ErrConformance)
	}
	for index, current := range file.Tokens {
		if current.File == nil {
			continue
		}
		if current.Span.Start < 0 || current.Span.End > current.File.Size() || current.Span.Start > current.Span.End {
			return fmt.Errorf("%w: token %d %q has span %s outside %s", ErrConformance, index, current.Text, current.Span, current.File.Name())
		}
	}
	var failure error
	var check func(parent ast.Range, node ast.Node)
	check = func(parent ast.Range, node ast.Node) {
		if failure != nil {
			return
		}
		nodeRange := node.TokenRange()
		if nodeRange.Start < parent.Start || nodeRange.End > parent.End || nodeRange.Start > nodeRange.End {
			failure = fmt.Errorf("%w: %T range %d:%d outside parent %d:%d", ErrConformance, node, nodeRange.Start, nodeRange.End, parent.Start, parent.End)
			return
		}
		for child := range ast.Children(node) {
			check(nodeRange, child)
		}
	}
	check(file.TokenRange(), file)
	return failure
}

// reachable compares node counts from Walk and Preorder and checks the statement count
// from Preorder against the file.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns error when the file is nil or the counts differ.
func reachable(file *ast.File) error {
	if file == nil {
		return fmt.Errorf("%w: nil AST file", ErrConformance)
	}
	walked := 0
	ast.Walk(file, func(ast.Node) bool {
		walked++
		return true
	})
	preordered := 0
	statements := 0
	for node := range ast.Preorder(file) {
		preordered++
		if _, ok := node.(ast.Statement); ok {
			statements++
		}
	}
	if walked != preordered {
		return fmt.Errorf("%w: Walk visited %d nodes, Preorder %d", ErrConformance, walked, preordered)
	}
	if statements != len(file.Statements) {
		return fmt.Errorf("%w: Preorder visited %d statements of %d", ErrConformance, statements, len(file.Statements))
	}
	return nil
}

// summary renders the statements and operands of a file for comparison.
//
// Takes file (*ast.File) which is the parsed file.
// Takes tables (*arch.Tables) which supplies register names.
//
// Returns string which is one line per statement.
// Returns error when an operand cannot be rendered.
func summary(file *ast.File, tables *arch.Tables) (string, error) {
	var builder strings.Builder
	for _, statement := range file.Statements {
		_, _ = fmt.Fprintf(&builder, "%T %s", statement, ast.Word(statement))
		if instruction, ok := statement.(*ast.Instruction); ok && len(instruction.Suffixes) > 0 {
			builder.WriteString("." + strings.Join(instruction.Suffixes, "."))
		}
		if label, ok := statement.(*ast.Label); ok {
			builder.WriteString(" " + label.Name)
		}
		for _, operand := range ast.OperandsOf(statement) {
			rendered, err := printer.GoDebug(tables, operand)
			if err != nil {
				return "", fmt.Errorf("%w: %w", ErrConformance, err)
			}
			builder.WriteString(" | " + rendered)
		}
		builder.WriteByte('\n')
	}
	return builder.String(), nil
}

// firstDifference returns the first differing line of two summaries.
//
// Takes before (string) which is the first summary.
// Takes after (string) which is the second summary.
//
// Returns string which shows the differing lines.
func firstDifference(before, after string) string {
	left := strings.Split(before, "\n")
	right := strings.Split(after, "\n")
	for index := range max(len(left), len(right)) {
		var leftLine, rightLine string
		if index < len(left) {
			leftLine = left[index]
		}
		if index < len(right) {
			rightLine = right[index]
		}
		if leftLine != rightLine {
			return fmt.Sprintf("statement %d:\n  before: %s\n  after:  %s", index, leftLine, rightLine)
		}
	}
	return ""
}
