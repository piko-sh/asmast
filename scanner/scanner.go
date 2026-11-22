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

package scanner

import (
	"fmt"
	"go/build/constraint"
	"slices"
	"strings"
	"text/scanner"
	"unicode"

	"piko.sh/asmast/diag"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const (
	// CodeScan is the code of every scanner diagnostic.
	CodeScan diag.Code = "ASM100"

	// DefaultMaximumDiagnostics limits warnings before the suppression notice.
	DefaultMaximumDiagnostics = 1024

	// DefaultMaximumTokens limits the combined number of tokens and comments.
	DefaultMaximumTokens = 1 << 20

	// suppressedFormat replaces the first warning past the cap.
	suppressedFormat = "too many scanner warnings; further warnings suppressed after %d; " +
		"raise it with asmast.WithMaximumScanWarnings (scanner.WithMaximumDiagnostics)"

	// truncatedFormat reports a scan stopped by the token cap.
	truncatedFormat = "scan stopped after %d tokens and comments, the scanner's limit; " +
		"raise it with scanner.WithMaximumTokens"
)

// Comment records the text and source span of a comment.
type Comment struct {
	// File is the file holding the comment.
	File *source.File

	// Text is the comment including its // or /* */ markers.
	Text string

	// Span is the comment's byte range.
	Span source.Span

	// Block is true for a /* */ comment.
	Block bool

	// Build is true for a //go:build comment.
	Build bool
}

// Location returns the comment's file and byte range.
//
// Returns source.Location which is the comment's location.
func (c Comment) Location() source.Location {
	return source.Location{File: c.File, Span: c.Span}
}

// Option configures a Scanner.
type Option func(*Scanner)

// Scanner reads tokens from one file.
type Scanner struct {
	// file is the file being scanned.
	file *source.File

	// report receives scanner warnings when non-nil.
	report func(diag.Diagnostic)

	// onLimit receives the first excluded span once when set.
	onLimit func(source.Span)

	// comments collects the comments seen so far.
	comments []Comment

	// scanner is the configured text/scanner.
	scanner scanner.Scanner

	// maximumTokens bounds the tokens and comments read from the file.
	maximumTokens int

	// maximumDiagnostics bounds the warnings reported.
	maximumDiagnostics int

	// read counts the tokens and comments read so far.
	read int

	// diagnosticCount counts reported warnings, including the suppression notice.
	diagnosticCount int

	// limited is true once maximumTokens was reached.
	limited bool

	// commentTokens includes ordinary comments in the token stream.
	commentTokens bool
}

// New creates a scanner over file.
//
// A nil file acts as an empty unnamed file. A nil report discards warnings.
//
// Takes file (*source.File) which is the file to scan.
// Takes report (func(diag.Diagnostic)) which receives scanner warnings.
// Takes options (...Option) which configure limits and comment handling.
//
// Returns *Scanner which is ready to read tokens.
func New(file *source.File, report func(diag.Diagnostic), options ...Option) *Scanner {
	if file == nil {
		file = source.NewFile("", nil)
	}
	result := &Scanner{
		file:               file,
		report:             report,
		onLimit:            nil,
		comments:           nil,
		scanner:            scanner.Scanner{},
		maximumTokens:      DefaultMaximumTokens,
		maximumDiagnostics: DefaultMaximumDiagnostics,
		read:               0,
		diagnosticCount:    0,
		limited:            false,
		commentTokens:      false,
	}
	for _, option := range options {
		if option != nil {
			option(result)
		}
	}
	result.scanner.Init(strings.NewReader(file.Text(source.Span{Start: 0, End: file.Size()})))
	result.scanner.Whitespace = 1<<'\t' | 1<<'\r' | 1<<' '
	result.scanner.Mode = scanner.ScanChars |
		scanner.ScanFloats |
		scanner.ScanIdents |
		scanner.ScanInts |
		scanner.ScanStrings |
		scanner.ScanComments
	result.scanner.Filename = file.Name()
	result.scanner.IsIdentRune = IsIdentRune
	result.scanner.Error = result.scannerError
	return result
}

// Comments copies all comments collected since scanning began or TakeComments last
// cleared the slice.
//
// Returns []Comment which lists the collected comments in source order.
func (s *Scanner) Comments() []Comment {
	return slices.Clone(s.comments)
}

// TakeComments transfers the collected slice to the caller without copying. The scanner
// starts a new slice for subsequent comments.
//
// Returns []Comment which lists the transferred comments in source order.
func (s *Scanner) TakeComments() []Comment {
	comments := s.comments
	s.comments = nil
	return comments
}

// Next reads one token and records intervening comments.
//
// A //go:build line produces a BuildComment token. WithCommentTokens also enables Comment
// tokens for ordinary comments.
//
// At EOF or after truncation, every call returns EOF with an empty span at the end of the
// file.
//
// Returns token.Token which is the next token.
func (s *Scanner) Next() token.Token {
	for !s.limited {
		kind := s.scanner.Scan()
		start := s.scanner.Offset
		if kind == scanner.EOF {
			break
		}
		span := source.Span{Start: start, End: s.scanner.Pos().Offset}
		if s.read >= s.maximumTokens {
			s.limited = true
			if s.onLimit != nil {
				s.onLimit(span)
			}
			break
		}
		s.read++
		if kind == scanner.Comment {
			if commentToken, ok := s.comment(span); ok {
				return commentToken
			}
			continue
		}
		return s.operator(kind, start)
	}
	return s.eofToken()
}

// Limited reports whether the token cap stopped the Scanner before the end of the file.
//
// Returns bool which reports whether the scanner excluded input.
func (s *Scanner) Limited() bool {
	return s.limited
}

// eofToken marks the end of the file with an empty span.
//
// Returns token.Token which is the EOF token.
func (s *Scanner) eofToken() token.Token {
	end := s.file.Size()
	return token.EOFToken(source.Location{File: s.file, Span: source.Span{Start: end, End: end}})
}

// comment records a comment and checks whether Next should return a token.
//
// Takes span (source.Span) which is the comment's byte range.
//
// Returns token.Token which holds the comment token or the zero token.
// Returns bool which is true when Next must return the token.
func (s *Scanner) comment(span source.Span) (token.Token, bool) {
	text := s.file.Text(span)
	build := constraint.IsGoBuild(text)
	s.comments = append(s.comments, Comment{
		File:  s.file,
		Text:  text,
		Span:  span,
		Block: len(text) > 1 && text[1] == '*',
		Build: build,
	})
	if build {
		return s.make(token.BuildComment, text, span), true
	}
	if s.commentTokens {
		return s.make(token.Comment, text, span), true
	}
	return token.Token{File: nil, Expansion: nil, Text: "", Span: source.Span{Start: 0, End: 0}, Kind: 0}, false
}

// operator completes a token, joining the two-character operators <<, >>, -> and @>.
//
// Takes kind (rune) which is the text/scanner token kind.
// Takes start (int) which is the token's start offset.
//
// Returns token.Token which is the completed token.
func (s *Scanner) operator(kind rune, start int) token.Token {
	var joined token.Kind
	switch kind {
	case '-':
		joined = s.join('>', token.ArithmeticShift)
	case '@':
		joined = s.join('>', token.Rotate)
	case '<':
		joined = s.join('<', token.LeftShift)
	case '>':
		joined = s.join('>', token.RightShift)
	}
	end := s.scanner.Pos().Offset
	span := source.Span{Start: start, End: end}
	if joined != 0 {
		return s.make(joined, s.file.Text(span), span)
	}
	return s.make(convertKind(kind), s.file.Text(span), span)
}

// join consumes the next character when it is second and reports the joined kind.
//
// Takes second (rune) which is the character that completes the operator.
// Takes kind (token.Kind) which is the operator's kind.
//
// Returns token.Kind which is kind when the operator was joined, otherwise zero.
func (s *Scanner) join(second rune, kind token.Kind) token.Kind {
	if s.scanner.Peek() != second {
		return 0
	}
	s.scanner.Next()
	return kind
}

// make builds a token from this file.
//
// Takes kind (token.Kind) which classifies the token.
// Takes text (string) which is the token text.
// Takes span (source.Span) which is the token's byte range.
//
// Returns token.Token which is the built token.
func (s *Scanner) make(kind token.Kind, text string, span source.Span) token.Token {
	return token.Token{File: s.file, Expansion: nil, Text: text, Span: span, Kind: kind}
}

// scannerError reports a text/scanner error as a warning.
//
// Takes current (*scanner.Scanner) which is the scanner reporting the problem.
// Takes message (string) which is the complaint.
func (s *Scanner) scannerError(current *scanner.Scanner, message string) {
	if s.report == nil || s.diagnosticCount > s.maximumDiagnostics {
		return
	}
	if s.diagnosticCount == s.maximumDiagnostics {
		message = fmt.Sprintf(suppressedFormat, s.maximumDiagnostics)
	}
	s.diagnosticCount++
	offset := current.Pos().Offset
	if current.IsValid() {
		offset = current.Offset
	}
	s.report(diag.Diagnostic{
		Location: source.Location{File: s.file, Span: source.Span{Start: offset, End: offset}},
		Code:     CodeScan,
		Message:  message,
		Related:  nil,
		Severity: diag.SeverityWarning,
		Stage:    diag.StageScan,
	})
}

// Result is the outcome of scanning a whole file.
type Result struct {
	// Tokens holds every token, ending with EOF.
	Tokens []token.Token

	// Comments holds every comment, including //go:build comments.
	Comments []Comment

	// Diagnostics holds the scanner's warnings, and an error when the token cap cut the scan
	// short.
	Diagnostics diag.List

	// Truncated is true when the token cap stopped the scan before the end of the file.
	Truncated bool
}

// WithMaximumTokens limits the combined number of tokens and comments, including skipped
// comments.
//
// The first item beyond the limit triggers the limit handler and ends the scan.
// Nonpositive limits leave the current setting unchanged.
//
// Takes maximum (int) which is the cap.
//
// Returns Option which applies the cap.
func WithMaximumTokens(maximum int) Option {
	return func(tokenScanner *Scanner) {
		if maximum > 0 {
			tokenScanner.maximumTokens = maximum
		}
	}
}

// WithMaximumDiagnostics limits scanner warnings.
//
// One suppression notice replaces all warnings beyond the limit. Nonpositive limits leave
// the current setting unchanged.
//
// Takes maximum (int) which is the cap.
//
// Returns Option which applies the cap.
func WithMaximumDiagnostics(maximum int) Option {
	return func(tokenScanner *Scanner) {
		if maximum > 0 {
			tokenScanner.maximumDiagnostics = maximum
		}
	}
}

// WithLimitHandler sets the callback for the first token or comment beyond the limit. A
// nil handler disables the callback.
//
// Takes handler (func(source.Span)) which receives the first excluded span.
//
// Returns Option which sets the handler.
func WithLimitHandler(handler func(source.Span)) Option {
	return func(tokenScanner *Scanner) {
		tokenScanner.onLimit = handler
	}
}

// WithCommentTokens makes Next return ordinary comments as Comment tokens while still
// recording them. A //go:build line retains its BuildComment kind.
//
// Returns Option which applies the setting.
func WithCommentTokens() Option {
	return func(tokenScanner *Scanner) {
		tokenScanner.commentTokens = true
	}
}

// IsIdentRune accepts letters, '_', the middle dot (U+00B7) and the division slash
// (U+2215) anywhere in an identifier. Digits may follow the first character.
//
// Takes character (rune) which is the character to test.
// Takes index (int) which is its position in the identifier.
//
// Returns bool which is true when the character is allowed.
func IsIdentRune(character rune, index int) bool {
	if character <= unicode.MaxASCII {
		return (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			character == '_' ||
			(index > 0 && character >= '0' && character <= '9')
	}
	if character == '·' || character == '∕' {
		return true
	}
	return unicode.IsLetter(character) || (index > 0 && unicode.IsDigit(character))
}

// ScanFile scans a file through EOF. If input exceeds the token limit, ScanFile sets
// Truncated and reports an error at the first excluded token or comment.
//
// Takes file (*source.File) which is the file to scan.
// Takes options (...Option) which configure limits and comment handling.
//
// Returns Result which contains the tokens, comments and diagnostics.
func ScanFile(file *source.File, options ...Option) Result {
	var diagnostics diag.List
	report := func(diagnostic diag.Diagnostic) {
		diagnostics = append(diagnostics, diagnostic)
	}
	tokenScanner := New(file, report, options...)
	limitSpan := source.Span{Start: 0, End: 0}
	handler := tokenScanner.onLimit
	tokenScanner.onLimit = func(span source.Span) {
		limitSpan = span
		if handler != nil {
			handler(span)
		}
	}
	var tokens []token.Token
	for {
		next := tokenScanner.Next()
		tokens = append(tokens, next)
		if next.Kind == token.EOF {
			break
		}
	}
	if tokenScanner.limited {
		diagnostics = append(diagnostics, diag.Diagnostic{
			Location: source.Location{File: tokenScanner.file, Span: limitSpan},
			Code:     CodeScan,
			Message:  fmt.Sprintf(truncatedFormat, tokenScanner.maximumTokens),
			Related:  nil,
			Severity: diag.SeverityError,
			Stage:    diag.StageScan,
		})
	}
	return Result{Tokens: tokens, Comments: tokenScanner.TakeComments(), Diagnostics: diagnostics, Truncated: tokenScanner.limited}
}

// convertKind maps a text/scanner kind to a token kind.
//
// Takes kind (rune) which is the text/scanner kind.
//
// Returns token.Kind which is the matching token kind.
func convertKind(kind rune) token.Kind {
	switch kind {
	case scanner.Ident:
		return token.Identifier
	case scanner.Int:
		return token.Integer
	case scanner.Float:
		return token.Float
	case scanner.Char:
		return token.Char
	case scanner.String:
		return token.String
	case scanner.RawString:
		return token.RawString
	case scanner.Comment:
		return token.Comment
	case scanner.EOF:
		return token.EOF
	default:
		return token.Kind(kind)
	}
}
