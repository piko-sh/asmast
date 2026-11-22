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
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
)

var (
	// errUsage reports a command line mistake.
	errUsage = errors.New("usage: asmast parse|check|fmt|functions|tokens|parity [flags] files")

	// errFailed marks problems the command has already reported.
	errFailed = errors.New("asmast: problems found")

	// errFlags marks a flag error already reported by the flag parser.
	errFlags = fmt.Errorf("%w: invalid flags", errUsage)
)

// multiFlag collects a repeated string flag.
type multiFlag []string

// String joins repeated flag values with commas.
//
// Returns string which contains the values in argument order.
func (m *multiFlag) String() string {
	return strings.Join(*m, ",")
}

// Set appends a value.
//
// Takes value (string) which supplies the next flag argument.
//
// Returns error which is always nil.
func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

// main runs the requested command and cancels it on interrupt.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(exitCode(err, os.Stderr))
}

// exitCode prints unreported errors and selects the process exit status.
//
// Takes err (error) which is the command's result.
// Takes stderr (io.Writer) which receives the error.
//
// Returns int which is 0 on success, 1 for reported problems and 2 for other failures.
func exitCode(err error, stderr io.Writer) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errFailed):
		return 1
	case errors.Is(err, errFlags):
		return 2
	default:
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
}

// run dispatches a command.
//
// Takes arguments ([]string) which are the command line arguments.
// Takes stdout (io.Writer) which receives output.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error when the command fails.
func run(ctx context.Context, arguments []string, stdout, stderr io.Writer) error {
	if len(arguments) == 0 {
		return errUsage
	}
	command, rest := arguments[0], arguments[1:]
	if command == "-h" || command == "-help" || command == "--help" {
		_, _ = fmt.Fprintln(stderr, errUsage.Error())
		return nil
	}
	switch command {
	case "parse", "check", "fmt", "functions", "tokens", "parity":
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
	settings := newSettings(command, stderr)
	if err := settings.flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("%w: %w", errFlags, err)
	}
	files := settings.flags.Args()
	if len(files) == 0 {
		return fmt.Errorf("%w: no files", errUsage)
	}
	switch command {
	case "parse":
		return settings.parse(ctx, files, stdout, stderr)
	case "check":
		return settings.check(ctx, files, stderr)
	case "fmt":
		return settings.format(ctx, files, stdout, stderr)
	case "functions":
		return settings.functions(ctx, files, stdout, stderr)
	case "tokens":
		return settings.tokens(ctx, files, stdout, stderr)
	default:
		return settings.parity(ctx, files, stdout, stderr)
	}
}
