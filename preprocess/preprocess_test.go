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

package preprocess_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/diag"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

type checkLimitedContext struct {
	remaining atomic.Int64
}

func (*checkLimitedContext) Deadline() (time.Time, bool) { return time.Time{}, false }

func (*checkLimitedContext) Done() <-chan struct{} { return nil }

func (*checkLimitedContext) Value(any) any { return nil }

func (c *checkLimitedContext) Err() error {
	if c.remaining.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

type cancellingOpener struct {
	cancel context.CancelCauseFunc
	cause  error
}

func (o cancellingOpener) OpenInclude(context.Context, string, int64) ([]byte, error) {
	o.cancel(o.cause)
	return []byte{}, nil
}

type limitRecordingOpener struct {
	limits  *[]int64
	content []byte
}

func (o limitRecordingOpener) OpenInclude(ctx context.Context, _ string, limit int64) ([]byte, error) {
	*o.limits = append(*o.limits, limit)
	return preprocess.MapOpener{"x.h": o.content}.OpenInclude(ctx, "x.h", limit)
}

func lines(parts ...string) string {
	return strings.Join(parts, "\n") + "\n"
}

func drain(result preprocess.Result) string {
	var builder strings.Builder
	for _, next := range result.Tokens {
		if next.Kind == token.EOF {
			break
		}
		if next.Kind == '#' {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte('.')
		}
		builder.WriteString(next.Text)
	}
	return builder.String()
}

func run(t *testing.T, input string, options preprocess.Options) preprocess.Result {
	t.Helper()
	if options.Opener == nil {
		options.Opener = preprocess.MapOpener{}
	}
	result, err := preprocess.Run(t.Context(), source.NewFile("test.s", []byte(input)), options)
	require.NoError(t, err)
	return result
}

func TestGoLexTable(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name   string
		input  string
		output string
	}{
		{name: "empty", input: "", output: ""},
		{name: "simple", input: "1 (a)", output: "1.(.a.)"},
		{name: "simple define", input: lines("#define A 1234", "A"), output: "1234.\n"},
		{name: "define without value", input: "#define A", output: ""},
		{name: "macro without arguments", input: "#define A() 1234\n" + "A()\n", output: "1234.\n"},
		{name: "macro with just parens as body", input: "#define A () \n" + "A\n", output: "(.).\n"},
		{name: "macro with parens but no arguments", input: "#define A (x) \n" + "A\n", output: "(.x.).\n"},
		{name: "macro with arguments", input: "#define A(x, y, z) x+z+y\n" + "A(1, 2, 3)\n", output: "1.+.3.+.2.\n"},
		{name: "argumented macro invoked without arguments", input: lines("#define X() foo ", "X()", "X"), output: "foo.\n.X.\n"},
		{name: "multiline macro without arguments", input: lines("#define A 1\\", "\t2\\", "\t3", "before", "A", "after"), output: "before.\n.1.\n.2.\n.3.\n.after.\n"},
		{name: "multiline macro with arguments", input: lines("#define A(a, b, c) a\\", "\tb\\", "\tc", "before", "A(1, 2, 3)", "after"), output: "before.\n.1.\n.2.\n.3.\n.after.\n"},
		{
			name:   "LOAD macro",
			input:  lines("#define LOAD(off, reg) \\", "\tMOVBLZX	(off*4)(R12),	reg \\", "\tADDB	reg,		DX", "", "LOAD(8, AX)"),
			output: "\n.\n.MOVBLZX.(.8.*.4.).(.R12.).,.AX.\n.ADDB.AX.,.DX.\n",
		},
		{
			name: "nested multiline macro",
			input: lines(
				"#define KEYROUND(xmm, load, off, r1, r2, index) \\",
				"\tMOVBLZX	(BP)(DX*4),	R8 \\",
				"\tload((off+1), r2) \\",
				"\tMOVB	R8,		(off*4)(R12) \\",
				"\tPINSRW	$index, (BP)(R8*4), xmm",
				"#define LOAD(off, reg) \\",
				"\tMOVBLZX	(off*4)(R12),	reg \\",
				"\tADDB	reg,		DX",
				"KEYROUND(X0, LOAD, 8, AX, BX, 0)",
			),
			output: "\n.MOVBLZX.(.BP.).(.DX.*.4.).,.R8.\n.\n.MOVBLZX.(.(.8.+.1.).*.4.).(.R12.).,.BX.\n.ADDB.BX.,.DX.\n.MOVB.R8.,.(.8.*.4.).(.R12.).\n.PINSRW.$.0.,.(.BP.).(.R8.*.4.).,.X0.\n",
		},
		{name: "taken #ifdef", input: lines("#define A", "#ifdef A", "#define B 1234", "#endif", "B"), output: "1234.\n"},
		{name: "not taken #ifdef", input: lines("#ifdef A", "#define B 1234", "#endif", "B"), output: "B.\n"},
		{name: "taken #ifdef with else", input: lines("#define A", "#ifdef A", "#define B 1234", "#else", "#define B 5678", "#endif", "B"), output: "1234.\n"},
		{name: "not taken #ifdef with else", input: lines("#ifdef A", "#define B 1234", "#else", "#define B 5678", "#endif", "B"), output: "5678.\n"},
		{name: "nested taken/taken #ifdef", input: lines("#define A", "#define B", "#ifdef A", "#ifdef B", "#define C 1234", "#else", "#define C 5678", "#endif", "#endif", "C"), output: "1234.\n"},
		{name: "nested taken/not-taken #ifdef", input: lines("#define A", "#ifdef A", "#ifdef B", "#define C 1234", "#else", "#define C 5678", "#endif", "#endif", "C"), output: "5678.\n"},
		{name: "nested not-taken/would-be-taken #ifdef", input: lines("#define B", "#ifdef A", "#ifdef B", "#define C 1234", "#else", "#define C 5678", "#endif", "#endif", "C"), output: "C.\n"},
		{name: "nested not-taken/not-taken #ifdef", input: lines("#ifdef A", "#ifdef B", "#define C 1234", "#else", "#define C 5678", "#endif", "#endif", "C"), output: "C.\n"},
		{name: "nested #define", input: lines("#define A #define B THIS", "A", "B"), output: "THIS.\n"},
		{name: "nested #define with args", input: lines("#define A #define B(x) x", "A", "B(THIS)"), output: "THIS.\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			result := run(t, testCase.input, preprocess.Options{})
			require.False(t, result.Fatal, result.Diagnostics.String())
			assert.Equal(t, testCase.output, drain(result))
		})
	}
}

func TestFatalErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		input   string
		message string
		line    int
	}{
		{name: "hash not first", input: "3 #define foo bar\n", message: "'#' must be first item on line", line: 1},
		{name: "unclosed ifdef", input: "#ifdef foo\nhello", message: "unclosed #ifdef or #ifndef", line: 2},
		{name: "unclosed ifndef", input: "#ifndef foo\nhello", message: "unclosed #ifdef or #ifndef", line: 2},
		{name: "unclosed else", input: "#ifdef foo\nhello\n#else\nbye", message: "unclosed #ifdef or #ifndef", line: 4},
		{name: "recursive", input: "#define A() A()\nA()", message: "recursive macro invocation", line: 2},
		{name: "redefinition", input: "#define A a\n#define A a\n", message: "redefinition of macro: A", line: 2},
		{name: "missing newline", input: "#define A a", message: "missing newline in definition for macro: A", line: 1},
		{name: "bad escape", input: "#define A a \\ b\n", message: `can only escape \ or \n in definition for macro: A`, line: 1},
		{name: "unknown directive", input: "#pragma once\n", message: "unexpected token after '#': pragma", line: 1},
		{name: "not identifier", input: "#1\n", message: "expected identifier after '#' ; got \"1\"", line: 1},
		{name: "undef unknown", input: "#undef X\n", message: "#undef for undefined macro: X", line: 1},
		{name: "unmatched else", input: "#else\n", message: "unmatched #else", line: 1},
		{name: "unmatched endif", input: "#endif\n", message: "unmatched #endif", line: 1},
		{name: "wrong arg count", input: "#define A(x) x\nA(1, 2)\n", message: "wrong arg count for macro A", line: 2},
		{name: "unterminated args", input: "#define A(x) x\nA(1\n", message: "unterminated arg list invoking macro: A", line: 2},
		{name: "duplicate parameter", input: "#define A(x, x) x\n", message: "duplicate argument x in definition for macro: A", line: 1},
		{name: "include needs string", input: "#include foo\n", message: "expected string after #include ; got \"foo\"", line: 1},
		{name: "missing include", input: "#include \"nothere.h\"\n", message: "#include:", line: 1},
		{name: "ifdef trailing", input: "#ifdef A B\n#endif\n", message: "expected newline after #if[n]def ; got \"B\"", line: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			result := run(t, testCase.input, preprocess.Options{})
			require.True(t, result.Fatal)
			errorsOnly := result.Diagnostics.Errors()
			require.Len(t, errorsOnly, 1)
			assert.Contains(t, errorsOnly[0].Message, testCase.message)
			assert.Equal(t, diag.StagePreprocess, errorsOnly[0].Stage)
			assert.Equal(t, testCase.line, errorsOnly[0].Location.Logical().Line)
			assert.Equal(t, token.EOF, result.Tokens[len(result.Tokens)-1].Kind)
		})
	}
}

func TestDefinesFlag(t *testing.T) {
	t.Parallel()

	result := run(t, lines("#ifdef GOARCH_amd64", "yes", "#endif", "V"), preprocess.Options{Defines: []string{"GOARCH_amd64", "V=4+5"}})
	require.False(t, result.Fatal)
	assert.Equal(t, "yes.\n.4.+.5.\n", drain(result))
}

func TestIncludeAndProvenance(t *testing.T) {
	t.Parallel()

	opener := preprocess.MapOpener{"inc/textflag.h": []byte("#define NOSPLIT 4\n#define TWICE(x) x+x\n")}
	result := run(t, lines(`#include "textflag.h"`, "TEXT a(SB), NOSPLIT, $0", "MOVQ $TWICE(1), AX"), preprocess.Options{Opener: opener, IncludeDirectories: []string{"inc"}})
	require.False(t, result.Fatal, result.Diagnostics.String())
	require.Len(t, result.Includes, 1)
	assert.Equal(t, "textflag.h", result.Includes[0].Name())
	assert.Equal(t, 1, result.Includes[0].IncludedAt().Start().Line)
	assert.Equal(t, "TEXT.a.(.SB.).,.4.,.$.0.\n.MOVQ.$.1.+.1.,.AX.\n", drain(result))

	var four token.Token
	for _, next := range result.Tokens {
		if next.Text == "4" {
			four = next
		}
	}
	require.NotNil(t, four.Expansion)
	assert.Equal(t, "NOSPLIT", four.Expansion.Macro)
	assert.Equal(t, "textflag.h", four.File.Name())
	assert.Equal(t, 2, four.Site().Start().Line)
	assert.Equal(t, "test.s", four.Site().File.Name())
	require.Len(t, result.Directives, 3)
	assert.Equal(t, preprocess.DirectiveInclude, result.Directives[0].Kind)
	assert.Equal(t, "textflag.h", result.Directives[0].Name)
}

func TestDisabledRegionsAndDirectives(t *testing.T) {
	t.Parallel()

	result := run(t, lines("#ifdef NOPE", "MOVQ AX, BX", "ADDQ $1, AX", "#endif", "RET"), preprocess.Options{})
	require.False(t, result.Fatal)
	assert.Equal(t, "RET.\n", drain(result))
	require.NotEmpty(t, result.Disabled)
	assert.Contains(t, result.Disabled[0].Text(), "MOVQ AX, BX")
}

func TestMacroExpandedInDisabledRegion(t *testing.T) {
	t.Parallel()

	result := run(t, lines("#define A(x) x", "#ifdef NOPE", "A(", "#endif"), preprocess.Options{})
	require.True(t, result.Fatal, "the Go assembler expands macros even when disabled")
	assert.Contains(t, result.Diagnostics.Errors()[0].Message, "unterminated arg list invoking macro: A")
}

func TestLineDirective(t *testing.T) {
	t.Parallel()

	result := run(t, lines("A", "#line 100 \"other.s\"", "B"), preprocess.Options{})
	require.False(t, result.Fatal)
	var renamed token.Token
	for _, next := range result.Tokens {
		if next.Text == "B" {
			renamed = next
		}
	}
	position := renamed.Site().Logical()
	assert.Equal(t, "other.s", position.Filename)
	assert.Equal(t, 100, position.Line)
}

func TestFunctionLikeMacroWithoutArguments(t *testing.T) {
	t.Parallel()

	result := run(t, lines("#define F(x) x", "a F + b"), preprocess.Options{})
	require.False(t, result.Fatal)
	kinds := make([]token.Kind, 0, len(result.Tokens))
	for _, next := range result.Tokens {
		kinds = append(kinds, next.Kind)
	}
	assert.Contains(t, kinds, token.MacroName)
}

func TestWorkLimitInDisabledRegion(t *testing.T) {
	t.Parallel()

	var builder strings.Builder
	for level := range 30 {
		builder.WriteString("#define M" + strconv.Itoa(level) + " M" + strconv.Itoa(level+1) + " M" + strconv.Itoa(level+1) + "\n")
	}
	builder.WriteString("#ifdef NOPE\nM0\n#endif\n")
	result := run(t, builder.String(), preprocess.Options{MaximumTokenReads: 16000})
	require.True(t, result.Fatal, "the Go assembler's expansion limit or the token read limit stops the run")
	message := result.Diagnostics.Errors()[0].Message
	assert.True(t, message == "recursive macro invocation" || strings.HasPrefix(message, "token read limit of 16000 exceeded"), message)
}

func TestHardeningBounds(t *testing.T) {
	t.Parallel()

	t.Run("quadratic macro expansion stopped by token limit", func(t *testing.T) {
		t.Parallel()
		body := strings.Repeat("x ", 200)
		argument := strings.Repeat("1 ", 200)
		sourceText := "#define F(x) " + body + "\nF(" + argument + ")\n"
		result := run(t, sourceText, preprocess.Options{MaximumTokenReads: 1600})
		assert.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.String(), "token read limit of 1600 exceeded by macro expansion, comments or skipped code; raise it with asmast.WithMaximumTokenReads")
	})

	t.Run("comment amplification stopped by token limit", func(t *testing.T) {
		t.Parallel()
		result := run(t, strings.Repeat("/**/", 2000)+"\n", preprocess.Options{MaximumTokenReads: 160})
		assert.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.String(), "token read limit of 160 exceeded")
	})

	t.Run("cumulative include bytes capped", func(t *testing.T) {
		t.Parallel()
		opener := preprocess.MapOpener{"pad.h": []byte(strings.Repeat(" ", 60) + "\n")}
		sourceText := strings.Repeat("#include \"pad.h\"\n", 10)
		result := run(t, sourceText, preprocess.Options{Opener: opener, MaximumTotalIncludeBytes: 256})
		assert.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.String(), "the included files would exceed 256 bytes in total; raise it with asmast.WithMaximumTotalIncludeBytes (preprocess.Options.MaximumTotalIncludeBytes)")
	})

	t.Run("token limit names the value and the option", func(t *testing.T) {
		t.Parallel()
		result := run(t, strings.Repeat("NOP\n", 100), preprocess.Options{MaximumTokens: 10})
		assert.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.String(), "token limit of 10 exceeded; raise it with asmast.WithMaximumTokens (preprocess.Options.MaximumTokens)")
	})

	t.Run("zero limits keep the defaults", func(t *testing.T) {
		t.Parallel()
		result := run(t, strings.Repeat("/**/ NOP\n", 100), preprocess.Options{})
		assert.False(t, result.Fatal)
		assert.False(t, result.Diagnostics.HasErrors())
	})

	t.Run("maximum tokens max int does not overflow", func(t *testing.T) {
		t.Parallel()
		result := run(t, "\n", preprocess.Options{MaximumTokens: int(^uint(0) >> 1)})
		assert.False(t, result.Fatal)
		assert.False(t, result.Diagnostics.HasErrors())
	})

	t.Run("define name with whitespace is rejected", func(t *testing.T) {
		t.Parallel()
		result := run(t, "NOP\n", preprocess.Options{Defines: []string{" FOO =1"}})
		assert.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.String(), "not a valid identifier name")
	})
}

func TestRunReturnsTheCauseWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	_, err := preprocess.Run(ctx, nil, preprocess.Options{})
	require.ErrorIs(t, err, preprocess.ErrCancelled)
	require.ErrorIs(t, err, cause)
}

func checkLimited(t *testing.T, checks int64) *checkLimitedContext {
	t.Helper()
	ctx := &checkLimitedContext{remaining: atomic.Int64{}}
	ctx.remaining.Store(checks)
	return ctx
}

func TestRunStopsPromptlyWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		input string
	}{
		{name: "inside a long macro argument", input: "#define F(x) x\nF(" + strings.Repeat("1 ", 20000)},
		{name: "inside a long macro definition", input: "#define F " + strings.Repeat("1 ", 20000)},
		{name: "in a file of comments only", input: strings.Repeat("/**/", 20000)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			ctx := checkLimited(t, 1)
			_, err := preprocess.Run(ctx, source.NewFile("test.s", []byte(testCase.input)), preprocess.Options{})
			require.ErrorIs(t, err, preprocess.ErrCancelled, "without a check the run would end with a diagnostic instead")
			require.ErrorIs(t, err, context.Canceled)
		})
	}
}

func TestRunStopsWhenAnOpenerEndsTheContext(t *testing.T) {
	t.Parallel()

	cause := errors.New("stopped by the opener")
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	input := lines(`#include "x.h"`, "NOP")
	_, err := preprocess.Run(ctx, source.NewFile("test.s", []byte(input)), preprocess.Options{Opener: cancellingOpener{cancel: cancel, cause: cause}})
	require.ErrorIs(t, err, preprocess.ErrCancelled)
	require.ErrorIs(t, err, cause)
}

func TestCommentsCountAgainstTheRunWideReadBudget(t *testing.T) {
	t.Parallel()

	t.Run("a flood of comments", func(t *testing.T) {
		t.Parallel()
		result := run(t, "NOP\n"+strings.Repeat("/**/", 5000)+"\n", preprocess.Options{MaximumTokenReads: 4000})
		require.True(t, result.Fatal)
		assert.Contains(t, result.Diagnostics.Errors()[0].Message, "token read limit of 4000 exceeded")
	})

	t.Run("the same header included repeatedly", func(t *testing.T) {
		t.Parallel()
		opener := preprocess.MapOpener{"comments.h": []byte(strings.Repeat("/**/", 300) + "\n")}
		input := strings.Repeat("#include \"comments.h\"\n", 20)
		result := run(t, input, preprocess.Options{Opener: opener, MaximumTokenReads: 4000})
		require.True(t, result.Fatal, "each include once had a budget of its own")
		assert.Contains(t, result.Diagnostics.Errors()[0].Message, "token read limit of 4000 exceeded")

		within := run(t, input, preprocess.Options{Opener: opener, MaximumTokenReads: 8000})
		require.False(t, within.Fatal, within.Diagnostics.String())
		assert.Len(t, within.Comments, 20*300, "every file's comments are kept")
	})
}

func TestRunWithoutAnOpenerReadsNoIncludes(t *testing.T) {
	t.Parallel()

	header := filepath.Join(t.TempDir(), "x.h")
	require.NoError(t, os.WriteFile(header, []byte("#define X 1\n"), 0o600))
	input := lines(`#include "`+filepath.ToSlash(header)+`"`, "X")
	result, err := preprocess.Run(t.Context(), source.NewFile("test.s", []byte(input)), preprocess.Options{})
	require.NoError(t, err)
	require.True(t, result.Fatal)
	assert.Contains(t, result.Diagnostics.Errors()[0].Message, "include file not found")
	assert.Empty(t, result.Includes)
}

func TestIncludeOutsideEveryRootNamesBothRemedies(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "tree")
	require.NoError(t, os.Mkdir(root, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(parent, "x.h"), []byte("#define X 1\n"), 0o600))
	opener, err := preprocess.NewRootedOpener(root)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opener.Close()) })
	file := source.NewFile(filepath.Join(root, "a.s"), []byte(lines(`#include "../x.h"`, "X")))

	result, err := preprocess.Run(t.Context(), file, preprocess.Options{Opener: opener})
	require.NoError(t, err)
	errorsOnly := result.Diagnostics.Errors()
	require.Len(t, errorsOnly, 1)
	message := errorsOnly[0].Message
	assert.Contains(t, message, "include file not found")
	assert.Contains(t, message, `"../x.h" is outside the include roots`)
	assert.Contains(t, message, "asmast.WithIncludeDirectories")
	assert.Contains(t, message, "asmast.WithOpener(preprocess.OSOpener{})")

	missing := source.NewFile(filepath.Join(root, "a.s"), []byte(lines(`#include "missing.h"`, "X")))
	result, err = preprocess.Run(t.Context(), missing, preprocess.Options{Opener: opener})
	require.NoError(t, err)
	require.True(t, result.Fatal)
	assert.NotContains(t, result.Diagnostics.Errors()[0].Message, "outside the include roots", "a file missing inside a root is plainly not found")
}

func TestIncludeLimitsNameTheirOptions(t *testing.T) {
	t.Parallel()

	t.Run("a file over the per-include cap", func(t *testing.T) {
		t.Parallel()
		opener := preprocess.MapOpener{"big.h": []byte(strings.Repeat(" ", 100) + "\n")}
		result := run(t, lines(`#include "big.h"`), preprocess.Options{Opener: opener, MaximumIncludeBytes: 64})
		require.True(t, result.Fatal)
		message := result.Diagnostics.Errors()[0].Message
		assert.Contains(t, message, "big.h is more than 64 bytes")
		assert.Contains(t, message, "raise it with asmast.WithMaximumFileSize (preprocess.Options.MaximumIncludeBytes)")
	})

	t.Run("a file over what is left of the total is not read in full", func(t *testing.T) {
		t.Parallel()
		var limits []int64
		opener := limitRecordingOpener{limits: &limits, content: []byte(strings.Repeat(" ", 500) + "\n")}
		result := run(t, lines(`#include "x.h"`), preprocess.Options{Opener: opener, MaximumIncludeBytes: 1000, MaximumTotalIncludeBytes: 100})
		require.True(t, result.Fatal)
		assert.Equal(t, []int64{100}, limits, "the read is capped at the remaining total")
		message := result.Diagnostics.Errors()[0].Message
		assert.Contains(t, message, "the included files would exceed 100 bytes in total")
		assert.Contains(t, message, "preprocess.Options.MaximumTotalIncludeBytes")
	})

	t.Run("an exhausted total still caps the read", func(t *testing.T) {
		t.Parallel()
		var limits []int64
		opener := limitRecordingOpener{limits: &limits, content: []byte(strings.Repeat(" ", 49) + "\n")}
		result := run(t, lines(`#include "x.h"`, `#include "x.h"`), preprocess.Options{Opener: opener, MaximumTotalIncludeBytes: 50})
		require.True(t, result.Fatal)
		assert.Equal(t, []int64{50, 1}, limits)
		assert.Contains(t, result.Diagnostics.Errors()[0].Message, "would exceed 50 bytes in total")
	})
}
