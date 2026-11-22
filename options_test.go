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

package asmast_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"piko.sh/safedisk"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/preprocess"
)

const (
	defineProbe = "#ifdef %s\n\tNOP\n#endif\n"
)

func parseWith(t *testing.T, name, content string, options ...asmast.Option) *ast.File {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), name, []byte(content), options...)
	require.NoError(t, err)
	return file
}

func defined(t *testing.T, macro string, options ...asmast.Option) bool {
	t.Helper()
	file := parseWith(t, "probe_amd64.s", strings.ReplaceAll(defineProbe, "%s", macro), options...)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	return len(file.Statements) == 1
}

func firstErrorMessage(t *testing.T, file *ast.File) string {
	t.Helper()
	errorsOnly := file.Diagnostics.Errors()
	require.NotEmpty(t, errorsOnly, "expected an error diagnostic")
	return errorsOnly[0].Message
}

func TestDefaults(t *testing.T) {
	t.Parallel()

	assert.Equal(t, int64(64<<20), asmast.DefaultMaximumFileSize)
	assert.Equal(t, int64(256<<20), asmast.DefaultMaximumTotalIncludeBytes)
	assert.Equal(t, 1<<20, asmast.DefaultMaximumTokens)
	assert.Equal(t, 1<<24, asmast.DefaultMaximumTokenReads)
	assert.Equal(t, 1024, asmast.DefaultMaximumScanWarnings)
	assert.Equal(t, 10000, asmast.DefaultMaximumExpressionDepth)
	assert.Equal(t, 100000, asmast.MaximumExpressionDepthCeiling)

	file := parseWith(t, "x_amd64.s", "\tNOP\n")
	assert.Equal(t, "amd64", file.GOARCH)
	assert.Empty(t, file.PackagePath)
	assert.True(t, defined(t, "GOOS_linux"), "the default operating system is linux")
	assert.True(t, defined(t, "GOARCH_amd64"))
}

func TestNegativeLimitsAreInvalid(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		option asmast.Option
		name   string
	}{
		{name: "maximum tokens", option: asmast.WithMaximumTokens(-1)},
		{name: "maximum file size", option: asmast.WithMaximumFileSize(-1)},
		{name: "maximum expression depth", option: asmast.WithMaximumExpressionDepth(-5)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFile(t.Context(), "x_amd64.s", []byte("\tNOP\n"), testCase.option)
			require.ErrorIs(t, err, asmast.ErrInvalidOption)
			assert.Nil(t, file)
			assert.Contains(t, err.Error(), "limits may not be negative")

			file, err = asmast.ParseFS(t.Context(), os.DirFS(t.TempDir()), "missing_amd64.s", testCase.option)
			require.ErrorIs(t, err, asmast.ErrInvalidOption, "options are checked before the file is opened")
			assert.NotErrorIs(t, err, asmast.ErrRead)
			assert.Nil(t, file)
		})
	}
}

func TestZeroLimitsKeepTheDefaults(t *testing.T) {
	t.Parallel()

	large := strings.Repeat("\tNOP\n", 50)
	file := parseWith(t, "x_amd64.s", large,
		asmast.WithMaximumFileSize(0), asmast.WithMaximumTokens(0), asmast.WithMaximumTokenReads(0),
		asmast.WithMaximumScanWarnings(0), asmast.WithMaximumTotalIncludeBytes(0))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Len(t, file.Statements, 50)

	deep := "\tMOVQ $" + strings.Repeat("(", 12000) + "1" + strings.Repeat(")", 12000) + ", AX\n"
	for _, options := range [][]asmast.Option{nil, {asmast.WithMaximumExpressionDepth(0)}} {
		limited := parseWith(t, "x_amd64.s", deep, options...)
		assert.Contains(t, firstErrorMessage(t, limited), "expression nesting exceeds 10000 levels")
	}
}

func TestExpressionDepthCannotBeLiftedPastTheCeiling(t *testing.T) {
	t.Parallel()

	deep := "\tMOVQ $" + strings.Repeat("-", 200000) + "1, AX\n"
	file := parseWith(t, "x_amd64.s", deep, asmast.WithMaximumExpressionDepth(asmast.MaximumExpressionDepthCeiling))
	assert.Contains(t, firstErrorMessage(t, file), "expression nesting exceeds 100000 levels")
}

func TestFileSizeLimitIsInclusive(t *testing.T) {
	t.Parallel()

	content := []byte("\tNOP\n")
	_, err := asmast.ParseFile(t.Context(), "x_amd64.s", content, asmast.WithMaximumFileSize(int64(len(content))))
	require.NoError(t, err)
	_, err = asmast.ParseFile(t.Context(), "x_amd64.s", content, asmast.WithMaximumFileSize(int64(len(content)-1)))
	require.ErrorIs(t, err, asmast.ErrInputTooLarge)
	assert.Contains(t, err.Error(), "x_amd64.s is 5 bytes, more than 4")
}

func TestWithGOARCH(t *testing.T) {
	t.Parallel()

	file := parseWith(t, "x_amd64.s", "\tADD R1, R2, R3\n", asmast.WithGOARCH("arm64"))
	assert.Equal(t, "arm64", file.GOARCH, "the option wins over the file name")
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.True(t, defined(t, "GOARCH_wasm", asmast.WithGOARCH("wasm")))

	_, err := asmast.ParseFile(t.Context(), "x.s", []byte("\tNOP\n"), asmast.WithGOARCH("vax"))
	require.ErrorIs(t, err, asmast.ErrInvalidOption)
}

func TestWithGOOS(t *testing.T) {
	t.Parallel()

	assert.True(t, defined(t, "GOOS_darwin", asmast.WithGOOS("darwin")))
	assert.False(t, defined(t, "GOOS_linux", asmast.WithGOOS("darwin")))
}

func TestWithContext(t *testing.T) {
	t.Parallel()

	context := goenv.Default("freebsd", "amd64")
	context.GOAMD64 = "v3"
	assert.True(t, defined(t, "GOAMD64_v3", asmast.WithContext(context)))
	assert.True(t, defined(t, "GOOS_freebsd", asmast.WithContext(context)))
	assert.False(t, defined(t, "GOAMD64_v1", asmast.WithContext(context)))

	fromName := goenv.Default("linux", "")
	file := parseWith(t, "x_riscv64.s", "\tNOP\n", asmast.WithContext(fromName))
	assert.Equal(t, "riscv64", file.GOARCH, "an empty context GOARCH falls back to the file name")

	later := parseWith(t, "x.s", "\tNOP\n", asmast.WithGOOS("windows"), asmast.WithContext(goenv.Default("linux", "s390x")))
	assert.Equal(t, "s390x", later.GOARCH, "the context replaces earlier settings")
}

func TestWithArchitecture(t *testing.T) {
	t.Parallel()

	architecture, err := architectures.New("arm64")
	require.NoError(t, err)

	file := parseWith(t, "x_amd64.s", "\tADD R1, R2, R3\n", asmast.WithGOARCH("amd64"), asmast.WithArchitecture(architecture))
	assert.Equal(t, "arm64", file.GOARCH)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())

	unnamed := parseWith(t, "x.s", "#ifdef GOARCH_arm64\n\tNOP\n#endif\n", asmast.WithArchitecture(architecture))
	assert.Equal(t, "arm64", unnamed.GOARCH, "no architecture is needed in the name")
	assert.Len(t, unnamed.Statements, 1, "the supplied architecture decides the GOARCH_ macro")
}

func TestWithPackagePath(t *testing.T) {
	t.Parallel()

	file := parseWith(t, "x_amd64.s", "TEXT ·f(SB), 0, $0\n\tRET\n", asmast.WithPackagePath("example.com/q"))
	assert.Equal(t, "example.com/q", file.PackagePath)
	text, ok := file.Statements[0].(*ast.Text)
	require.True(t, ok)
	assert.Equal(t, "example.com/q.f", text.Symbol.Symbol.Qualified)
}

func TestWithDefines(t *testing.T) {
	t.Parallel()

	assert.True(t, defined(t, "EXTRA", asmast.WithDefines("EXTRA")))
	assert.False(t, defined(t, "EXTRA"))

	file := parseWith(t, "x_amd64.s", "\tMOVQ $(SIZE+ALIGN), AX\n", asmast.WithDefines("SIZE=24"), asmast.WithDefines("ALIGN=8"))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	instruction, ok := file.Statements[0].(*ast.Instruction)
	require.True(t, ok)
	immediate, ok := instruction.Operands[0].(*ast.Immediate)
	require.True(t, ok)
	assert.Equal(t, uint64(32), immediate.Value, "repeated options accumulate")
}

func TestWithoutEnvironmentDefines(t *testing.T) {
	t.Parallel()

	assert.False(t, defined(t, "GOARCH_amd64", asmast.WithoutEnvironmentDefines()))
	assert.False(t, defined(t, "GOOS_linux", asmast.WithoutEnvironmentDefines()))
	assert.True(t, defined(t, "MINE", asmast.WithoutEnvironmentDefines(), asmast.WithDefines("MINE")))
}

func TestWithIncludeDirectories(t *testing.T) {
	t.Parallel()

	opener := asmast.WithOpener(preprocess.MapOpener{"inc/extra.h": []byte("#define EXTRA_LOADED\n")})
	content := "#include \"extra.h\"\n#ifdef EXTRA_LOADED\n\tNOP\n#endif\n"

	found := parseWith(t, "x_amd64.s", content, opener, asmast.WithIncludeDirectories("inc"))
	require.False(t, found.Diagnostics.HasErrors(), found.Diagnostics.String())
	assert.Len(t, found.Statements, 1)

	missing := parseWith(t, "x_amd64.s", content, opener)
	assert.Contains(t, firstErrorMessage(t, missing), "include file not found")
}

func TestWithoutDefaultIncludes(t *testing.T) {
	t.Parallel()

	bundled := parseWith(t, "x_amd64.s", "#include \"textflag.h\"\n\tNOP\n")
	require.False(t, bundled.Diagnostics.HasErrors(), bundled.Diagnostics.String())

	withoutBundled := parseWith(t, "x_amd64.s", "#include \"textflag.h\"\n\tNOP\n", asmast.WithoutDefaultIncludes(), asmast.WithOpener(preprocess.MapOpener{}))
	assert.Contains(t, firstErrorMessage(t, withoutBundled), "include file not found")

	withoutHeader := parseWith(t, "x_amd64.s", "#include \"go_asm.h\"\n\tNOP\n", asmast.WithoutDefaultIncludes(), asmast.WithOpener(preprocess.MapOpener{}))
	assert.Contains(t, firstErrorMessage(t, withoutHeader), "include file not found")
}

func TestWithOpener(t *testing.T) {
	t.Parallel()

	file := parseWith(t, "x_amd64.s", "#include \"mem.h\"\n\tTWICE\n", asmast.WithOpener(preprocess.MapOpener{"mem.h": []byte("#define TWICE NOP; NOP\n")}))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	assert.Len(t, file.Statements, 2)
	require.Len(t, file.Includes, 1)
	assert.Equal(t, "mem.h", file.Includes[0].Name())

	bundled := parseWith(t, "x_amd64.s", "#include \"textflag.h\"\nTEXT f(SB), NOSPLIT, $0\n\tRET\n", asmast.WithOpener(preprocess.MapOpener{}))
	assert.False(t, bundled.Diagnostics.HasErrors(), "bundled headers stay available behind a custom opener")
}

func TestWithOpenerSandbox(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	root := filepath.Join(parent, "tree")
	require.NoError(t, os.Mkdir(root, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "inside.h"), []byte("#define INSIDE NOP\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(parent, "secret.h"), []byte("#define SECRET NOP\n"), 0o600))
	sandbox, err := safedisk.NewSandbox(root, safedisk.ModeReadOnly)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sandbox.Close()) })
	opener := asmast.WithOpener(preprocess.SandboxOpener{Sandbox: sandbox})

	inside := parseWith(t, filepath.Join(root, "a_amd64.s"), "#include \"inside.h\"\n\tINSIDE\n", opener)
	require.False(t, inside.Diagnostics.HasErrors(), inside.Diagnostics.String())
	assert.Len(t, inside.Statements, 1)

	testCases := []struct {
		name    string
		include string
	}{
		{name: "relative escape", include: "../secret.h"},
		{name: "absolute escape", include: filepath.Join(parent, "secret.h")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			escaped := parseWith(t, filepath.Join(root, "a_amd64.s"), "#include \""+testCase.include+"\"\n\tSECRET\n", opener)
			require.True(t, escaped.Diagnostics.HasErrors(), "an include outside the sandbox must not be read")
			assert.Contains(t, firstErrorMessage(t, escaped), "include file not found")
			assert.Equal(t, 1, escaped.Diagnostics.Errors()[0].Location.Start().Line)
			assert.Empty(t, escaped.Includes)
			assert.Empty(t, escaped.Statements)

			byDefault := parseWith(t, filepath.Join(root, "a_amd64.s"), "#include \""+testCase.include+"\"\n\tSECRET\n")
			require.True(t, byDefault.Diagnostics.HasErrors(), "the default opener is rooted at the file's directory")
			assert.Contains(t, firstErrorMessage(t, byDefault), "outside the include roots")

			unconfined := parseWith(t, filepath.Join(root, "a_amd64.s"), "#include \""+testCase.include+"\"\n\tSECRET\n", asmast.WithOpener(preprocess.OSOpener{}))
			require.False(t, unconfined.Diagnostics.HasErrors(), unconfined.Diagnostics.String())
			assert.Len(t, unconfined.Statements, 1, "the host opener reads the same include")
		})
	}
}

func TestWithGoAsmHeader(t *testing.T) {
	t.Parallel()

	content := "#include \"go_asm.h\"\n\tMOVQ $const_size, AX\n"
	file := parseWith(t, "x_amd64.s", content, asmast.WithGoAsmHeader([]byte("#define const_size 24\n")), asmast.WithOpener(preprocess.MapOpener{}))
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	instruction, ok := file.Statements[0].(*ast.Instruction)
	require.True(t, ok)
	immediate, ok := instruction.Operands[0].(*ast.Immediate)
	require.True(t, ok)
	assert.Equal(t, uint64(24), immediate.Value)

	empty := parseWith(t, "x_amd64.s", "#include \"go_asm.h\"\n\tNOP\n")
	assert.False(t, empty.Diagnostics.HasErrors(), "an empty go_asm.h is served by default")
	assert.Len(t, empty.Statements, 1)
}

func TestWithSharedAndDynlink(t *testing.T) {
	t.Parallel()

	runtime386 := []asmast.Option{asmast.WithGOARCH("386"), asmast.WithPackagePath("runtime")}
	probe := strings.ReplaceAll(defineProbe, "%s", "GOBUILDMODE_shared")

	dynlink := parseWith(t, "x.s", probe, append(runtime386, asmast.WithDynlink())...)
	require.False(t, dynlink.Diagnostics.HasErrors(), dynlink.Diagnostics.String())
	assert.Len(t, dynlink.Statements, 1, "-dynlink defines GOBUILDMODE_shared for the 386 runtime")

	shared := parseWith(t, "x.s", probe, append(runtime386, asmast.WithShared())...)
	require.False(t, shared.Diagnostics.HasErrors(), shared.Diagnostics.String())
	assert.Empty(t, shared.Statements, "-shared alone does not")

	sharedARM64 := parseWith(t, "x_arm64.s", "\tADD R1, R2, R3\n", asmast.WithShared())
	assert.False(t, sharedARM64.Diagnostics.HasErrors(), sharedARM64.Diagnostics.String())
	assert.Equal(t, "arm64", sharedARM64.GOARCH)
}

func TestWithABISelectors(t *testing.T) {
	t.Parallel()

	content := "\tCALL f<ABIInternal>(SB)\n"
	rejected := parseWith(t, "x_amd64.s", content, asmast.WithPackagePath("example.com/p"))
	assert.Contains(t, firstErrorMessage(t, rejected), "ABI selector only permitted when compiling runtime")

	allowed := parseWith(t, "x_amd64.s", content, asmast.WithPackagePath("example.com/p"), asmast.WithABISelectors(true))
	assert.False(t, allowed.Diagnostics.HasErrors(), allowed.Diagnostics.String())

	runtime := parseWith(t, "x_amd64.s", content, asmast.WithPackagePath("runtime"))
	assert.False(t, runtime.Diagnostics.HasErrors(), runtime.Diagnostics.String())

	forbidden := parseWith(t, "x_amd64.s", content, asmast.WithPackagePath("runtime"), asmast.WithABISelectors(false))
	assert.Contains(t, firstErrorMessage(t, forbidden), "ABI selector only permitted")
}

func TestWithTolerant(t *testing.T) {
	t.Parallel()

	content := "\tFROB AX\n\tNOP\n"
	strict := parseWith(t, "x_amd64.s", content)
	assert.True(t, strict.Diagnostics.HasErrors())

	tolerant := parseWith(t, "x_amd64.s", content, asmast.WithTolerant())
	assert.False(t, tolerant.Diagnostics.HasErrors())
	require.NotEmpty(t, tolerant.Diagnostics)
	assert.Contains(t, tolerant.Diagnostics[0].Message, "unrecognized instruction \"FROB\"")
	assert.Len(t, tolerant.Statements, 2)
}
