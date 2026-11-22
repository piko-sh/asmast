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
	"math"
	"slices"
	"strings"
	"sync"
)

// File stores an immutable copy of the source and maps byte offsets to positions.
//
// Each inclusion has its own File, inclusion site and #line directives. File methods are
// safe for concurrent use. Do not copy a File after first use.
type File struct {
	// includedAt records the include site or a zero location for a top-level file.
	includedAt Location

	// name is the file name as given by the caller or the #include directive.
	name string

	// text holds an immutable copy of the source.
	text string

	// lines lists physical line starts in bytes, beginning at offset zero.
	lines []int

	// directives holds the #line directives in offset order.
	directives []lineDirective

	// mu guards directives against concurrent AddLineDirective and LogicalPosition calls.
	mu sync.RWMutex
}

// NewFile returns a File holding an immutable copy of content under the given name.
//
// Takes name (string) which is the file name reported in positions.
// Takes content ([]byte) which is the file's bytes.
//
// Returns *File which is ready for position lookups.
func NewFile(name string, content []byte) *File {
	text := string(content)
	lines := make([]int, 1, 1+strings.Count(text, "\n"))
	for offset := 0; ; {
		newline := strings.IndexByte(text[offset:], '\n')
		if newline < 0 {
			break
		}
		offset += newline + 1
		lines = append(lines, offset)
	}
	return &File{
		includedAt: Location{File: nil, Span: Span{Start: 0, End: 0}},
		name:       name,
		text:       text,
		lines:      lines,
		directives: nil,
		mu:         sync.RWMutex{},
	}
}

// NewIncludedFile copies a header and records its inclusion site.
//
// Takes name (string) which names the header.
// Takes content ([]byte) which contains the header's bytes.
// Takes site (Location) which locates the #include directive.
//
// Returns *File which represents this inclusion.
func NewIncludedFile(name string, content []byte, site Location) *File {
	file := NewFile(name, content)
	file.includedAt = site
	return file
}

// Name returns the file name.
//
// Returns string which is the name given when the File was made.
func (f *File) Name() string {
	return f.name
}

// Content copies the source bytes.
//
// Returns []byte which holds an independent copy or is nil for an empty file.
func (f *File) Content() []byte {
	if len(f.text) == 0 {
		return nil
	}
	return []byte(f.text)
}

// Size returns the length of the file in bytes.
//
// Returns int which is the number of bytes.
func (f *File) Size() int {
	return len(f.text)
}

// LineCount returns the number of lines, counting a final line without a newline. An
// empty file has zero lines.
//
// Returns int which is the number of lines.
func (f *File) LineCount() int {
	if len(f.text) == 0 {
		return 0
	}
	if f.text[len(f.text)-1] == '\n' {
		return len(f.lines) - 1
	}
	return len(f.lines)
}

// IncludedAt returns the #include site of a header, or a zero Location for a file that
// was not included.
//
// Returns Location which is the inclusion site.
func (f *File) IncludedAt() Location {
	return f.includedAt
}

// Text returns the source text covered by span, clamped to the file.
//
// Takes span (Span) which is the byte range to read.
//
// Returns string which is the covered text.
func (f *File) Text(span Span) string {
	start := clamp(span.Start, 0, len(f.text))
	end := clamp(span.End, start, len(f.text))
	return f.text[start:end]
}

// LineStart finds the byte offset of a physical line.
//
// Takes line (int) which is the 1-based line number.
//
// Returns int which is the start offset, zero for lines below one or the file size for
// lines past the end.
func (f *File) LineStart(line int) int {
	if line < 1 || len(f.lines) == 0 {
		return 0
	}
	if line > len(f.lines) {
		return len(f.text)
	}
	return f.lines[line-1]
}

// Position clamps the offset to the file and ignores #line directives.
//
// Takes offset (int) which is the byte offset to locate.
//
// Returns Position which carries the physical file name, line and byte column.
func (f *File) Position(offset int) Position {
	offset = clamp(offset, 0, len(f.text))
	if len(f.lines) == 0 {
		return Position{Filename: f.name, Offset: offset, Line: 1, Column: offset + 1}
	}
	lineIndex, exact := slices.BinarySearch(f.lines, offset)
	if !exact {
		lineIndex--
	}
	return Position{
		Filename: f.name,
		Offset:   offset,
		Line:     lineIndex + 1,
		Column:   offset - f.lines[lineIndex] + 1,
	}
}

// LogicalPosition applies the last #line directive at or before the clamped offset. The
// logical line number saturates on integer overflow.
//
// Takes offset (int) which is the byte offset to locate.
//
// Returns Position which retains the physical byte offset and column.
//
// Concurrency: LogicalPosition is safe to call concurrently with AddLineDirective.
func (f *File) LogicalPosition(offset int) Position {
	position := f.Position(offset)
	f.mu.RLock()
	index := f.directiveAfter(position.Offset) - 1
	if index < 0 {
		f.mu.RUnlock()
		return position
	}
	directive := f.directives[index]
	f.mu.RUnlock()
	position.Filename = directive.name
	position.Line = addLineDelta(directive.line, position.Line-directive.physicalLine)
	return position
}

// AddLineDirective sets the logical file name and line from the given offset onwards. At
// equal offsets the last directive added wins.
//
// Takes offset (int) which marks the first affected byte and is clamped to the file.
// Takes name (string) which is the reported file name.
// Takes line (int) which is the logical number of the first affected line.
//
// Concurrency: AddLineDirective is safe to call concurrently with LogicalPosition.
func (f *File) AddLineDirective(offset int, name string, line int) {
	offset = clamp(offset, 0, len(f.text))
	directive := lineDirective{
		name:         name,
		offset:       offset,
		physicalLine: f.Position(offset).Line,
		line:         line,
	}
	f.mu.Lock()
	f.directives = slices.Insert(f.directives, f.directiveAfter(offset), directive)
	f.mu.Unlock()
}

// String returns the file name.
//
// Returns string which is the name or "<nil file>" for a nil receiver.
func (f *File) String() string {
	if f == nil {
		return "<nil file>"
	}
	return f.name
}

// GoString describes the file for debugging.
//
// Returns string which names the file and its size.
func (f *File) GoString() string {
	if f == nil {
		return "source.File(<nil>)"
	}
	return fmt.Sprintf("source.File(%q, %d bytes)", f.name, len(f.text))
}

// directiveAfter finds the first #line directive after an offset.
//
// The caller must hold mu for reading or writing.
//
// Takes offset (int) which is the byte offset.
//
// Returns int which is the index or the number of directives when none follows.
func (f *File) directiveAfter(offset int) int {
	index, _ := slices.BinarySearchFunc(f.directives, offset, func(directive lineDirective, target int) int {
		if directive.offset <= target {
			return -1
		}
		return 1
	})
	return index
}

// lineDirective maps a physical offset to the file name and line set by #line.
type lineDirective struct {
	// name is the file name the directive sets.
	name string

	// offset is the byte offset of the first line the directive applies to.
	offset int

	// physicalLine is the physical line number at offset.
	physicalLine int

	// line is the logical line number reported for the line at offset.
	line int
}

// addLineDelta adds delta to base while saturating on int overflow.
//
// Takes base (int) which is the #line directive's logical line number.
// Takes delta (int) which is the physical line offset from the directive.
//
// Returns int which is the logical line number without wraparound.
func addLineDelta(base, delta int) int {
	if delta > 0 && base > math.MaxInt-delta {
		return math.MaxInt
	}
	if delta < 0 && base < math.MinInt-delta {
		return math.MinInt
	}
	return base + delta
}

// clamp limits value to the range [low, high].
//
// Takes value (int) which is the value to limit.
// Takes low (int) which is the smallest allowed value.
// Takes high (int) which is the largest allowed value.
//
// Returns int which is value limited to the range.
func clamp(value, low, high int) int {
	return max(low, min(value, high))
}
