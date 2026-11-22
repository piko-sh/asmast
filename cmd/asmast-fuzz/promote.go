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
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"piko.sh/asmast/cmd/asmast-fuzz/internal/fuzz"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/snippets"
)

const (
	// promoteSnippet writes the finding as a new snippet directory.
	promoteSnippet = "snippet"

	// promoteTable prints the finding as a table row to paste into a test.
	promoteTable = "table"

	// knownBugFormat explains a promoted finding that is not yet fixed.
	knownBugFormat = "fuzz finding not yet fixed: %s"
)

// runTriage lists groups by decreasing size and prints each group's shortest finding.
//
// Takes arguments ([]string) which are the flags after "triage".
// Takes output (io.Writer) which receives the report.
// Takes errorOutput (io.Writer) which receives flag errors and usage.
//
// Returns error which wraps errFlags for invalid flags or errUsage for a missing
// directory setting, or reports a read failure.
func runTriage(arguments []string, output, errorOutput io.Writer) error {
	flags := flag.NewFlagSet("asmast-fuzz triage", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	directory := flags.String("out", defaultFindingsDirectory(), findingsUsage)
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if *directory == "" {
		return errNoFindingsDirectory
	}
	groups, err := fuzz.Triage(*directory)
	if err != nil {
		return err
	}
	for _, group := range groups {
		shortest := group.Findings[0]
		_, _ = fmt.Fprintf(output, "%d  %s\n    %s\n", len(group.Findings), group.Signature, shortest.Path)
	}
	_, _ = fmt.Fprintf(output, "%d groups\n", len(groups))
	return nil
}

// runPromote creates a snippet or prints a test table row for a saved finding.
//
// Takes arguments ([]string) which are the flags and the finding's path after "promote".
// Takes output (io.Writer) which receives the new snippet's name or the table row.
// Takes errorOutput (io.Writer) which receives flag errors and usage.
//
// Returns error which wraps errFlags or errUsage for invalid arguments or reports a
// failure to read or promote the finding.
func runPromote(ctx context.Context, arguments []string, output, errorOutput io.Writer) error {
	flags := flag.NewFlagSet("asmast-fuzz promote", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	form := flags.String("as", promoteSnippet, "snippet or table")
	slug := flags.String("slug", "", "behaviour in lower-case words joined by '_', such as operand_arm64_list_renders_empty")
	description := flags.String("description", "", "the behaviour the case pins, as a sentence")
	suite := flags.String("suite", defaultSuiteDirectory(), "snippet suite directory; defaults to internal/snippets/testdata in the module")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if flags.NArg() != 1 || *slug == "" {
		return fmt.Errorf("%w: promote needs -slug and exactly one finding .s file", errUsage)
	}
	if *form != promoteSnippet && *form != promoteTable {
		return fmt.Errorf("%w: -as must be %s or %s", errUsage, promoteSnippet, promoteTable)
	}
	saved, err := fuzz.ReadSaved(flags.Arg(0))
	if err != nil {
		return err
	}
	if *form == promoteTable {
		return printTableRow(ctx, output, *slug, saved)
	}
	return writeSnippet(output, *suite, *slug, *description, saved)
}

// writeSnippet creates a snippet and prints its directory. The first recorded mismatch
// marks the snippet as a known bug.
//
// Takes output (io.Writer) which receives the new snippet's directory.
// Takes suite (string) which is the snippet suite directory, "" when unknown.
// Takes slug (string) which names the behaviour.
// Takes description (string) which states the behaviour as a sentence.
// Takes saved (fuzz.Saved) which is the finding.
//
// Returns error which wraps errUsage for a missing description or suite or reports a
// creation failure.
func writeSnippet(output io.Writer, suite, slug, description string, saved fuzz.Saved) error {
	if description == "" {
		return fmt.Errorf("%w: a snippet needs -description", errUsage)
	}
	if suite == "" {
		return fmt.Errorf("%w: -suite is required outside the asmast module", errUsage)
	}
	spec := snippets.Spec{Description: description, GOARCH: saved.GOARCH, Origin: "differential fuzzer, " + saved.GOARCH + " seed " + saved.Seed, KnownBug: ""}
	if len(saved.Mismatches) > 0 {
		spec.KnownBug = fmt.Sprintf(knownBugFormat, saved.Mismatches[0])
	}
	name, err := snippets.Create(suite, slug, spec, saved.Source)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(output, filepath.Join(suite, name))
	return nil
}

// printTableRow prints a test case with the rendered parse as its expected output.
//
// Takes output (io.Writer) which receives the row.
// Takes slug (string) which names the row.
// Takes saved (fuzz.Saved) which is the finding.
//
// Returns error when the finding cannot be parsed or rendered.
func printTableRow(ctx context.Context, output io.Writer, slug string, saved fuzz.Saved) error {
	snippet := snippets.Snippet{
		Name:     slug,
		Path:     saved.Path,
		Spec:     snippets.Spec{Description: "", GOARCH: saved.GOARCH, Origin: "", KnownBug: ""},
		Input:    saved.Source,
		Expected: nil,
	}
	file, err := snippet.Parse(ctx, saved.Source)
	if err != nil {
		return err
	}
	rendering, err := snippets.Render(file)
	if err != nil {
		return err
	}
	_, _ = io.WriteString(output, tableRow(slug, saved, rendering))
	return nil
}

// tableRow formats a finding as a row for a table-driven test.
//
// Takes slug (string) which names the row.
// Takes saved (fuzz.Saved) which is the finding.
// Takes rendering (string) which is the snippet rendering of the finding's parse.
//
// Returns string which is the row, ending in a newline.
func tableRow(slug string, saved fuzz.Saved, rendering string) string {
	return fmt.Sprintf("{\n\tname:   %s,\n\tgoarch: %s,\n\tsource: %s,\n\twant:   %s,\n},\n",
		strconv.Quote(slug), strconv.Quote(saved.GOARCH), goLiteral(string(saved.Source)), goLiteral(rendering))
}

// goLiteral quotes text as a raw Go string unless the text contains a backquote.
//
// Takes text (string) which supplies the literal's contents.
//
// Returns string which is the literal.
func goLiteral(text string) string {
	if strings.Contains(text, "`") {
		return strconv.Quote(text)
	}
	return "`" + text + "`"
}

// defaultSuiteDirectory finds internal/snippets/testdata in the enclosing module.
//
// Returns string which holds the suite path or is empty when -suite is required.
func defaultSuiteDirectory() string {
	root, err := corpus.ModuleRoot()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "internal", "snippets", "testdata")
}
