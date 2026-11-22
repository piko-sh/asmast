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

package corpus

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"piko.sh/asmast"
	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/internal/conformance"
	"piko.sh/asmast/internal/goasm"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/printer"
	"piko.sh/asmast/token"
	"piko.sh/safedisk"
)

const (
	// maximumOperandMismatches caps the operand disagreements reported per file.
	maximumOperandMismatches = 5

	// KindOraclePanic is the Mismatch kind reported when the Go assembler panicked on the
	// source.
	KindOraclePanic = "oracle panic"
)

var (
	// inScope lists the oracle stages asmast must reproduce.
	inScope = map[string]bool{"parse": true, "operand": true, "pseudo": true, "suffix": true, "label": true}
)

// Environment supplies the reference assembler and its include paths.
type Environment struct {
	// Oracle is the running Go assembler oracle.
	Oracle *goasm.Oracle

	// IncludeDirectories lists the object directory with an empty go_asm.h followed by
	// GOROOT/pkg/include.
	IncludeDirectories []string
}

// Mismatch is one disagreement between asmast and the Go assembler.
type Mismatch struct {
	// Kind classifies the disagreement.
	Kind string

	// Detail describes the disagreement.
	Detail string

	// Line is the line it concerns, zero when not line-specific.
	Line int
}

// String formats the mismatch.
//
// Returns string which is the formatted mismatch.
func (m Mismatch) String() string {
	if m.Line > 0 {
		return fmt.Sprintf("line %d: %s: %s", m.Line, m.Kind, m.Detail)
	}
	return fmt.Sprintf("%s: %s", m.Kind, m.Detail)
}

// Result is the outcome of comparing one case.
type Result struct {
	// File is asmast's parse.
	File *ast.File

	// Mismatches holds the disagreements.
	Mismatches []Mismatch

	// Statements counts the statements the Go assembler read.
	Statements int

	// OracleErrors counts the Go assembler's errors.
	OracleErrors int

	// Operands counts the operands compared.
	Operands int
}

// errorKey identifies an error by file base name and line. Base names are used because
// bundled headers such as textflag.h carry their logical name in asmast while the Go
// oracle reports the full GOROOT/pkg/include path.
type errorKey struct {
	// file is the file's base name.
	file string

	// line is the line.
	line int
}

// errorComparison gathers the errors of both sides by line.
type errorComparison struct {
	// theirs maps lines to the Go assembler's in-scope errors.
	theirs map[errorKey]goasm.Error

	// tolerated holds lines where asmast may report an error the Go assembler does not.
	tolerated map[errorKey]bool

	// ours maps lines to asmast's errors.
	ours map[errorKey]diag.Diagnostic

	// theirLabels holds the Go assembler's label errors.
	theirLabels []string

	// ourLabels holds asmast's label errors.
	ourLabels []string

	// rejected is true when the Go assembler rejected an instruction's form.
	rejected bool
}

// newErrorComparison gathers the Go assembler's errors.
//
// Takes response (goasm.Response) which is the oracle's answer.
//
// Returns *errorComparison which groups assembler errors by line and kind.
func newErrorComparison(response goasm.Response) *errorComparison {
	comparison := &errorComparison{
		theirs:      map[errorKey]goasm.Error{},
		tolerated:   map[errorKey]bool{},
		ours:        map[errorKey]diag.Diagnostic{},
		theirLabels: nil,
		ourLabels:   nil,
		rejected:    instructionRejected(response),
	}
	for _, reported := range response.Errors {
		key := errorKey{file: filepath.Base(reported.File), line: reported.Line}
		switch {
		case reported.Stage == "label":
			comparison.theirLabels = append(comparison.theirLabels, reported.Message)
			if comparison.rejected {
				comparison.tolerated[key] = true
			}
		case inScope[reported.Stage]:
			comparison.theirs[key] = reported
		default:
			comparison.tolerated[key] = true
		}
	}
	return comparison
}

// collectOurs gathers asmast's errors.
//
// Takes file (*ast.File) which is asmast's parse.
func (c *errorComparison) collectOurs(file *ast.File) {
	for _, diagnostic := range file.Diagnostics {
		if diagnostic.Severity != diag.SeverityError || diagnostic.Stage == diag.StagePreprocess {
			continue
		}
		position := diagnostic.Location.Start()
		key := errorKey{file: filepath.Base(position.Filename), line: position.Line}
		if diagnostic.Stage != diag.StageResolve {
			c.ours[key] = diagnostic
			continue
		}
		c.ourLabels = append(c.ourLabels, diagnostic.Message)
		if c.rejected {
			delete(c.theirs, key)
		}
	}
}

// lineMismatches reports the lines where one side has an error and the other does not,
// ordered by line, then kind, then detail.
//
// Returns []Mismatch which holds the disagreements.
func (c *errorComparison) lineMismatches() []Mismatch {
	var mismatches []Mismatch
	for key, reported := range c.theirs {
		if _, ok := c.ours[key]; !ok {
			mismatches = append(mismatches, Mismatch{Kind: "missing error", Detail: fmt.Sprintf("%s [%s] %s", key.file, reported.Stage, reported.Message), Line: key.line})
		}
	}
	for key, diagnostic := range c.ours {
		if _, ok := c.theirs[key]; ok || c.tolerated[key] {
			continue
		}
		mismatches = append(mismatches, Mismatch{Kind: "extra error", Detail: fmt.Sprintf("%s [%s] %s", key.file, diagnostic.Stage, diagnostic.Message), Line: key.line})
	}
	slices.SortFunc(mismatches, func(left, right Mismatch) int {
		return cmp.Or(cmp.Compare(left.Line, right.Line), cmp.Compare(left.Kind, right.Kind), cmp.Compare(left.Detail, right.Detail))
	})
	return mismatches
}

// Compare checks asmast against the Go assembler.
//
// An assembler panic counts as a mismatch. A panic or fatal preprocessor error skips
// token comparison.
//
// Takes environment (Environment) which holds the oracle.
// Takes current (Case) which is the case.
//
// Returns Result which holds the parse and comparisons completed before any failure.
// Returns error when reading, parsing or querying the oracle fails. Cancellation wraps
// the context cause.
func Compare(ctx context.Context, environment Environment, current Case) (Result, error) {
	var result Result
	if err := ctx.Err(); err != nil {
		return result, fmt.Errorf(wrapFormat, context.Cause(ctx))
	}
	content, err := readCorpusFile(current.Path)
	if err != nil {
		return result, err
	}
	file, err := Parse(ctx, current, content)
	if err != nil {
		return result, err
	}
	result.File = file
	request := goasm.Request{
		Mode:     "parse",
		GOARCH:   current.GOARCH,
		File:     current.Path,
		PkgPath:  current.PackagePath,
		Defines:  current.Defines,
		Includes: includeDirectories(environment, current),
		Shared:   false,
		Dynlink:  current.Dynlink,
	}
	response, err := environment.Oracle.Ask(ctx, request)
	if err != nil {
		return result, fmt.Errorf("corpus: %s: %w", current.Name, err)
	}
	result.Statements = len(response.Statements)
	result.OracleErrors = len(response.Errors)
	if response.Panic != "" {
		result.Mismatches = append(result.Mismatches, Mismatch{Kind: KindOraclePanic, Detail: firstLine(response.Panic), Line: 0})
	}
	result.Mismatches = append(result.Mismatches, compareFatal(file, response)...)
	result.Mismatches = append(result.Mismatches, compareErrors(file, response)...)
	structureMismatches, checked, err := compareStructure(ctx, current, file, response)
	if err != nil {
		return result, err
	}
	result.Mismatches = append(result.Mismatches, structureMismatches...)
	result.Operands = checked
	if response.Fatal != "" || response.Panic != "" {
		return result, nil
	}
	request.Mode = "tokens"
	tokens, err := environment.Oracle.Ask(ctx, request)
	if err != nil {
		return result, fmt.Errorf("corpus: %s: %w", current.Name, err)
	}
	result.Mismatches = append(result.Mismatches, compareTokens(file, tokens)...)
	return result, nil
}

// Parse applies the case settings to the source.
//
// Includes can read host files unless an option replaces the opener. A configured object
// directory always supplies go_asm.h from disk.
//
// Takes current (Case) which is the case.
// Takes content ([]byte) which is the file's content.
// Takes extra (...asmast.Option) which overrides the case settings.
//
// Returns *ast.File which is the parse.
// Returns error when the header cannot be read, options are invalid or parsing is
// cancelled.
func Parse(ctx context.Context, current Case, content []byte, extra ...asmast.Option) (*ast.File, error) {
	options := []asmast.Option{
		asmast.WithOpener(preprocess.OSOpener{}),
		asmast.WithGOOS(current.GOOS),
		asmast.WithGOARCH(current.GOARCH),
		asmast.WithPackagePath(current.PackagePath),
		asmast.WithoutEnvironmentDefines(),
		asmast.WithDefines(current.Defines...),
	}
	if current.Dynlink {
		options = append(options, asmast.WithDynlink())
	}
	if len(current.IncludeDirectories) > 0 {
		options = append(options, asmast.WithIncludeDirectories(current.IncludeDirectories...))
	}
	if current.ObjectDirectory != "" {
		header, err := readHeader(current.ObjectDirectory)
		if err != nil {
			return nil, err
		}
		options = append(options, asmast.WithGoAsmHeader(header))
	}
	file, err := asmast.ParseFile(ctx, current.Path, content, append(options, extra...)...)
	if err != nil {
		return nil, fmt.Errorf("corpus: %s: %w", current.Name, err)
	}
	return file, nil
}

// compareStructure checks that asmast's parse conforms and that its operands match the Go
// assembler's, under the case's architecture.
//
// Takes current (Case) which is the case.
// Takes file (*ast.File) which is asmast's parse.
// Takes response (goasm.Response) which is the oracle's answer.
//
// Returns []Mismatch which holds the disagreements.
// Returns int which counts the operands compared.
// Returns error which wraps the cancellation cause if the conformance check is
// interrupted.
func compareStructure(
	ctx context.Context,
	current Case,
	file *ast.File,
	response goasm.Response,
) ([]Mismatch, int, error) {
	architecture, err := architectures.New(current.GOARCH, arch.WithShared(current.Dynlink))
	if err != nil {
		return []Mismatch{{Kind: "architecture", Detail: err.Error(), Line: 0}}, 0, nil
	}
	tables := architecture.Rules().Tables
	var mismatches []Mismatch
	reparse := func(formatted []byte) (*ast.File, error) { return Parse(ctx, current, formatted) }
	failure := conformance.Check(file, tables, reparse)
	if ctx.Err() != nil {
		return nil, 0, fmt.Errorf(wrapFormat, context.Cause(ctx))
	}
	if failure != nil {
		mismatches = append(mismatches, Mismatch{Kind: "conformance", Detail: failure.Error(), Line: 0})
	}
	operandMismatches, checked := compareOperands(file, response, tables)
	return append(mismatches, operandMismatches...), checked, nil
}

// readCorpusFile reads one corpus file through a read-only sandbox on its directory,
// within the size limit asmast itself applies.
//
// Takes path (string) which is the file's path.
//
// Returns []byte which is the content.
// Returns error when the file cannot be read or exceeds the limit.
func readCorpusFile(path string) ([]byte, error) {
	sandbox, err := safedisk.NewSandbox(filepath.Dir(path), safedisk.ModeReadOnly)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	content, _, readError := sandbox.ReadFileLimit(filepath.Base(path), asmast.DefaultMaximumFileSize)
	if err := errors.Join(readError, sandbox.Close()); err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	return content, nil
}

// readHeader reads go_asm.h from an object directory through a read-only sandbox.
//
// Takes directory (string) which is the object directory.
//
// Returns []byte which is the header.
// Returns error when it cannot be read.
func readHeader(directory string) ([]byte, error) {
	sandbox, err := safedisk.NewSandbox(directory, safedisk.ModeReadOnly)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	header, readError := sandbox.ReadFile("go_asm.h")
	if err := errors.Join(readError, sandbox.Close()); err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	return header, nil
}

// includeDirectories replaces the first shared include path when the case specifies an
// object directory.
//
// Takes environment (Environment) which holds the shared directories.
// Takes current (Case) which is the case.
//
// Returns []string which aliases the shared paths when no replacement is made.
func includeDirectories(environment Environment, current Case) []string {
	if current.ObjectDirectory == "" || len(environment.IncludeDirectories) == 0 {
		return environment.IncludeDirectories
	}
	return append([]string{current.ObjectDirectory}, environment.IncludeDirectories[1:]...)
}

// compareFatal compares fatal preprocessor errors.
//
// Takes file (*ast.File) which is asmast's parse.
// Takes response (goasm.Response) which is the oracle's answer.
//
// Returns []Mismatch which holds the disagreements.
func compareFatal(file *ast.File, response goasm.Response) []Mismatch {
	var ours string
	for _, diagnostic := range file.Diagnostics {
		if diagnostic.Stage == diag.StagePreprocess && diagnostic.Severity == diag.SeverityError {
			ours = diagnostic.Message
		}
	}
	theirs := response.Fatal
	if theirs != "" {
		if _, message, found := strings.Cut(theirs, ": "); found {
			theirs = message
		}
	}
	switch {
	case ours == "" && theirs == "":
		return nil
	case ours == "":
		return []Mismatch{{Kind: "missing fatal", Detail: response.Fatal, Line: 0}}
	case theirs == "":
		return []Mismatch{{Kind: "extra fatal", Detail: ours, Line: 0}}
	case !strings.HasPrefix(theirs, ours) && !strings.HasPrefix(ours, theirs):
		return []Mismatch{{Kind: "fatal message", Detail: fmt.Sprintf("asmast %q, go %q", ours, response.Fatal), Line: 0}}
	}
	return nil
}

// compareErrors compares the lines that have errors.
//
// Takes file (*ast.File) which is asmast's parse.
// Takes response (goasm.Response) which is the oracle's answer.
//
// Returns []Mismatch which holds the disagreements.
func compareErrors(file *ast.File, response goasm.Response) []Mismatch {
	comparison := newErrorComparison(response)
	comparison.collectOurs(file)
	mismatches := comparison.lineMismatches()
	slices.Sort(comparison.theirLabels)
	slices.Sort(comparison.ourLabels)
	if !comparison.rejected && !slices.Equal(comparison.theirLabels, comparison.ourLabels) {
		mismatches = append(mismatches, Mismatch{Kind: "label errors", Detail: fmt.Sprintf("asmast %q, go %q", comparison.ourLabels, comparison.theirLabels), Line: 0})
	}
	slices.SortStableFunc(mismatches, func(left, right Mismatch) int {
		return cmp.Compare(left.Line, right.Line)
	})
	return mismatches
}

// compareOperands aligns the statements and compares every operand the Go assembler
// parsed cleanly with asmast's GoDebug rendering.
//
// Takes file (*ast.File) which is asmast's parse.
// Takes response (goasm.Response) which is the oracle's answer.
// Takes tables (*arch.Tables) which supplies register names.
//
// Returns []Mismatch which holds the disagreements.
// Returns int which counts the operands compared.
func compareOperands(file *ast.File, response goasm.Response, tables *arch.Tables) ([]Mismatch, int) {
	var statements []ast.Statement
	for _, statement := range file.Statements {
		if _, isLabel := statement.(*ast.Label); !isLabel {
			statements = append(statements, statement)
		}
	}
	var mismatches []Mismatch
	checked := 0
	for index := range response.Statements {
		theirs := &response.Statements[index]
		if index >= len(statements) {
			return append(mismatches, Mismatch{Kind: "statement count", Detail: fmt.Sprintf("asmast %d, go %d", len(statements), len(response.Statements)), Line: theirs.Line}), checked
		}
		ours := statements[index]
		if ast.Word(ours) != theirs.Word {
			return append(mismatches, Mismatch{Kind: "statement alignment", Detail: fmt.Sprintf("#%d asmast %q, go %q", index, ast.Word(ours), theirs.Word), Line: theirs.Line}), checked
		}
		checked += compareStatementOperands(tables, ours, theirs, &mismatches)
	}
	if len(statements) != len(response.Statements) {
		mismatches = append(mismatches, Mismatch{Kind: "statement count", Detail: fmt.Sprintf("asmast %d, go %d", len(statements), len(response.Statements)), Line: 0})
	}
	return mismatches, checked
}

// compareStatementOperands compares one instruction's suffixes and operands with the Go
// assembler's renderings, when the Go assembler parsed them all cleanly.
//
// Takes tables (*arch.Tables) which supplies register names.
// Takes ours (ast.Statement) which is asmast's statement.
// Takes theirs (*goasm.Statement) which is the Go assembler's statement.
// Takes mismatches (*[]Mismatch) which receives disagreements, up to a cap.
//
// Returns int which counts the operands compared.
func compareStatementOperands(tables *arch.Tables, ours ast.Statement, theirs *goasm.Statement, mismatches *[]Mismatch) int {
	if theirs.Pseudo {
		return 0
	}
	instruction, ok := ours.(*ast.Instruction)
	if !ok {
		if len(theirs.Operands) > 0 {
			appendOperandMismatch(mismatches, "operand",
				fmt.Sprintf("%s: asmast produced %T while go parsed %d operands", theirs.Word, ours, len(theirs.Operands)), theirs.Line)
		}
		return 0
	}
	if len(theirs.Operands) == 0 {
		return 0
	}
	compareStatementSuffix(instruction, theirs, mismatches)
	if len(theirs.Operands) != len(instruction.Operands) {
		appendOperandMismatch(mismatches, "operand count",
			fmt.Sprintf("%s: asmast %d, go %d", theirs.Word, len(instruction.Operands), len(theirs.Operands)), theirs.Line)
		return 0
	}
	for operandIndex, expected := range theirs.Operands {
		operand := instruction.Operands[operandIndex]
		got, err := printer.GoDebug(tables, operand)
		if err != nil {
			got = "render error: " + err.Error()
		}
		if got == expected {
			continue
		}
		detail := fmt.Sprintf("%s operand %d: asmast %q, go %q (%T, source %q)",
			theirs.Word, operandIndex, got, expected, operand, strings.Join(theirs.Tokens[operandIndex], " "))
		appendOperandMismatch(mismatches, "operand", detail, theirs.Line)
	}
	return len(theirs.Operands)
}

// compareStatementSuffix compares instruction suffixes when the Go assembler parsed one.
//
// Takes instruction (*ast.Instruction) which is asmast's instruction.
// Takes theirs (*goasm.Statement) which is the Go assembler's statement.
// Takes mismatches (*[]Mismatch) which receives any suffix disagreement.
func compareStatementSuffix(instruction *ast.Instruction, theirs *goasm.Statement, mismatches *[]Mismatch) {
	ourCond := ""
	if len(instruction.Suffixes) > 0 {
		ourCond = "." + strings.Join(instruction.Suffixes, ".")
	}
	if ourCond != theirs.Cond {
		appendOperandMismatch(mismatches, "suffix", fmt.Sprintf("%s: asmast %q, go %q", theirs.Word, ourCond, theirs.Cond), theirs.Line)
	}
}

// appendOperandMismatch appends an operand mismatch up to maximumOperandMismatches.
//
// Takes mismatches (*[]Mismatch) which receives the mismatch.
// Takes kind (string) which classifies the mismatch.
// Takes detail (string) which describes it.
// Takes line (int) which is the source line.
func appendOperandMismatch(mismatches *[]Mismatch, kind, detail string, line int) {
	if len(*mismatches) < maximumOperandMismatches {
		*mismatches = append(*mismatches, Mismatch{Kind: kind, Detail: detail, Line: line})
	}
}

// instructionRejected reports whether the Go assembler rejected an instruction's form.
// Labels attach only to instructions the Go assembler accepts, so label errors are not
// comparable when one was rejected.
//
// Takes response (goasm.Response) which is the oracle's answer.
//
// Returns bool which is true when an instruction-stage error was reported.
func instructionRejected(response goasm.Response) bool {
	for _, reported := range response.Errors {
		if reported.Stage == "instruction" {
			return true
		}
	}
	for index := range response.Statements {
		if statement := &response.Statements[index]; !statement.Pseudo && !statement.Appended {
			return true
		}
	}
	return false
}

// compareTokens compares the preprocessed token streams.
//
// Takes file (*ast.File) which is asmast's parse.
// Takes response (goasm.Response) which is the oracle's token stream.
//
// Returns []Mismatch which holds the first disagreement, if any.
func compareTokens(file *ast.File, response goasm.Response) []Mismatch {
	var ours []token.Token
	for _, current := range file.Tokens {
		if current.Kind != token.EOF {
			ours = append(ours, current)
		}
	}
	for index := range min(len(ours), len(response.Tokens)) {
		mine := ours[index]
		theirs := response.Tokens[index]
		if mine.Kind.GoString() != theirs.Kind || mine.Text != theirs.Text {
			return []Mismatch{{Kind: "token", Detail: fmt.Sprintf("#%d asmast %s %q, go %s %q", index, mine.Kind.GoString(), mine.Text, theirs.Kind, theirs.Text), Line: mine.Site().Start().Line}}
		}
		line := mine.Site().Start().Line
		if mine.Expansion != nil {
			line = mine.Expansion.GoLine()
		}
		if line != theirs.Line && mine.Kind != token.Newline && mine.Kind != '#' {
			return []Mismatch{{Kind: "token line", Detail: fmt.Sprintf("#%d %q asmast line %d, go line %d", index, mine.Text, line, theirs.Line), Line: line}}
		}
	}
	if len(ours) != len(response.Tokens) {
		return []Mismatch{{Kind: "token count", Detail: fmt.Sprintf("asmast %d, go %d", len(ours), len(response.Tokens)), Line: 0}}
	}
	return nil
}

// firstLine returns the first line of text.
//
// Takes text (string) which contains the lines to inspect.
//
// Returns string which is its first line.
func firstLine(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	return first
}
