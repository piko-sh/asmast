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

package ast

import (
	"reflect"
	"strings"

	"piko.sh/asmast/diag"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/scanner"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

// Range is a half-open range [Start, End) of indices into File.Tokens.
type Range struct {
	// Start is the index of the first token.
	Start int

	// End is the index just past the last token.
	End int
}

// TokenRange returns the range itself, so embedding Range gives a node its range.
//
// Returns Range which is the node's token range.
func (r Range) TokenRange() Range {
	return r
}

// Len counts the tokens in the range.
//
// Returns int which is End minus Start, clamped to zero if negative.
func (r Range) Len() int {
	return max(0, r.End-r.Start)
}

// Node is any syntax tree node.
type Node interface {
	// TokenRange identifies the tokens covered by the node.
	//
	// Returns Range which indexes File.Tokens.
	TokenRange() Range
}

// File is a parsed assembly file.
type File struct {
	// Source is the top-level file.
	Source *source.File

	// Macros maps each macro defined at the end of the file to its definition.
	Macros map[string]*preprocess.Macro

	// GOARCH is the architecture the file was parsed for.
	GOARCH string

	// PackagePath is the import path used to qualify symbols written with a leading middle
	// dot (U+00B7).
	PackagePath string

	// Tokens is the preprocessed token stream the statements index into.
	Tokens []token.Token

	// Statements holds the statements in order.
	Statements []Statement

	// Comments holds every comment of the file and its includes.
	Comments []scanner.Comment

	// Directives holds every preprocessor directive.
	Directives []preprocess.Directive

	// Disabled holds source regions skipped by conditional directives.
	Disabled []source.Location

	// Includes holds the included files in the order they were opened.
	Includes []*source.File

	// Diagnostics holds every diagnostic from scanning, preprocessing and parsing.
	Diagnostics diag.List
}

// TokenRange covers the entire preprocessed file.
//
// Returns Range which spans all tokens or is empty for a nil file.
func (f *File) TokenRange() Range {
	if f == nil {
		return Range{Start: 0, End: 0}
	}
	return Range{Start: 0, End: len(f.Tokens)}
}

// Location finds the source span of a node.
//
// A range with unexpanded endpoints in one file can span macro calls. If an endpoint is
// expanded or the range crosses files, Location uses the first token's use site. For an
// empty or invalid range, Location uses the start token's site if available or the end of
// the source file otherwise.
//
// Takes node (Node) which identifies the token range.
//
// Returns source.Location which is the source span or a zero location for a nil file or
// node.
func (f *File) Location(node Node) source.Location {
	if f == nil || IsNil(node) {
		return source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
	}
	tokenRange := node.TokenRange()
	if tokenRange.Start < 0 || tokenRange.Len() == 0 || tokenRange.End > len(f.Tokens) {
		if tokenRange.Start >= 0 && tokenRange.Start < len(f.Tokens) {
			return f.Tokens[tokenRange.Start].Site()
		}
		end := 0
		if f.Source != nil {
			end = f.Source.Size()
		}
		return source.Location{File: f.Source, Span: source.Span{Start: end, End: end}}
	}
	slice := f.Tokens[tokenRange.Start:tokenRange.End]
	if contiguousTokens(slice) {
		first := slice[0]
		last := slice[len(slice)-1]
		return source.Location{File: first.File, Span: source.Span{Start: first.Span.Start, End: last.Span.End}}
	}
	return slice[0].Site()
}

// Text preserves the original spelling and spacing of a contiguous source span. For
// expanded endpoints or a range crossing files, Text joins token texts with spaces.
//
// Takes node (Node) which identifies the token range.
//
// Returns string which is empty for a nil file or node or an invalid or empty range.
func (f *File) Text(node Node) string {
	if f == nil || IsNil(node) {
		return ""
	}
	tokenRange := node.TokenRange()
	if tokenRange.Start < 0 || tokenRange.Len() == 0 || tokenRange.End > len(f.Tokens) {
		return ""
	}
	slice := f.Tokens[tokenRange.Start:tokenRange.End]
	if contiguousTokens(slice) {
		return f.Location(node).Text()
	}
	texts := make([]string, 0, tokenRange.Len())
	for _, next := range slice {
		texts = append(texts, next.Text)
	}
	return strings.Join(texts, " ")
}

// TokensOf returns a view of the tokens covered by a node. Element updates affect
// File.Tokens, but appending cannot overwrite later tokens.
//
// Takes node (Node) which identifies the token range.
//
// Returns []token.Token which is nil for a nil file or node or an invalid or empty range.
func (f *File) TokensOf(node Node) []token.Token {
	if f == nil || IsNil(node) {
		return nil
	}
	tokenRange := node.TokenRange()
	if tokenRange.Start < 0 || tokenRange.Len() == 0 || tokenRange.End > len(f.Tokens) {
		return nil
	}
	return f.Tokens[tokenRange.Start:tokenRange.End:tokenRange.End]
}

// Statement is a statement node.
type Statement interface {
	Node

	// statementNode seals the interface.
	statementNode()
}

// Operand is an instruction operand node.
type Operand interface {
	Node

	// operandNode seals the interface.
	operandNode()
}

// Expression is a constant expression node.
type Expression interface {
	Node

	// expressionNode seals the interface.
	expressionNode()
}

// IsNil recognises both nil interfaces and typed nil pointers.
//
// Takes node (Node) which is the node to check.
//
// Returns bool which reports whether node is nil or holds a nil pointer.
func IsNil(node Node) bool {
	if node == nil {
		return true
	}
	value := reflect.ValueOf(node)
	return value.Kind() == reflect.Pointer && value.IsNil()
}

// contiguousTokens checks whether a single source span can represent the tokens. Only
// interior tokens may come from macro expansions.
//
// Takes tokens ([]token.Token) which contains the candidate range.
//
// Returns bool which reports whether the range has unexpanded endpoints in the same file
// and no unexpanded tokens from other files.
func contiguousTokens(tokens []token.Token) bool {
	if len(tokens) == 0 {
		return false
	}
	first := tokens[0]
	last := tokens[len(tokens)-1]
	if first.File == nil || first.Expansion != nil || last.Expansion != nil || first.File != last.File || first.Span.Start > last.Span.End {
		return false
	}
	for index := 1; index < len(tokens)-1; index++ {
		current := tokens[index]
		if current.Expansion == nil && current.File != first.File {
			return false
		}
	}
	return true
}
