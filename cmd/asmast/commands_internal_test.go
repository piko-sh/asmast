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

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/diag"
)

const (
	addSource = "#include \"textflag.h\"\n" +
		"TEXT ·add(SB), NOSPLIT, $0-24\n" +
		"\tMOVQ a+0(FP), AX\n" +
		"\tADDQ b+8(FP), AX\n" +
		"\tMOVQ AX, ret+16(FP)\n" +
		"\tRET\n" +
		"DATA ·k+0(SB)/8, $1\n" +
		"GLOBL ·k(SB), RODATA, $8\n"
	badSource     = "TEXT ·f(SB), $0\n\tFOO AX\n"
	uglySource    = "TEXT ·f(SB),$0-0\nMOVQ $1,AX\nRET\n"
	formattedUgly = "TEXT\t·f(SB), $0-0\n\tMOVQ\t$1, AX\n\tRET\n"
	wasmSource    = "TEXT ·f(SB), $0-0\n\tBlock\n\tLoop\n\tI32Const $1\n\tBrIf $1\n\tEnd\n\tEnd\n\tRET\n"
)

func writeSource(t *testing.T, directory, name, content string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func runCommand(t *testing.T, arguments ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), arguments, &stdout, &stderr)
	return stdout.String(), stderr.String(), err
}

func TestParseTree(t *testing.T) {
	t.Parallel()

	path := writeSource(t, t.TempDir(), "x_amd64.s", addSource)
	stdout, stderr, err := runCommand(t, "parse", path)
	require.NoError(t, err)
	assert.Empty(t, stderr)
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	require.Len(t, lines, 21)
	assert.Equal(t, "2:1\tText\tTEXT ·add(SB), NOSPLIT, $0-24", lines[0])
	assert.Equal(t, "\t\tMemory\t·add(SB)\t= <unlinkable>.add(SB)", lines[1])
	assert.Equal(t, "3:2\tInstruction\tMOVQ a+0(FP), AX", lines[4])
	assert.Equal(t, "\t\tMemory\ta+0(FP)\t= a(FP)", lines[5])
	assert.Equal(t, "8:1\tGlobl\tGLOBL ·k(SB), RODATA, $8", lines[17])
}

func TestParseWithFlags(t *testing.T) {
	t.Parallel()

	path := writeSource(t, t.TempDir(), "plain.s", addSource)
	stdout, _, err := runCommand(t, "parse", "-arch", "amd64", "-goos", "darwin", "-p", "example/x", "-D", "UNUSED=1", path)
	require.NoError(t, err)
	assert.Contains(t, stdout, "\t\tMemory\t·add(SB)\t= example/x.add(SB)\n")
}

func TestParseJSON(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := writeSource(t, directory, "op_amd64.s", "MOVQ $x+, AX\n")
	stdout, stderr, err := runCommand(t, "parse", "-json", path)
	require.NoError(t, err)
	assert.Contains(t, stderr, "unexpected EOF evaluating expression")
	var decoded jsonFile
	require.NoError(t, json.Unmarshal([]byte(stdout), &decoded))
	assert.Equal(t, path, decoded.File)
	assert.Equal(t, "amd64", decoded.GOARCH)
	require.Len(t, decoded.Statements, 1)
	statement := decoded.Statements[0]
	assert.Equal(t, "Instruction", statement.Kind)
	assert.Equal(t, "MOVQ", statement.Word)
	assert.Equal(t, "MOVQ $x+, AX", statement.Text)
	assert.Equal(t, 1, statement.Line)
	assert.Equal(t, 1, statement.Column)
	assert.Equal(t, []jsonOperand{
		{Kind: "BadOperand", Text: "$x+", Go: "?"},
		{Kind: "Register", Text: "AX", Go: "AX"},
	}, statement.Operands)
	require.Len(t, decoded.Diagnostics, 1)
	assert.True(t, strings.HasPrefix(decoded.Diagnostics[0], diag.SeverityError.String()+" "), decoded.Diagnostics[0])
	assert.Contains(t, decoded.Diagnostics[0], "unexpected EOF evaluating expression")

	second := writeSource(t, directory, "second_amd64.s", "RET\n")
	stdout, _, err = runCommand(t, "parse", "-json", path, second)
	require.NoError(t, err)
	var batch []jsonFile
	require.NoError(t, json.Unmarshal([]byte(stdout), &batch))
	require.Len(t, batch, 2)
	assert.Equal(t, path, batch[0].File)
	assert.Equal(t, second, batch[1].File)
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	plain := writeSource(t, directory, "plain.s", addSource)
	testCases := []struct {
		name      string
		message   string
		arguments []string
	}{
		{name: "missing file", arguments: []string{"parse", filepath.Join(directory, "missing_amd64.s")}, message: "missing_amd64.s"},
		{name: "missing directory", arguments: []string{"check", filepath.Join(directory, "absent", "x_amd64.s")}, message: "asmast:"},
		{name: "no architecture parse", arguments: []string{"parse", plain}, message: "no architecture"},
		{name: "no architecture check", arguments: []string{"check", plain}, message: "no architecture"},
		{name: "no architecture fmt", arguments: []string{"fmt", plain}, message: "no architecture"},
		{name: "no architecture functions", arguments: []string{"functions", plain}, message: "no architecture"},
		{name: "no architecture tokens", arguments: []string{"tokens", plain}, message: "no architecture"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := runCommand(t, testCase.arguments...)
			require.Error(t, err)
			assert.NotErrorIs(t, err, errFailed)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	clean := writeSource(t, directory, "x_amd64.s", addSource)
	bad := writeSource(t, directory, "bad_amd64.s", badSource)

	stdout, stderr, err := runCommand(t, "check", clean)
	require.NoError(t, err)
	assert.Empty(t, stdout)
	assert.Empty(t, stderr)

	stdout, stderr, err = runCommand(t, "check", clean, bad)
	require.ErrorIs(t, err, errFailed)
	assert.Empty(t, stdout)
	assert.Equal(t, bad+":2: unrecognized instruction \"FOO\"\n", stderr)
}

func TestFormat(t *testing.T) {
	t.Parallel()

	t.Run("prints", func(t *testing.T) {
		t.Parallel()

		path := writeSource(t, t.TempDir(), "ugly_amd64.s", uglySource)
		stdout, _, err := runCommand(t, "fmt", path)
		require.NoError(t, err)
		assert.Equal(t, formattedUgly, stdout)
	})

	t.Run("lists only changed files", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		ugly := writeSource(t, directory, "ugly_amd64.s", uglySource)
		tidy := writeSource(t, directory, "tidy_amd64.s", formattedUgly)
		stdout, _, err := runCommand(t, "fmt", "-l", ugly, tidy)
		require.NoError(t, err)
		assert.Equal(t, ugly+"\n", stdout)
	})

	t.Run("writes changed files", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		ugly := writeSource(t, directory, "ugly_amd64.s", uglySource)
		tidy := writeSource(t, directory, "tidy_amd64.s", formattedUgly)
		before, err := os.Stat(tidy)
		require.NoError(t, err)
		stdout, _, err := runCommand(t, "fmt", "-w", ugly, tidy)
		require.NoError(t, err)
		assert.Empty(t, stdout)
		content, err := os.ReadFile(ugly)
		require.NoError(t, err)
		assert.Equal(t, formattedUgly, string(content))
		after, err := os.Stat(tidy)
		require.NoError(t, err)
		assert.Equal(t, before.ModTime(), after.ModTime())
	})

	t.Run("lists and writes when both -l and -w are set", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		ugly := writeSource(t, directory, "ugly_amd64.s", uglySource)
		stdout, stderr, err := runCommand(t, "fmt", "-l", "-w", ugly)
		require.NoError(t, err)
		assert.Empty(t, stderr)
		assert.Equal(t, ugly+"\n", stdout)
		content, err := os.ReadFile(ugly)
		require.NoError(t, err)
		assert.Equal(t, formattedUgly, string(content))
	})

	t.Run("refuses files with errors", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		ugly := writeSource(t, directory, "ugly_amd64.s", uglySource)
		bad := writeSource(t, directory, "bad_amd64.s", badSource)
		stdout, stderr, err := runCommand(t, "fmt", "-w", ugly, bad)
		require.ErrorIs(t, err, errFailed)
		assert.Empty(t, stdout)
		assert.Equal(t, bad+":2: unrecognized instruction \"FOO\"\n", stderr)
		content, readError := os.ReadFile(ugly)
		require.NoError(t, readError)
		assert.Equal(t, uglySource, string(content), "no file is written when any file in the batch fails")
	})
}

func TestWriteUserFileErrors(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	notDirectory := writeSource(t, directory, "file", "")
	err := writeUserFile(filepath.Join(notDirectory, "x.s"), []byte("x"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast:")

	occupied := filepath.Join(directory, "occupied")
	require.NoError(t, os.Mkdir(occupied, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(occupied, "inner"), nil, 0o600))
	err = writeUserFile(occupied, []byte("x"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast:")
}

func TestWriteEmptyHeader(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	require.NoError(t, writeEmptyHeader(directory))
	content, err := os.ReadFile(filepath.Join(directory, "go_asm.h"))
	require.NoError(t, err)
	assert.Empty(t, content)

	notDirectory := writeSource(t, directory, "file", "")
	err = writeEmptyHeader(notDirectory)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast:")

	occupied := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(occupied, "go_asm.h"), 0o750))
	err = writeEmptyHeader(occupied)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "asmast:")
}

func TestFunctions(t *testing.T) {
	t.Parallel()

	t.Run("amd64", func(t *testing.T) {
		t.Parallel()

		path := writeSource(t, t.TempDir(), "x_amd64.s", addSource)
		stdout, stderr, err := runCommand(t, "functions", path)
		require.NoError(t, err)
		assert.Empty(t, stderr)
		assert.Equal(t,
			"func <unlinkable>.add  frame=0 args=24 flags=NOSPLIT instructions=4 labels=0 fp-refs=3 ("+path+":2)\n"+
				"data <unlinkable>.k size=8 flags=RODATA entries=1\n",
			stdout)
	})

	t.Run("unknown argument size", func(t *testing.T) {
		t.Parallel()

		path := writeSource(t, t.TempDir(), "f_amd64.s", "TEXT ·f(SB), $16\n\tRET\n")
		stdout, _, err := runCommand(t, "functions", path)
		require.NoError(t, err)
		assert.Contains(t, stdout, "frame=16 args=unknown")
	})

	t.Run("wasm block tree", func(t *testing.T) {
		t.Parallel()

		path := writeSource(t, t.TempDir(), "w_wasm.s", wasmSource)
		stdout, _, err := runCommand(t, "functions", path)
		require.NoError(t, err)
		assert.Equal(t,
			"func <unlinkable>.f  frame=0 args=0 flags= instructions=7 labels=0 fp-refs=0 ("+path+":1)\n"+
				"  Block line 2 labels=[] instructions=0\n"+
				"    Loop line 3 labels=[] instructions=2\n"+
				"  branch BrIf line 5 label=\"\" depth=1\n",
			stdout)
	})
}

func TestTokens(t *testing.T) {
	t.Parallel()

	path := writeSource(t, t.TempDir(), "x_amd64.s", "#define N 3\nMOVQ $N, AX\n")
	stdout, stderr, err := runCommand(t, "tokens", path)
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Contains(t, stdout, path+":2:1\tidentifier\t\"MOVQ\"\n")
	assert.Contains(t, stdout, "\tinteger constant\t\"3\" via N")
	assert.True(t, strings.HasSuffix(stdout, "\tEOF\t\"EOF\"\n"), stdout)
}

func TestParityUnknownArchitecture(t *testing.T) {
	if testing.Short() {
		t.Skip("parity needs a Go toolchain build")
	}
	t.Setenv("TMPDIR", t.TempDir())

	path := writeSource(t, t.TempDir(), "plain.s", addSource)
	_, _, err := runCommand(t, "parity", path)
	require.ErrorIs(t, err, errUsage)
	assert.Contains(t, err.Error(), "cannot tell the architecture")
}

func TestParity(t *testing.T) {
	if testing.Short() {
		t.Skip("parity needs a Go toolchain build")
	}
	t.Setenv("TMPDIR", t.TempDir())

	directory := t.TempDir()
	clean := writeSource(t, directory, "x_amd64.s", addSource)
	stdout, _, err := runCommand(t, "parity", "-I", directory, clean)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(stdout, clean+": "), stdout)
	assert.Contains(t, stdout, " 0 disagreements\n")

	plain := writeSource(t, directory, "plain.s", addSource)
	stdout, _, err = runCommand(t, "parity", "-arch", "amd64", plain)
	require.NoError(t, err)
	assert.Contains(t, stdout, plain+": 7 statements")
}
