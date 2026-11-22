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

package goasm

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	answeringScript = "#!/bin/sh\nwhile IFS= read -r line; do printf '%s\\n' " +
		`'{"fatal":"f","errors":[{"file":"a.s","stage":"parse","message":"m","line":3}],"allowabi":true}'` +
		"; done\n"
	silentScript     = "#!/bin/sh\nwhile IFS= read -r line; do :; done\n"
	answerOnceScript = "#!/bin/sh\nIFS= read -r line\nprintf '%s\\n' '{\"panic\":\"p\"}'\n"
	garbageScript    = "#!/bin/sh\nwhile IFS= read -r line; do printf 'not json\\n'; done\n"
	dyingScript      = "#!/bin/sh\nIFS= read -r line\necho 'oracle exploded' >&2\nexit 3\n"
	stubbornScript   = "#!/bin/sh\nexec sleep 1000\n"
)

var (
	errCloseTimeout = errors.New("oracle did not close in time")
)

func closeContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeoutCause(t.Context(), 30*time.Second, errCloseTimeout)
	t.Cleanup(cancel)
	return ctx
}

func writeScript(t *testing.T, content string) string {
	t.Helper()
	return writeExecutable(t, t.TempDir(), "oracle.sh", content)
}

func startFake(t *testing.T, binary string) *Oracle {
	t.Helper()
	oracle := &Oracle{stdin: nil, stdout: nil, command: nil, turn: make(chan struct{}, 1), binary: binary}
	require.NoError(t, oracle.start())
	oracle.turn <- struct{}{}
	return oracle
}

func emptyRequest() Request {
	return Request{Mode: "parse", GOARCH: "amd64", File: "x.s", PkgPath: "", Defines: nil, Includes: nil, Shared: false, Dynlink: false}
}

func TestReadLine(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 40) + "\n"
	testCases := []struct {
		err      error
		name     string
		input    string
		expected string
		limit    int
	}{
		{name: "short line", input: "abc\nrest\n", limit: 10, expected: "abc\n", err: nil},
		{name: "line longer than the buffer", input: long, limit: 100, expected: long, err: nil},
		{name: "line exactly at the limit", input: "abcd\n", limit: 5, expected: "abcd\n", err: nil},
		{name: "line one past the limit", input: "abcd\n", limit: 4, expected: "", err: errResponseTooLarge},
		{name: "long line past the limit", input: long, limit: 20, expected: "", err: errResponseTooLarge},
		{name: "missing newline", input: "abc", limit: 10, expected: "", err: io.EOF},
		{name: "empty input", input: "", limit: 10, expected: "", err: io.EOF},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			reader := bufio.NewReaderSize(strings.NewReader(testCase.input), 16)
			actual, err := readLine(reader, testCase.limit)
			if testCase.err != nil {
				require.ErrorIs(t, err, testCase.err)
				assert.Nil(t, actual)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, string(actual))
		})
	}
}

func TestReadLineTooLargeMessage(t *testing.T) {
	t.Parallel()

	_, err := readLine(bufio.NewReader(strings.NewReader("abcdef\n")), 3)
	require.ErrorIs(t, err, errResponseTooLarge)
	assert.Contains(t, err.Error(), "more than 3 bytes")
}

func TestAskDecodesResponse(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, answeringScript))
	for range 2 {
		response, err := oracle.Ask(t.Context(), emptyRequest())
		require.NoError(t, err)
		assert.Equal(t, "f", response.Fatal)
		assert.True(t, response.AllowABI)
		assert.Equal(t, []Error{{File: "a.s", Stage: "parse", Message: "m", Line: 3}}, response.Errors)
	}
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestAskCancelledBeforeTurn(t *testing.T) {
	t.Parallel()

	oracle := &Oracle{stdin: nil, stdout: nil, command: nil, turn: make(chan struct{}, 1), binary: ""}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := oracle.Ask(ctx, emptyRequest())
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, context.Canceled)
}

func TestAskWithAnEndedContextLeavesTheProcessRunning(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, answeringScript))
	first := oracle.command
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 20 {
		_, err := oracle.Ask(ctx, emptyRequest())
		require.ErrorIs(t, err, errOracle)
		require.ErrorIs(t, err, context.Canceled)
		assert.Contains(t, err.Error(), "request cancelled")
		assert.NotContains(t, err.Error(), "process ended")
	}
	assert.Same(t, first, oracle.command, "a request that never started leaves the process alone")
	response, err := oracle.Ask(t.Context(), emptyRequest())
	require.NoError(t, err)
	assert.Equal(t, "f", response.Fatal)
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestAskTimesOutAndRestarts(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, silentScript))
	first := oracle.command
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := oracle.Ask(ctx, emptyRequest())
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "request cancelled")
	assert.NotContains(t, err.Error(), "process ended")
	assert.NotSame(t, first, oracle.command, "an abandoned request replaces the process")
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestAskRestartsAfterProcessExit(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, answerOnceScript))
	response, err := oracle.Ask(t.Context(), emptyRequest())
	require.NoError(t, err)
	assert.Equal(t, "p", response.Panic)

	first := oracle.command
	_, err = oracle.Ask(t.Context(), emptyRequest())
	require.ErrorIs(t, err, errOracle)
	assert.Contains(t, err.Error(), "process ended")
	assert.NotSame(t, first, oracle.command)

	response, err = oracle.Ask(t.Context(), emptyRequest())
	require.NoError(t, err)
	assert.Equal(t, "p", response.Panic)
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestAskRestartFailure(t *testing.T) {
	t.Parallel()

	script := writeScript(t, answerOnceScript)
	oracle := startFake(t, script)
	_, err := oracle.Ask(t.Context(), emptyRequest())
	require.NoError(t, err)
	require.NoError(t, os.Remove(script))

	_, err = oracle.Ask(t.Context(), emptyRequest())
	require.ErrorIs(t, err, errOracle)
	assert.Contains(t, err.Error(), "restart: ")
}

func TestAskRejectsMalformedResponse(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, garbageScript))
	first := oracle.command
	_, err := oracle.Ask(t.Context(), emptyRequest())
	require.ErrorIs(t, err, errOracle)
	assert.NotContains(t, err.Error(), "process ended")
	assert.Same(t, first, oracle.command)
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestCloseCancelledKillsProcess(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, silentScript))
	<-oracle.turn
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := oracle.Close(ctx)
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, context.Canceled)
	waitError := oracle.command.Wait()
	var exitError *exec.ExitError
	require.ErrorAs(t, waitError, &exitError)
	assert.False(t, exitError.Exited(), "the process was killed")
	assert.True(t, oracle.isClosed())
}

func TestAskReportsStderrWhenTheProcessDies(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, dyingScript))
	_, err := oracle.Ask(t.Context(), emptyRequest())
	require.ErrorIs(t, err, errOracle)
	assert.Contains(t, err.Error(), "process ended")
	assert.Contains(t, err.Error(), "oracle exploded")
	var exitError *exec.ExitError
	require.ErrorAs(t, oracle.Close(closeContext(t)), &exitError, "the replacement process exits with its status once stdin closes")
}

func TestAskAfterCloseFails(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, answeringScript))
	require.NoError(t, oracle.Close(closeContext(t)))
	require.NoError(t, oracle.Close(closeContext(t)), "Close is idempotent")
	_, err := oracle.Ask(t.Context(), emptyRequest())
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, errClosed)
}

func TestRestartRefusesOnceClosed(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, silentScript))
	<-oracle.turn
	oracle.processMu.Lock()
	oracle.closed = true
	oracle.processMu.Unlock()
	err := oracle.restart(io.EOF)
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, errClosed)
	assert.Nil(t, oracle.command, "no process starts after Close")
	oracle.turn <- struct{}{}
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestCloseKillsAProcessThatDoesNotExit(t *testing.T) {
	t.Parallel()

	oracle := startFake(t, writeScript(t, stubbornScript))
	ctx, cancel := context.WithTimeoutCause(t.Context(), 100*time.Millisecond, errClosed)
	defer cancel()
	err := oracle.Close(ctx)
	require.ErrorIs(t, err, errOracle)
	require.ErrorIs(t, err, errClosed)
	assert.Nil(t, oracle.command)
}

func TestCloseNil(t *testing.T) {
	t.Parallel()

	var oracle *Oracle
	require.NoError(t, oracle.Close(closeContext(t)))
}

func TestStartMissingBinary(t *testing.T) {
	t.Parallel()

	oracle := &Oracle{stdin: nil, stdout: nil, command: nil, turn: make(chan struct{}, 1), binary: filepath.Join(t.TempDir(), "absent")}
	err := oracle.start()
	require.ErrorIs(t, err, errOracle)
	assert.Nil(t, oracle.command)
}
