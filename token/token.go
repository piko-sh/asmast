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

package token

import (
	"strconv"
	"strings"

	"piko.sh/asmast/source"
)

const (
	// goLeftShift matches lex.LSH in Go assembler diagnostics.
	goLeftShift = -1000

	// goRightShift is lex.RSH.
	goRightShift = -1001

	// goArithmeticShift is lex.ARR.
	goArithmeticShift = -1002

	// goRotate is lex.ROT.
	goRotate = -1003

	// goBuildComment is lex.BuildComment.
	goBuildComment = -1005

	// goMacroName is lex.macroName.
	goMacroName = -1006

	// centerDot is the Go assembler's substitute character for '.'.
	centerDot = "·"

	// divisionSlash is the Go assembler's substitute character for '/'.
	divisionSlash = "∕"

	// centerDotLead is the first UTF-8 byte of the middle dot (U+00B7).
	centerDotLead = 0xC2

	// divisionSlashLead is the first UTF-8 byte of the division slash (U+2215).
	divisionSlashLead = 0xE2
)

// Kind identifies a token.
//
// Single characters, including newlines, use their rune values. Named kinds such as
// Identifier use negative numbers.
type Kind int32

const (
	// EOF marks the end of the token stream.
	EOF Kind = -(iota + 1)

	// Identifier is a name made of letters, digits, '_', the middle dot (U+00B7) and the
	// division slash (U+2215), not starting with a digit.
	Identifier

	// Integer is an integer literal in Go syntax.
	Integer

	// Float is a floating-point literal in Go syntax.
	Float

	// Char is a character literal such as 'a'.
	Char

	// String is an interpreted string literal such as "abc".
	String

	// RawString is the raw string literal kind from text/scanner. The Go assembler leaves
	// raw strings disabled so the scanner never produces this kind.
	RawString

	// Comment identifies an ordinary comment when comment tokens are enabled.
	Comment

	// LeftShift is the operator <<.
	LeftShift

	// RightShift is the operator >>.
	RightShift

	// ArithmeticShift is the ARM operator ->, an arithmetic shift right.
	ArithmeticShift

	// Rotate is the ARM operator @>, a rotate right.
	Rotate

	// BuildComment is a //go:build comment.
	BuildComment

	// MacroName marks a function-like macro name passed through without expansion when no
	// argument list follows.
	MacroName
)

const (
	// Newline ends a statement.
	Newline Kind = '\n'
)

var (
	// kindNames describes each named kind, indexed from EOF as namedIndex counts.
	kindNames = [...]string{
		"EOF", "identifier", "integer constant", "float constant", "rune constant", "string constant",
		"raw string constant", "comment", "'<<'", "'>>'", "'->'", "'@>'", "build comment", "macro name",
	}

	// kindGoNames stores the Go assembler diagnostic text for each named kind.
	kindGoNames = [...]string{
		"EOF", "identifier", "integer constant", "float constant", "rune constant", "string constant",
		"raw string constant", "comment", strconv.QuoteRune(goLeftShift), strconv.QuoteRune(goRightShift),
		strconv.QuoteRune(goArithmeticShift), strconv.QuoteRune(goRotate), strconv.QuoteRune(goBuildComment),
		strconv.QuoteRune(goMacroName),
	}
)

// String describes the kind the way the Go assembler does in its messages.
//
// Returns string which is the description, such as "identifier" or "'('".
func (k Kind) String() string {
	if index, named := namedIndex(k); named {
		return kindNames[index]
	}
	return strconv.QuoteRune(rune(k))
}

// GoString formats the kind for Go assembler diagnostics, quoting shift operators and
// other assembler-specific kinds as runes.
//
// Returns string which is the Go assembler's description.
func (k Kind) GoString() string {
	if index, named := namedIndex(k); named {
		return kindGoNames[index]
	}
	return strconv.QuoteRune(rune(k))
}

// IsShift reports whether the kind is one of the ARM register shift operators.
//
// Returns bool which is true for <<, >>, -> and @>.
func (k Kind) IsShift() bool {
	return k == LeftShift || k == RightShift || k == ArithmeticShift || k == Rotate
}

// Token is one lexical token.
type Token struct {
	// File is the file holding the token's spelling.
	File *source.File

	// Expansion is the macro invocation chain that produced the token, nil for a token read
	// directly from a file.
	Expansion *source.Expansion

	// Text is the token's text as the Go assembler sees it. A token copied out of a macro
	// body has the middle dot (U+00B7) and the division slash (U+2215) already replaced by
	// '.' and '/'.
	Text string

	// Span is the byte range of the token's spelling in File.
	Span source.Span

	// Kind classifies the token.
	Kind Kind
}

// Location returns where the token is spelled.
//
// Returns source.Location which is the token's own location.
func (t Token) Location() source.Location {
	return source.Location{File: t.File, Span: t.Span}
}

// Site returns the outermost macro invocation or the spelling location for an unexpanded
// token.
//
// Returns source.Location which is the use site.
func (t Token) Site() source.Location {
	if t.Expansion == nil {
		return t.Location()
	}
	return t.Expansion.Outermost().Site
}

// Value applies Substitute to the token text.
//
// Returns string which is the substituted text.
func (t Token) Value() string {
	return Substitute(t.Text)
}

// String returns the token's text, or "EOF" at the end of the stream.
//
// Returns string which is the text.
func (t Token) String() string {
	if t.Kind == EOF {
		return "EOF"
	}
	return t.Text
}

// Substitute replaces each middle dot (U+00B7) with '.' and each division slash (U+2215)
// with '/'.
//
// Takes text (string) which is the text to rewrite.
//
// Returns string which is the rewritten text.
func Substitute(text string) string {
	hasDot := strings.IndexByte(text, centerDotLead) >= 0 && strings.Contains(text, centerDot)
	hasSlash := strings.IndexByte(text, divisionSlashLead) >= 0 && strings.Contains(text, divisionSlash)
	if !hasDot && !hasSlash {
		return text
	}
	if hasDot && !hasSlash {
		return strings.ReplaceAll(text, centerDot, ".")
	}
	if !hasDot {
		return strings.ReplaceAll(text, divisionSlash, "/")
	}
	var builder strings.Builder
	builder.Grow(len(text))
	for index := 0; index < len(text); {
		switch {
		case strings.HasPrefix(text[index:], centerDot):
			builder.WriteByte('.')
			index += len(centerDot)
		case strings.HasPrefix(text[index:], divisionSlash):
			builder.WriteByte('/')
			index += len(divisionSlash)
		default:
			builder.WriteByte(text[index])
			index++
		}
	}
	return builder.String()
}

// EOFToken returns an end-of-stream token at the given location.
//
// Takes location (source.Location) which is where the stream ended.
//
// Returns Token which has Kind EOF and text "EOF".
func EOFToken(location source.Location) Token {
	return Token{File: location.File, Expansion: nil, Text: "EOF", Span: location.Span, Kind: EOF}
}

// namedIndex returns the position of a named kind in kindNames, counting EOF as 0.
//
// Takes k (Kind) which is the kind.
//
// Returns int which is the position.
// Returns bool which is false for a punctuation kind.
func namedIndex(k Kind) (int, bool) {
	index := int(-k) - 1
	return index, index >= 0 && index < len(kindNames)
}
