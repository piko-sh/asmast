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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	// maximumResponseBytes caps one oracle response.
	maximumResponseBytes = 256 << 20

	// readBufferBytes is the size of the response reader's buffer.
	readBufferBytes = 1 << 20

	// processWaitDelay bounds the wait for the process's pipes after it exits.
	processWaitDelay = 10 * time.Second
)

var (
	// errOracle is returned when the oracle process fails or a request to it is cancelled.
	errOracle = errors.New("goasm: oracle failed")

	// errResponseTooLarge is returned when an oracle response exceeds the size limit.
	errResponseTooLarge = errors.New("goasm: oracle response exceeds the size limit")

	// errClosed is returned by requests to a closed oracle.
	errClosed = errors.New("goasm: oracle closed")
)

// Request asks the oracle to read one file as the Go assembler would.
type Request struct {
	// Mode is "parse" for errors and statements, or "tokens" for the preprocessed token
	// stream.
	Mode string `json:"mode"`

	// GOARCH selects the architecture.
	GOARCH string `json:"goarch"`

	// File is the path of the file to read.
	File string `json:"file"`

	// PkgPath is the -p import path, which decides the prefix of symbols written with a
	// leading middle dot (U+00B7) and whether ABI selectors are allowed.
	PkgPath string `json:"pkgpath"`

	// Defines holds -D flags.
	Defines []string `json:"defines"`

	// Includes holds -I directories.
	Includes []string `json:"includes"`

	// Shared selects -shared.
	Shared bool `json:"shared"`

	// Dynlink selects -dynlink.
	Dynlink bool `json:"dynlink"`
}

// Error is one error the Go assembler reported.
type Error struct {
	// File is the reported file name.
	File string `json:"file"`

	// Stage identifies the operation that reported the error. Possible stages are parse,
	// operand, pseudo, suffix, label and instruction.
	Stage string `json:"stage"`

	// Message is the message without the file and line prefix.
	Message string `json:"message"`

	// Line is the reported line.
	Line int `json:"line"`
}

// Statement is one statement the Go assembler read.
type Statement struct {
	// File is the reported file name.
	File string `json:"file"`

	// Word is the instruction or pseudo-instruction word.
	Word string `json:"word"`

	// Cond is the suffix, including leading dots.
	Cond string `json:"cond"`

	// Prog is unused and reserved.
	Prog string `json:"prog"`

	// Operands holds obj.Dconv renderings for instructions without operand errors.
	Operands []string `json:"operands"`

	// Tokens holds each operand's tokens.
	Tokens [][]string `json:"tokens"`

	// Labels holds the labels pending before the statement.
	Labels []string `json:"labels"`

	// Line is the reported line.
	Line int `json:"line"`

	// Pseudo is true for TEXT, DATA, GLOBL, PCDATA, FUNCDATA and PCALIGN.
	Pseudo bool `json:"pseudo"`

	// Jump is true for a jump instruction.
	Jump bool `json:"jump"`

	// Appended reports whether the assembler emitted the statement. Labels remain pending
	// when the assembler rejects an instruction.
	Appended bool `json:"appended"`
}

// Token is one token of the preprocessed stream.
type Token struct {
	// Kind is the Go assembler's ScanToken description.
	Kind string `json:"kind"`

	// Text is the token text.
	Text string `json:"text"`

	// File is the reported file name.
	File string `json:"file"`

	// Line is the reported line.
	Line int `json:"line"`
}

// Response is the oracle's answer.
type Response struct {
	// Fatal is the preprocessor's fatal error, if any.
	Fatal string `json:"fatal"`

	// Panic is set when the Go assembler panicked.
	Panic string `json:"panic"`

	// Errors holds the errors in report order.
	Errors []Error `json:"errors"`

	// Statements holds the statements in order.
	Statements []Statement `json:"statements"`

	// Tokens holds the preprocessed tokens in "tokens" mode.
	Tokens []Token `json:"tokens"`

	// AllowABI reports whether the package may use ABI selectors.
	AllowABI bool `json:"allowabi"`
}

// Oracle serialises concurrent requests to a Go assembler process.
type Oracle struct {
	// stdin writes requests.
	stdin io.WriteCloser

	// stdout reads responses.
	stdout *bufio.Reader

	// command is the running process, guarded by processMu for asynchronous kills.
	command *exec.Cmd

	// stderr keeps the end of the running process's standard error, guarded by processMu.
	stderr *Tail

	// turn holds one token, taken by the request being served.
	turn chan struct{}

	// binary is the oracle binary path.
	binary string

	// processMu guards command, stderr and closed.
	processMu sync.Mutex

	// closed prevents new requests and restarts once Close begins.
	closed bool
}

// exchange is the outcome of one request and response.
type exchange struct {
	// err is the failure, if any.
	err error

	// line is the response line.
	line []byte
}

// Ask sends one request and waits for its response.
//
// Cancellation before a request starts sends nothing. A failed exchange or cancellation
// during the exchange triggers a restart unless the oracle has closed.
//
// Takes request (Request) which is the request to send.
//
// Returns Response which is the oracle's answer.
// Returns error when the oracle is closed, the exchange fails or the response is invalid.
// Cancellation wraps the context cause.
//
// Concurrency: Ask serves one request at a time. On cancellation during an exchange, Ask
// kills the process to unblock the read and waits for the exchange to finish.
func (o *Oracle) Ask(ctx context.Context, request Request) (Response, error) {
	var response Response
	encoded, err := json.Marshal(request)
	if err != nil {
		return response, fmt.Errorf(wrapFormat, errOracle, err)
	}
	if ctx.Err() != nil {
		return response, cancelledRequest(ctx)
	}
	select {
	case <-ctx.Done():
		return response, cancelledRequest(ctx)
	case <-o.turn:
	}
	defer func() { o.turn <- struct{}{} }()
	if ctx.Err() != nil {
		return response, cancelledRequest(ctx)
	}
	if o.isClosed() {
		return response, fmt.Errorf(wrapFormat, errOracle, errClosed)
	}
	if o.stdin == nil {
		if err := o.start(); err != nil {
			return response, err
		}
	}
	stdin := o.stdin
	stdout := o.stdout
	result := make(chan exchange, 1)
	go func() {
		result <- roundTrip(stdin, stdout, encoded)
	}()
	var outcome exchange
	select {
	case outcome = <-result:
	case <-ctx.Done():
		killError := o.killCurrent()
		<-result
		_, replaceError := o.replace()
		return response, errors.Join(cancelledRequest(ctx), killError, replaceError)
	}
	if outcome.err != nil {
		return response, o.restart(outcome.err)
	}
	if err := json.Unmarshal(outcome.line, &response); err != nil {
		return response, fmt.Errorf(wrapFormat, errOracle, err)
	}
	return response, nil
}

// Close rejects new requests and waits for the active request and process to finish.
// Repeated calls and calls on a nil oracle are safe.
//
// If cancellation interrupts the wait, Close tries to kill the process.
//
// Returns error when the process does not exit cleanly or ctx ends first.
//
// Concurrency: Close may run concurrently with Ask or another Close.
func (o *Oracle) Close(ctx context.Context) error {
	if o == nil {
		return nil
	}
	o.processMu.Lock()
	o.closed = true
	o.processMu.Unlock()
	select {
	case <-o.turn:
	default:
		select {
		case <-o.turn:
		case <-ctx.Done():
			return errors.Join(fmt.Errorf(wrapFormat, errOracle, context.Cause(ctx)), o.killCurrent())
		}
	}
	defer func() { o.turn <- struct{}{} }()
	o.processMu.Lock()
	command := o.command
	o.command = nil
	o.stderr = nil
	o.processMu.Unlock()
	stdin := o.stdin
	o.stdin = nil
	o.stdout = nil
	if command == nil {
		return nil
	}
	return errors.Join(stdin.Close(), waitOrKill(ctx, command))
}

// isClosed reports whether Close has been called.
//
// Returns bool which is true once Close has been called.
//
// Concurrency: Safe for concurrent use.
func (o *Oracle) isClosed() bool {
	o.processMu.Lock()
	defer o.processMu.Unlock()
	return o.closed
}

// killCurrent kills the active oracle process if one is running.
//
// Returns error from Process.Kill, or nil when no process is running.
//
// Concurrency: A caller can kill the process while another goroutine holds the turn
// token.
func (o *Oracle) killCurrent() error {
	o.processMu.Lock()
	command := o.command
	o.processMu.Unlock()
	return kill(command)
}

// start launches the oracle process, unless the oracle is closed.
//
// Returns error when the process cannot start or the oracle is closed.
//
// Concurrency: The caller must hold the turn token once the oracle is shared. A
// concurrent Close prevents publication of a new process.
func (o *Oracle) start() error {
	command := Command(context.Background(), o.binary)
	stdin, err := command.StdinPipe()
	if err != nil {
		return fmt.Errorf(wrapFormat, errOracle, err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf(wrapFormat, errOracle, err)
	}
	stderr := NewTail(stderrTailBytes)
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return fmt.Errorf(wrapFormat, errOracle, err)
	}
	o.processMu.Lock()
	closed := o.closed
	if !closed {
		o.command = command
		o.stderr = stderr
	}
	o.processMu.Unlock()
	if closed {
		return errors.Join(fmt.Errorf(wrapFormat, errOracle, errClosed), stop(command))
	}
	o.stdin = stdin
	o.stdout = bufio.NewReaderSize(stdout, readBufferBytes)
	return nil
}

// restart replaces a dead process and reports the failure that ended it, with the end of
// the process's standard error.
//
// A closed oracle is not restarted. The caller holds the turn token.
//
// Takes cause (error) which is the failure seen.
//
// Returns error which wraps the failure, joined with any failure to replace the process.
func (o *Oracle) restart(cause error) error {
	detail, replaceError := o.replace()
	return errors.Join(fmt.Errorf("%w: process ended: %w%s", errOracle, cause, detail), replaceError)
}

// replace stops the current process and starts a fresh one, unless the oracle is closed.
//
// Returns string which describes the end of the stopped process's standard error for a
// message, or "" when it wrote nothing.
// Returns error when the stopped process cannot be reaped or the fresh one cannot start.
//
// Concurrency: The caller must hold the turn token. Close can prevent a restart.
func (o *Oracle) replace() (string, error) {
	o.processMu.Lock()
	command := o.command
	stderr := o.stderr
	o.command = nil
	o.stderr = nil
	o.processMu.Unlock()
	o.stdin = nil
	o.stdout = nil
	stopError := stop(command)
	detail := ""
	if stderr != nil {
		if text := strings.TrimSpace(stderr.String()); text != "" {
			detail = fmt.Sprintf(" (stderr: %q)", text)
		}
	}
	if err := o.start(); err != nil {
		return detail, errors.Join(stopError, fmt.Errorf("restart: %w", err))
	}
	return detail, stopError
}

// StartOracle builds and starts the reference assembler. Call Close to release the
// process.
//
// Returns *Oracle which serves requests.
// Returns error when toolchain detection, compilation or startup fails.
func StartOracle(ctx context.Context) (*Oracle, error) {
	toolchain, err := Detect(ctx)
	if err != nil {
		return nil, err
	}
	binary, err := toolchain.build(ctx, "asmast-oracle", []overlayFile{
		{template: "oracle_asm.go.txt", target: "cmd/asm/internal/asm/zz_asmast_oracle.go"},
		{template: "oracle_lex.go.txt", target: "cmd/asm/internal/lex/zz_asmast_oracle.go"},
		{template: "oracle_main.go.txt", target: "cmd/asm/internal/asmastoracle/main.go"},
	}, "cmd/asm/internal/asmastoracle")
	if err != nil {
		return nil, err
	}
	oracle := &Oracle{
		stdin:     nil,
		stdout:    nil,
		command:   nil,
		stderr:    nil,
		turn:      make(chan struct{}, 1),
		binary:    binary,
		processMu: sync.Mutex{},
		closed:    false,
	}
	if err := ctx.Err(); err != nil {
		return nil, cancelledRequest(ctx)
	}
	if err := oracle.start(); err != nil {
		return nil, err
	}
	oracle.turn <- struct{}{}
	return oracle, nil
}

// kill kills a process that may already have exited.
//
// Takes command (*exec.Cmd) which is the process, possibly nil or never started.
//
// Returns error when the kill fails for a reason other than prior process exit.
func kill(command *exec.Cmd) error {
	if command == nil || command.Process == nil {
		return nil
	}
	if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf(wrapFormat, errOracle, err)
	}
	return nil
}

// waitOrKill waits for a process to exit, killing it when ctx ends first.
//
// Takes command (*exec.Cmd) which is the started process.
//
// Returns error when the process does not exit cleanly or ctx ends first.
//
// Concurrency: waitOrKill waits for the result of command.Wait even after cancellation.
func waitOrKill(ctx context.Context, command *exec.Cmd) error {
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	select {
	case err := <-exited:
		return err
	case <-ctx.Done():
		killError := kill(command)
		return errors.Join(fmt.Errorf(wrapFormat, errOracle, context.Cause(ctx)), killError, <-exited)
	}
}

// stop kills a process and reaps it. An exit status after the kill is expected and not
// reported.
//
// Takes command (*exec.Cmd) which is the process, possibly nil.
//
// Returns error when the process cannot be killed or reaped.
func stop(command *exec.Cmd) error {
	if command == nil {
		return nil
	}
	killError := kill(command)
	var exitError *exec.ExitError
	if err := command.Wait(); err != nil && !errors.As(err, &exitError) {
		return errors.Join(killError, fmt.Errorf(wrapFormat, errOracle, err))
	}
	return killError
}

// roundTrip writes one request and reads one response line.
//
// Takes stdin (io.Writer) which receives the request.
// Takes stdout (*bufio.Reader) which yields the response.
// Takes encoded ([]byte) which is the request.
//
// Returns exchange which holds the response line or the failure.
func roundTrip(stdin io.Writer, stdout *bufio.Reader, encoded []byte) exchange {
	if _, err := stdin.Write(append(encoded, '\n')); err != nil {
		return exchange{err: err, line: nil}
	}
	line, err := readLine(stdout, maximumResponseBytes)
	return exchange{err: err, line: line}
}

// cancelledRequest distinguishes cancellation from process failure.
//
// Returns error which wraps errOracle and the cause of ctx.
func cancelledRequest(ctx context.Context) error {
	return fmt.Errorf("%w: request cancelled: %w", errOracle, context.Cause(ctx))
}

// readLine reads one newline-terminated line of at most limit bytes.
//
// Takes reader (*bufio.Reader) which is the source.
// Takes limit (int) which caps the line length.
//
// Returns []byte which is the line, including its newline.
// Returns error which wraps errResponseTooLarge if the line exceeds limit. That check
// takes precedence over a read error.
func readLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > limit {
			return nil, fmt.Errorf("%w: more than %d bytes", errResponseTooLarge, limit)
		}
		switch {
		case err == nil:
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, err
		}
	}
}
