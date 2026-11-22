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

package scanner_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/conformance"
	"piko.sh/asmast/scanner"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

func scan(text string) scanner.Result {
	return scanner.ScanFile(source.NewFile("x.s", []byte(text)))
}

func TestTokens(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		input string
		kinds []token.Kind
		texts []string
	}{
		{name: "middle dot identifier", input: "runtime·memmove", kinds: []token.Kind{token.Identifier}, texts: []string{"runtime·memmove"}},
		{name: "division slash identifier", input: "debug∕x", kinds: []token.Kind{token.Identifier}, texts: []string{"debug∕x"}},
		{name: "arrangement splits on dot", input: "V1.S4", kinds: []token.Kind{token.Identifier, '.', token.Identifier}, texts: []string{"V1", ".", "S4"}},
		{name: "shift operators", input: "<< >> -> @>", kinds: []token.Kind{token.LeftShift, token.RightShift, token.ArithmeticShift, token.Rotate}, texts: []string{"<<", ">>", "->", "@>"}},
		{name: "numbers", input: "0x1F 1_000 1.5 0b101", kinds: []token.Kind{token.Integer, token.Integer, token.Float, token.Integer}, texts: []string{"0x1F", "1_000", "1.5", "0b101"}},
		{name: "newline is a token", input: "a\nb", kinds: []token.Kind{token.Identifier, token.Newline, token.Identifier}, texts: []string{"a", "\n", "b"}},
		{name: "multi-line comment joins lines", input: "a /*\n*/ b", kinds: []token.Kind{token.Identifier, token.Identifier}, texts: []string{"a", "b"}},
		{name: "build comment", input: "//go:build linux\n", kinds: []token.Kind{token.BuildComment, token.Newline}, texts: []string{"//go:build linux", "\n"}},
		{name: "raw strings are off", input: "`x`", kinds: []token.Kind{'`', token.Identifier, '`'}, texts: []string{"`", "x", "`"}},
		{name: "dollar is punctuation", input: "$1", kinds: []token.Kind{'$', token.Integer}, texts: []string{"$", "1"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			result := scan(testCase.input)
			var kinds []token.Kind
			var texts []string
			for _, current := range result.Tokens {
				if current.Kind == token.EOF {
					break
				}
				kinds = append(kinds, current.Kind)
				texts = append(texts, current.Text)
			}
			assert.Equal(t, testCase.kinds, kinds)
			assert.Equal(t, testCase.texts, texts)
		})
	}
}

func TestSpansAndComments(t *testing.T) {
	t.Parallel()

	result := scan("MOVQ AX, BX // copy\n")
	require.Len(t, result.Comments, 1)
	assert.Equal(t, "// copy", result.Comments[0].Text)
	assert.False(t, result.Comments[0].Block)
	assert.Equal(t, source.Span{Start: 5, End: 7}, result.Tokens[1].Span)
	require.NoError(t, conformance.Lossless(source.NewFile("x.s", []byte("\uFEFFMOVQ\tAX, BX /* c */ // d\r\n"))))
}

func TestScannerComplaintsAreWarnings(t *testing.T) {
	t.Parallel()

	result := scan("MOVQ $\"abc\n")
	require.NotEmpty(t, result.Diagnostics)
	assert.False(t, result.Diagnostics.HasErrors(), "the Go assembler prints scanner complaints but does not fail")
}

func TestIsIdentRune(t *testing.T) {
	t.Parallel()

	assert.True(t, scanner.IsIdentRune('·', 0))
	assert.True(t, scanner.IsIdentRune('∕', 3))
	assert.False(t, scanner.IsIdentRune('7', 0))
	assert.True(t, scanner.IsIdentRune('7', 1))
	assert.False(t, scanner.IsIdentRune('.', 1))
	assert.False(t, scanner.IsIdentRune('$', 1))
}

func TestTokenCapStopsWithAnEndOfFileAtTheEnd(t *testing.T) {
	t.Parallel()

	file := source.NewFile("x.s", []byte("A /* one */ B C D\n"))
	var limitSpan source.Span
	calls := 0
	tokenScanner := scanner.New(file, nil, scanner.WithMaximumTokens(3), scanner.WithLimitHandler(func(span source.Span) {
		calls++
		limitSpan = span
	}))
	var texts []string
	for {
		next := tokenScanner.Next()
		if next.Kind == token.EOF {
			assert.Equal(t, source.Span{Start: file.Size(), End: file.Size()}, next.Span, "EOF is an empty span at the end of the file")
			break
		}
		texts = append(texts, next.Text)
	}
	assert.Equal(t, []string{"A", "B"}, texts, "the comment counts against the cap")
	assert.True(t, tokenScanner.Limited())
	assert.Equal(t, 1, calls)
	assert.Equal(t, "C", file.Text(limitSpan))
	assert.Equal(t, token.EOF, tokenScanner.Next().Kind, "EOF repeats after the cap")
	assert.Equal(t, 1, calls, "the handler runs once")
}

func TestScanFileReportsTruncation(t *testing.T) {
	t.Parallel()

	result := scanner.ScanFile(source.NewFile("x.s", []byte("A B C D E\n")), scanner.WithMaximumTokens(2), scanner.WithLimitHandler(nil))
	assert.True(t, result.Truncated)
	assert.Len(t, result.Tokens, 3, "two tokens and EOF")
	require.True(t, result.Diagnostics.HasErrors())
	assert.Equal(t, "scan stopped after 2 tokens and comments, the scanner's limit; raise it with scanner.WithMaximumTokens", result.Diagnostics.Errors()[0].Message)

	whole := scan("A B C D E\n")
	assert.False(t, whole.Truncated)
	assert.False(t, whole.Diagnostics.HasErrors())
}

func TestWarningsPastTheCapAreSuppressedWithOneNotice(t *testing.T) {
	t.Parallel()

	result := scanner.ScanFile(source.NewFile("x.s", []byte("\x00\x00\x00\x00\x00\n")), scanner.WithMaximumDiagnostics(2))
	require.Len(t, result.Diagnostics, 3)
	assert.Equal(t, "too many scanner warnings; further warnings suppressed after 2; "+
		"raise it with asmast.WithMaximumScanWarnings (scanner.WithMaximumDiagnostics)", result.Diagnostics[2].Message)
}

func TestNonPositiveOptionsKeepTheDefaults(t *testing.T) {
	t.Parallel()

	result := scanner.ScanFile(source.NewFile("x.s", []byte("A B\n")), scanner.WithMaximumTokens(0), scanner.WithMaximumDiagnostics(-1), nil)
	assert.False(t, result.Truncated)
	assert.Len(t, result.Tokens, 4)
}

func TestNilFileScansAsEmpty(t *testing.T) {
	t.Parallel()

	tokenScanner := scanner.New(nil, nil)
	assert.Equal(t, token.EOF, tokenScanner.Next().Kind)
	assert.Empty(t, tokenScanner.Comments())
}

func TestCommentTokensAreReturnedAndStillRecorded(t *testing.T) {
	t.Parallel()

	tokenScanner := scanner.New(source.NewFile("x.s", []byte("A /* one */ B // two\n//go:build linux\n")), nil, scanner.WithCommentTokens())
	var kinds []token.Kind
	var texts []string
	for next := tokenScanner.Next(); next.Kind != token.EOF; next = tokenScanner.Next() {
		kinds = append(kinds, next.Kind)
		texts = append(texts, next.Text)
	}
	assert.Equal(t, []token.Kind{token.Identifier, token.Comment, token.Identifier, token.Comment, token.Newline, token.BuildComment, token.Newline}, kinds)
	assert.Equal(t, []string{"A", "/* one */", "B", "// two", "\n", "//go:build linux", "\n"}, texts)
	assert.Len(t, tokenScanner.Comments(), 3)
}

func TestTakeCommentsHandsOverAndForgets(t *testing.T) {
	t.Parallel()

	tokenScanner := scanner.New(source.NewFile("x.s", []byte("/* one */ A // two\n")), nil)
	assert.Equal(t, "A", tokenScanner.Next().Text)
	taken := tokenScanner.TakeComments()
	require.Len(t, taken, 1)
	assert.Equal(t, "/* one */", taken[0].Text)
	assert.Empty(t, tokenScanner.Comments(), "taken comments are forgotten")
	assert.Equal(t, token.Newline, tokenScanner.Next().Kind)
	later := tokenScanner.TakeComments()
	require.Len(t, later, 1)
	assert.Equal(t, "// two", later[0].Text)
	assert.Equal(t, "/* one */", taken[0].Text, "the handed-over slice is not reused")
}

func FuzzScanner(f *testing.F) {
	for _, seed := range []string{"", "\uFEFF", "MOVQ AX, BX\n", "/* unterminated", "\"unterminated", "'x", "a·b∕c << >> -> @>", "\x00\xff"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		file := source.NewFile("fuzz.s", data)
		result := scanner.ScanFile(file)
		require.Equal(t, token.EOF, result.Tokens[len(result.Tokens)-1].Kind, "token stream does not end with EOF")
		require.NoError(t, conformance.Lossless(file))
	})
}
