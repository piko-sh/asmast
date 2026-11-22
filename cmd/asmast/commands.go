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
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/goasm"
	"piko.sh/asmast/printer"
	"piko.sh/asmast/resolve"
	"piko.sh/asmast/wasmtree"
	"piko.sh/safedisk"
)

const (
	// wrapFormat wraps an error with the command's prefix.
	wrapFormat = "asmast: %w"

	// filePermissions sets the default mode for rewritten files and go_asm.h.
	filePermissions = 0o644

	// closeTimeout bounds stopping the oracle once parity is done.
	closeTimeout = 30 * time.Second
)

var (
	// errCloseTimeout is the cause when the oracle takes too long to stop.
	errCloseTimeout = errors.New("asmast: stopping the oracle timed out")
)

// settings stores the flags for one command.
type settings struct {
	// flags is the command's flag set.
	flags *flag.FlagSet

	// goarch selects the target architecture with -arch.
	goarch *string

	// goos selects the target operating system with -goos.
	goos *string

	// packagePath sets the import path with -p.
	packagePath *string

	// asJSON selects JSON output for parse.
	asJSON *bool

	// list requests the names of files that need formatting.
	list *bool

	// write enables in-place formatting.
	write *bool

	// defines holds the -D flags.
	defines multiFlag

	// includes holds the -I flags.
	includes multiFlag
}

// jsonOperand is the JSON form of an operand.
type jsonOperand struct {
	// Kind is the operand's node type.
	Kind string `json:"kind"`

	// Text is the source text.
	Text string `json:"text"`

	// Go holds the operand in the Go assembler's debug syntax.
	Go string `json:"go"`
}

// jsonStatement is the JSON form of a statement.
type jsonStatement struct {
	// Kind is the statement's node type.
	Kind string `json:"kind"`

	// Word holds the statement's leading word.
	Word string `json:"word,omitempty"`

	// Text is the source text.
	Text string `json:"text"`

	// File is the file name.
	File string `json:"file"`

	// Operands holds the operands.
	Operands []jsonOperand `json:"operands,omitempty"`

	// Line gives the statement's starting line.
	Line int `json:"line"`

	// Column gives the statement's starting column.
	Column int `json:"column"`
}

// jsonFile is the JSON form of a file.
type jsonFile struct {
	// File is the file name.
	File string `json:"file"`

	// GOARCH is the architecture.
	GOARCH string `json:"goarch"`

	// Statements holds the statements.
	Statements []jsonStatement `json:"statements"`

	// Diagnostics holds the diagnostics as text.
	Diagnostics []string `json:"diagnostics"`
}

// newSettings declares the flags of a command.
//
// Takes command (string) which is the command name.
// Takes stderr (io.Writer) which receives flag parse errors and help output.
//
// Returns *settings which holds the flags.
func newSettings(command string, stderr io.Writer) *settings {
	flags := flag.NewFlagSet("asmast "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	current := &settings{
		flags:       flags,
		goarch:      flags.String("arch", "", "GOARCH; default from the file name's _GOARCH suffix"),
		goos:        flags.String("goos", "linux", "GOOS"),
		packagePath: flags.String("p", "", "import path, as go tool asm -p"),
		asJSON:      new(false),
		list:        new(false),
		write:       new(false),
		defines:     nil,
		includes:    nil,
	}
	if command == "parse" {
		current.asJSON = flags.Bool("json", false, "print JSON")
	}
	if command == "fmt" {
		current.list = flags.Bool("l", false, "list files whose formatting differs")
		current.write = flags.Bool("w", false, "write the formatted result back")
	}
	flags.Var(&current.defines, "D", "predefine a macro, NAME or NAME=VALUE (repeatable)")
	flags.Var(&current.includes, "I", "add an include directory (repeatable)")
	return current
}

// options converts the flags to parse options.
//
// Returns []asmast.Option which holds the options.
func (s *settings) options() []asmast.Option {
	options := []asmast.Option{
		asmast.WithGOOS(*s.goos),
		asmast.WithPackagePath(*s.packagePath),
		asmast.WithDefines(s.defines...),
		asmast.WithIncludeDirectories(s.includes...),
	}
	if *s.goarch != "" {
		options = append(options, asmast.WithGOARCH(*s.goarch))
	}
	return options
}

// load reads and parses one file.
//
// Takes path (string) which names the assembly file.
//
// Returns *ast.File which holds the syntax tree and diagnostics.
// Returns error when the file cannot be read or parsed.
func (s *settings) load(ctx context.Context, path string) (*ast.File, error) {
	content, err := readUserFile(path)
	if err != nil {
		return nil, err
	}
	return asmast.ParseFile(ctx, path, content, s.options()...)
}

// parse prints the syntax tree of each file.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives the output.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error when reading, parsing, rendering or writing fails.
func (s *settings) parse(ctx context.Context, files []string, stdout, stderr io.Writer) error {
	if *s.asJSON {
		return s.parseJSON(ctx, files, stdout, stderr)
	}
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(stderr, file.Diagnostics.String())
		if err := writeTree(stdout, file); err != nil {
			return err
		}
	}
	return nil
}

// parseJSON prints one JSON object for a single file or a JSON array for multiple files.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives the JSON.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error when loading or encoding fails.
func (s *settings) parseJSON(ctx context.Context, files []string, stdout, stderr io.Writer) error {
	encoded := make([]jsonFile, 0, len(files))
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(stderr, file.Diagnostics.String())
		record, err := buildJSONFile(file)
		if err != nil {
			return err
		}
		encoded = append(encoded, record)
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	var payload any = encoded
	if len(encoded) == 1 {
		payload = encoded[0]
	}
	if err := encoder.Encode(payload); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// check prints the diagnostics of each file to stderr.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stderr (io.Writer) which receives the diagnostics.
//
// Returns error which reports a load failure or errFailed for error diagnostics.
func (s *settings) check(ctx context.Context, files []string, stderr io.Writer) error {
	failed := false
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(stderr, file.Diagnostics.String())
		failed = failed || file.Diagnostics.HasErrors()
	}
	if failed {
		return errFailed
	}
	return nil
}

// format validates and reformats each file. When writing back (-w), all files are parsed
// and checked before any file is modified.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives formatted output or file names.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error which reports a load or output failure or errFailed for invalid input.
func (s *settings) format(ctx context.Context, files []string, stdout, stderr io.Writer) error {
	loaded := make([]*ast.File, 0, len(files))
	hasErrors := false
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		if file.Diagnostics.HasErrors() {
			_, _ = fmt.Fprint(stderr, file.Diagnostics.Errors().String())
			hasErrors = true
		}
		loaded = append(loaded, file)
	}
	if hasErrors {
		return errFailed
	}
	for index, path := range files {
		if err := s.emitFormatted(path, loaded[index], stdout); err != nil {
			return err
		}
	}
	return nil
}

// emitFormatted lists, writes or prints one formatted file, as the -l and -w flags say.
// Combining -l and -w lists changed files and writes them back, matching gofmt -l -w.
//
// Takes path (string) which is the file's path.
// Takes file (*ast.File) which holds the parsed assembly.
// Takes stdout (io.Writer) which receives formatted output or the file name.
//
// Returns error when the file cannot be written.
func (s *settings) emitFormatted(path string, file *ast.File, stdout io.Writer) error {
	formatted := printer.Format(file)
	changed := !bytes.Equal(formatted, file.Source.Content())
	if !*s.list && !*s.write {
		if _, err := stdout.Write(formatted); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
		return nil
	}
	if *s.list && changed {
		if _, err := fmt.Fprintln(stdout, path); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
	}
	if *s.write && changed {
		if err := writeUserFile(path, formatted); err != nil {
			return err
		}
	}
	return nil
}

// functions lists each file's functions and data symbols.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives the listing.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error when a file cannot be parsed or output cannot be written.
func (s *settings) functions(ctx context.Context, files []string, stdout, stderr io.Writer) error {
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		if err := writeFunctionsFile(stdout, stderr, file); err != nil {
			return err
		}
	}
	return nil
}

// tokens prints the preprocessed token stream of each file.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives the tokens.
// Takes stderr (io.Writer) which receives diagnostics.
//
// Returns error when a file cannot be parsed or output cannot be written.
func (s *settings) tokens(ctx context.Context, files []string, stdout, stderr io.Writer) error {
	for _, path := range files {
		file, err := s.load(ctx, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(stderr, file.Diagnostics.String())
		for _, current := range file.Tokens {
			expansion := ""
			if current.Expansion != nil {
				expansion = " via " + current.Expansion.String()
			}
			if _, err := fmt.Fprintf(stdout, "%s\t%s\t%q%s\n", current.Site().Start(), current.Kind, current.Text, expansion); err != nil {
				return fmt.Errorf(wrapFormat, err)
			}
		}
	}
	return nil
}

// parity compares each file with the Go assembler.
//
// Takes files ([]string) which lists input paths in command-line order.
// Takes stdout (io.Writer) which receives the report.
// Takes stderr (io.Writer) which receives cleanup warnings.
//
// Returns error which reports a setup or comparison failure or errFailed for
// disagreements.
func (s *settings) parity(ctx context.Context, files []string, stdout, stderr io.Writer) (err error) {
	oracle, err := goasm.StartOracle(ctx)
	if err != nil {
		return err
	}
	defer func() {
		closeContext, cancel := context.WithTimeoutCause(context.WithoutCancel(ctx), closeTimeout, errCloseTimeout)
		defer cancel()
		if closeError := oracle.Close(closeContext); closeError != nil {
			_, _ = fmt.Fprintln(stderr, closeError)
		}
	}()
	toolchain, err := goasm.Detect(ctx)
	if err != nil {
		return err
	}
	objectDirectory, err := os.MkdirTemp("", "asmast-parity")
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	defer func() {
		if removeError := os.RemoveAll(objectDirectory); removeError != nil {
			_, _ = fmt.Fprintln(stderr, removeError)
		}
	}()
	if err := writeEmptyHeader(objectDirectory); err != nil {
		return err
	}
	includeDirectories := make([]string, 0, len(s.includes)+2)
	includeDirectories = append(includeDirectories, objectDirectory)
	includeDirectories = append(includeDirectories, s.includes...)
	includeDirectories = append(includeDirectories, filepath.Join(toolchain.GOROOT, "pkg", "include"))
	environment := corpus.Environment{Oracle: oracle, IncludeDirectories: includeDirectories}
	failed := false
	for _, path := range files {
		disagreed, compareError := s.parityFile(ctx, environment, path, stdout)
		if compareError != nil {
			return compareError
		}
		failed = failed || disagreed
	}
	if failed {
		return errFailed
	}
	return nil
}

// parityFile compares one file with the Go assembler and prints the disagreements.
//
// Takes environment (corpus.Environment) which holds the oracle.
// Takes path (string) which names the assembly file.
// Takes stdout (io.Writer) which receives the report.
//
// Returns bool which is true when asmast and the Go assembler disagree.
// Returns error when architecture detection, reading, comparison or reporting fails.
func (s *settings) parityFile(ctx context.Context, environment corpus.Environment, path string, stdout io.Writer) (bool, error) {
	goarch := *s.goarch
	if goarch == "" {
		goarch = goenv.ArchitectureOf(path)
	}
	if !architectures.IsSupported(goarch) {
		return false, fmt.Errorf("%w: cannot tell the architecture of %s; use -arch", errUsage, path)
	}
	defines := goenv.Default(*s.goos, goarch).AssemblerDefines(*s.packagePath, false)
	defines = append(defines, s.defines...)
	current := corpus.Case{
		Name:               path,
		Path:               path,
		GOOS:               *s.goos,
		GOARCH:             goarch,
		PackagePath:        *s.packagePath,
		ObjectDirectory:    "",
		Defines:            defines,
		IncludeDirectories: slices.Clone(s.includes),
		Dynlink:            false,
		ExpectClean:        false,
	}
	result, err := corpus.Compare(ctx, environment, current)
	if err != nil {
		return false, err
	}
	if _, err := fmt.Fprintf(stdout, "%s: %d statements, %d operands, %d disagreements\n", path, result.Statements, result.Operands, len(result.Mismatches)); err != nil {
		return false, fmt.Errorf(wrapFormat, err)
	}
	for _, mismatch := range result.Mismatches {
		if _, err := fmt.Fprintf(stdout, "  %s\n", mismatch); err != nil {
			return false, fmt.Errorf(wrapFormat, err)
		}
	}
	return len(result.Mismatches) > 0, nil
}

// writeFunctionsFile writes one file's functions and data symbols.
//
// Takes stdout (io.Writer) which receives the listing.
// Takes stderr (io.Writer) which receives diagnostics.
// Takes file (*ast.File) which is the parsed file.
//
// Returns error when writing stdout fails.
func writeFunctionsFile(stdout, stderr io.Writer, file *ast.File) error {
	_, _ = fmt.Fprint(stderr, file.Diagnostics.String())
	program := resolve.Resolve(file)
	for _, function := range program.Functions {
		var tree *wasmtree.Tree
		if file.GOARCH == "wasm" {
			tree = wasmtree.BuildFunction(file, function)
		}
		if err := writeFunction(stdout, stderr, file, function, tree); err != nil {
			return err
		}
	}
	for _, data := range program.Data {
		if _, err := fmt.Fprintf(stdout, "data %s size=%d flags=%s entries=%d\n",
			data.Symbol.Qualified, data.Size, strings.Join(data.FlagNames, "|"), len(data.Data)); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
	}
	return nil
}

// writeFunction prints one function.
//
// Takes stdout (io.Writer) which receives the output.
// Takes stderr (io.Writer) which receives wasm structure diagnostics.
// Takes file (*ast.File) which holds the function.
// Takes function (*resolve.Function) which supplies the frame and instruction counts.
// Takes tree (*wasmtree.Tree) which is its wasm block tree, or nil.
//
// Returns error when writing stdout fails.
func writeFunction(stdout, stderr io.Writer, file *ast.File, function *resolve.Function, tree *wasmtree.Tree) error {
	arguments := "unknown"
	if function.ArgumentSize != ast.ArgumentSizeUnknown {
		arguments = fmt.Sprint(function.ArgumentSize)
	}
	position := file.Location(function.Text).Start()
	if _, err := fmt.Fprintf(stdout, "func %s %s frame=%d args=%s flags=%s instructions=%d labels=%d fp-refs=%d (%s:%d)\n",
		function.Symbol.Qualified, function.Symbol.ABI, function.FrameSize, arguments, strings.Join(function.FlagNames, "|"),
		len(function.Instructions()), len(function.Labels), len(function.FrameReferences), position.Filename, position.Line); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	if tree == nil {
		return nil
	}
	var writeError error
	wasmtree.Walk(tree.Root, func(block *wasmtree.Block) {
		if writeError != nil || block.Kind == wasmtree.KindFunction {
			return
		}
		line := file.Location(block.Start).Start().Line
		if _, err := fmt.Fprintf(stdout, "%s%s line %d labels=%v instructions=%d\n", strings.Repeat("  ", block.Depth), block.Kind, line, block.Labels, len(block.Instructions)); err != nil {
			writeError = fmt.Errorf(wrapFormat, err)
		}
	})
	if writeError != nil {
		return writeError
	}
	for _, branch := range tree.Branches {
		line := file.Location(branch.Instruction).Start().Line
		if _, err := fmt.Fprintf(stdout, "  branch %s line %d label=%q depth=%d\n",
			branch.Instruction.Mnemonic, line, branch.Label, branch.Depth); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
	}
	_, _ = fmt.Fprint(stderr, tree.Diagnostics.String())
	return nil
}

// readUserFile reads a file the user named, through a read-only sandbox on its directory,
// refusing files larger than asmast's default maximum.
//
// Takes path (string) which names the assembly file.
//
// Returns []byte which is the content.
// Returns error when the file cannot be read or is too large.
func readUserFile(path string) ([]byte, error) {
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

// writeUserFile atomically replaces a file within its directory sandbox. The replacement
// uses the existing permissions when available and filePermissions otherwise.
//
// Takes path (string) which names the assembly file.
// Takes content ([]byte) which is the new content.
//
// Returns error when the file cannot be written.
func writeUserFile(path string, content []byte) error {
	sandbox, err := safedisk.NewSandbox(filepath.Dir(path), safedisk.ModeReadWrite)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	base := filepath.Base(path)
	permissions := os.FileMode(filePermissions)
	if info, statError := sandbox.Stat(base); statError == nil {
		permissions = info.Mode().Perm()
	}
	writeError := sandbox.WriteFileAtomic(base, content, permissions)
	if err := errors.Join(writeError, sandbox.Close()); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// writeEmptyHeader writes the empty go_asm.h the oracle reads.
//
// Takes directory (string) which is the object directory.
//
// Returns error when the header cannot be written.
func writeEmptyHeader(directory string) error {
	sandbox, err := safedisk.NewSandbox(directory, safedisk.ModeReadWrite)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	writeError := sandbox.WriteFile("go_asm.h", nil, filePermissions)
	if err := errors.Join(writeError, sandbox.Close()); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// writeTree prints statements and operands in source order.
//
// Takes stdout (io.Writer) which receives the output.
// Takes file (*ast.File) which holds the parsed assembly.
//
// Returns error when architecture lookup, operand rendering or writing fails.
func writeTree(stdout io.Writer, file *ast.File) error {
	record, err := buildJSONFile(file)
	if err != nil {
		return err
	}
	for _, statement := range record.Statements {
		if _, err := fmt.Fprintf(stdout, "%d:%d\t%s\t%s\n", statement.Line, statement.Column, statement.Kind, statement.Text); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
		for _, operand := range statement.Operands {
			if _, err := fmt.Fprintf(stdout, "\t\t%s\t%s\t= %s\n", operand.Kind, operand.Text, operand.Go); err != nil {
				return fmt.Errorf(wrapFormat, err)
			}
		}
	}
	return nil
}

// typeName strips the *ast. prefix from a node's Go type.
//
// Takes node (ast.Node) which provides the concrete Go type.
//
// Returns string which is the type name.
func typeName(node ast.Node) string {
	return strings.TrimPrefix(fmt.Sprintf("%T", node), "*ast.")
}

// buildJSONFile builds the JSON representation of one parsed file.
//
// Takes file (*ast.File) which holds the parsed assembly.
//
// Returns jsonFile which holds the structured output.
// Returns error when the architecture is unknown or an operand cannot be rendered.
func buildJSONFile(file *ast.File) (jsonFile, error) {
	architecture, err := architectures.New(file.GOARCH)
	if err != nil {
		return jsonFile{File: "", GOARCH: "", Statements: nil, Diagnostics: nil}, fmt.Errorf(wrapFormat, err)
	}
	tables := architecture.Rules().Tables
	output := jsonFile{File: file.Source.Name(), GOARCH: file.GOARCH, Statements: nil, Diagnostics: nil}
	for _, statement := range file.Statements {
		position := file.Location(statement).Start()
		entry := jsonStatement{
			Kind:     typeName(statement),
			Word:     ast.Word(statement),
			Text:     file.Text(statement),
			File:     position.Filename,
			Operands: nil,
			Line:     position.Line,
			Column:   position.Column,
		}
		for _, operand := range ast.OperandsOf(statement) {
			rendered, renderError := printer.GoDebug(tables, operand)
			if renderError != nil {
				return jsonFile{File: "", GOARCH: "", Statements: nil, Diagnostics: nil}, fmt.Errorf(wrapFormat, renderError)
			}
			entry.Operands = append(entry.Operands, jsonOperand{Kind: typeName(operand), Text: file.Text(operand), Go: rendered})
		}
		output.Statements = append(output.Statements, entry)
	}
	for _, diagnostic := range file.Diagnostics {
		output.Diagnostics = append(output.Diagnostics, diagnosticText(diagnostic))
	}
	return output, nil
}

// diagnosticText formats a diagnostic with its severity and code.
//
// Takes diagnostic (diag.Diagnostic) which supplies the location and message.
//
// Returns string which is the formatted diagnostic.
func diagnosticText(diagnostic diag.Diagnostic) string {
	return fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.String())
}
