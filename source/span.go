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

package source

import (
	"fmt"
	"slices"
	"strings"
)

// Span is a half-open byte range [Start, End) within one file.
type Span struct {
	// Start is the offset of the first byte.
	Start int

	// End is the offset just past the last byte.
	End int
}

// Len returns the number of bytes covered.
//
// Returns int which is End minus Start, never negative.
func (s Span) Len() int {
	return max(0, s.End-s.Start)
}

// Contains reports whether other is a non-inverted span lying entirely within s.
//
// Takes other (Span) which is the span to test.
//
// Returns bool which is true when both spans are valid and other is inside s.
func (s Span) Contains(other Span) bool {
	return s.Start <= s.End && other.Start <= other.End && s.Start <= other.Start && other.End <= s.End
}

// Join returns the smallest span covering both s and other.
//
// Takes other (Span) which is the span to merge.
//
// Returns Span which covers both.
func (s Span) Join(other Span) Span {
	return Span{Start: min(s.Start, other.Start), End: max(s.End, other.End)}
}

// String formats the span as start:end.
//
// Returns string which is the formatted span.
func (s Span) String() string {
	return fmt.Sprintf("%d:%d", s.Start, s.End)
}

// Position is a human-facing source position.
type Position struct {
	// Filename is the file name, possibly set by a #line directive.
	Filename string

	// Offset is the byte offset in the physical file.
	Offset int

	// Line is the 1-based line number.
	Line int

	// Column is the 1-based byte column.
	Column int
}

// String formats the position as file:line:column.
//
// Returns string which is the formatted position.
func (p Position) String() string {
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

// Location is a span within a particular file.
type Location struct {
	// File identifies the source file or is nil for an unknown location.
	File *File

	// Span is the byte range within File.
	Span Span
}

// Known reports whether the location points into a file.
//
// Returns bool which is true when File is set.
func (l Location) Known() bool {
	return l.File != nil
}

// Start returns the physical position of the first byte.
//
// Returns Position which is the start position, zero for an unknown location.
func (l Location) Start() Position {
	if l.File == nil {
		return Position{Filename: "", Offset: 0, Line: 0, Column: 0}
	}
	return l.File.Position(l.Span.Start)
}

// End returns the physical position just past the last byte.
//
// Returns Position which is the end position, zero for an unknown location.
func (l Location) End() Position {
	if l.File == nil {
		return Position{Filename: "", Offset: 0, Line: 0, Column: 0}
	}
	return l.File.Position(l.Span.End)
}

// Logical applies #line directives to the start of the span.
//
// Returns Position which is the logical start or a zero position for an unknown location.
func (l Location) Logical() Position {
	if l.File == nil {
		return Position{Filename: "", Offset: 0, Line: 0, Column: 0}
	}
	return l.File.LogicalPosition(l.Span.Start)
}

// Text returns the source text the location covers.
//
// Returns string which is the covered text, empty for an unknown location.
func (l Location) Text() string {
	if l.File == nil {
		return ""
	}
	return l.File.Text(l.Span)
}

// String formats the physical start position as file:line:column.
//
// Returns string which is the formatted position or "<unknown>" for an unknown location.
func (l Location) String() string {
	if l.File == nil {
		return "<unknown>"
	}
	return l.Start().String()
}

// Expansion is one macro invocation in the chain that produced a token. Expansions form a
// linked list from the innermost invocation outwards.
type Expansion struct {
	// Parent is the expansion that produced the invocation, nil at the outermost level.
	Parent *Expansion

	// Macro is the name of the invoked macro.
	Macro string

	// Site is the location of the macro name at the invocation.
	Site Location

	// Definition is the location of the macro name in its #define.
	Definition Location

	// ReportedLine overrides the reported line when checking for macro arguments consumes a
	// newline. Zero leaves the line unchanged.
	ReportedLine int
}

// GoLine finds the line the Go assembler reports for expanded tokens.
//
// The innermost nonzero ReportedLine overrides the physical line of the outermost
// invocation.
//
// Returns int which is the reported line or zero for a nil receiver.
func (e *Expansion) GoLine() int {
	if e == nil {
		return 0
	}
	for current := e; current != nil; current = current.Parent {
		if current.ReportedLine != 0 {
			return current.ReportedLine
		}
	}
	return e.Outermost().Site.Start().Line
}

// Outermost returns the outermost invocation in the chain, or nil for a nil receiver.
//
// Returns *Expansion which is the root of the chain.
func (e *Expansion) Outermost() *Expansion {
	if e == nil {
		return nil
	}
	current := e
	for current.Parent != nil {
		current = current.Parent
	}
	return current
}

// Depth returns the number of invocations in the chain.
//
// Returns int which is the chain length.
func (e *Expansion) Depth() int {
	depth := 0
	for current := e; current != nil; current = current.Parent {
		depth++
	}
	return depth
}

// String lists the invoked macros from the outermost inwards.
//
// Returns string which is the chain, such as "A -> B".
func (e *Expansion) String() string {
	names := make([]string, 0, e.Depth())
	for current := e; current != nil; current = current.Parent {
		names = append(names, current.Macro)
	}
	slices.Reverse(names)
	return strings.Join(names, " -> ")
}
