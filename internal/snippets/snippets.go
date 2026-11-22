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

package snippets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/printer"
	"piko.sh/asmast/token"
	"piko.sh/safedisk"
)

const (
	// inputName is the file holding a snippet's assembly.
	inputName = "input.s"

	// specName is the file holding a snippet's Spec.
	specName = "testspec.json"

	// expectedName is the file holding a snippet's rendered parse.
	expectedName = "expected.txt"

	// packagePath is the -p import path every snippet is parsed with.
	packagePath = "example.com/snippet"

	// maximumSnippetBytes caps each file a snippet reads.
	maximumSnippetBytes = 1 << 20

	// filePermissions is the mode of files Create and Write create.
	filePermissions = 0o600

	// directoryPermissions is the mode of directories Create creates.
	directoryPermissions = 0o750

	// wrapFormat wraps an error with the package's prefix.
	wrapFormat = "snippets: %w"
)

var (
	// ErrInvalidSnippet is returned when a snippet directory is malformed.
	ErrInvalidSnippet = errors.New("snippets: invalid snippet")

	// slugPattern matches groups of lowercase letters and digits separated by underscores.
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)
)

// Spec describes what a snippet checks and where it came from.
type Spec struct {
	// Description states the behaviour under test.
	Description string `json:"description"`

	// GOARCH is the architecture the snippet is parsed for.
	GOARCH string `json:"goarch"`

	// Origin records where the snippet came from, such as a fuzz seed.
	Origin string `json:"origin"`

	// KnownBug describes an expected disagreement with the Go assembler. The suite skips
	// recording a new rendering for these cases.
	KnownBug string `json:"knownBug,omitempty"`
}

// Snippet holds the assembly, specification and optional expected rendering for one
// regression case.
type Snippet struct {
	// Name is the directory name, such as 0007_operand_arm64_memory_index_suffix.
	Name string

	// Path is the absolute path of input.s.
	Path string

	// Spec describes the case.
	Spec Spec

	// Input is the assembly.
	Input []byte

	// Expected is the recorded rendering, nil when none is recorded yet.
	Expected []byte
}

// Case returns the corpus case that parses the snippet for its architecture.
//
// Returns corpus.Case which names input.s on disk, so the oracle can read it too.
func (s Snippet) Case() corpus.Case {
	goos := operatingSystem(s.Spec.GOARCH)
	return corpus.Case{
		Name:               s.Name,
		Path:               s.Path,
		GOOS:               goos,
		GOARCH:             s.Spec.GOARCH,
		PackagePath:        packagePath,
		ObjectDirectory:    "",
		Defines:            goenv.Default(goos, s.Spec.GOARCH).AssemblerDefines(packagePath, false),
		IncludeDirectories: nil,
		Dynlink:            false,
		ExpectClean:        false,
	}
}

// Parse parses assembly for the snippet's architecture. Includes can use only bundled
// headers and an empty go_asm.h.
//
// Takes content ([]byte) which supplies the original or reformatted assembly.
//
// Returns *ast.File which is the parse.
// Returns error when the options are invalid or ctx ends first.
func (s Snippet) Parse(ctx context.Context, content []byte) (*ast.File, error) {
	return corpus.Parse(ctx, s.Case(), content, asmast.WithOpener(preprocess.MapOpener{}))
}

// Load reads every snippet directory under root, in name order.
//
// Takes root (string) which is the directory holding the snippet directories.
//
// Returns []Snippet which holds the snippets.
// Returns error when the root is unreadable or a snippet is malformed. Only malformed
// snippet errors wrap ErrInvalidSnippet.
func Load(root string) ([]Snippet, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	sandbox, err := safedisk.NewSandbox(absolute, safedisk.ModeReadOnly)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	snippets, loadError := loadAll(sandbox, absolute)
	if err := errors.Join(loadError, sandbox.Close()); err != nil {
		return nil, err
	}
	return snippets, nil
}

// Create adds a snippet directory numbered after the highest one under root.
//
// Takes root (string) which is the directory holding the snippet directories.
// Takes slug (string) which names the case using lowercase letters, digits and single
// underscores between words.
// Takes spec (Spec) which provides a description and a supported GOARCH.
// Takes input ([]byte) which is the assembly.
//
// Returns string which is the new directory's name.
// Returns error which wraps ErrInvalidSnippet for an invalid slug or spec, or reports a
// failure to load the suite or create the snippet.
func Create(root, slug string, spec Spec, input []byte) (string, error) {
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("%w: slug %q must be lower-case words joined by '_'", ErrInvalidSnippet, slug)
	}
	if spec.Description == "" || spec.GOARCH == "" {
		return "", fmt.Errorf("%w: a snippet needs a description and a goarch", ErrInvalidSnippet)
	}
	if !architectures.IsSupported(spec.GOARCH) {
		return "", fmt.Errorf("%w: goarch %q is not supported", ErrInvalidSnippet, spec.GOARCH)
	}
	existing, err := Load(root)
	if err != nil {
		return "", err
	}
	number := 1
	for index := range existing {
		prefix, _, _ := strings.Cut(existing[index].Name, "_")
		if value, parseError := strconv.Atoi(prefix); parseError == nil {
			number = max(number, value+1)
		}
	}
	name := fmt.Sprintf("%04d_%s", number, slug)
	specification, err := json.MarshalIndent(spec, "", "\t")
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	sandbox, err := safedisk.NewSandbox(absolute, safedisk.ModeReadWrite)
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	createError := createFiles(sandbox, name, input, append(specification, '\n'))
	if err := errors.Join(createError, sandbox.Close()); err != nil {
		return "", fmt.Errorf("snippets: %s: %w", name, err)
	}
	return name, nil
}

// Write records a snippet's expected rendering in its directory.
//
// Takes root (string) which is the directory holding the snippet directories.
// Takes name (string) which is the snippet's directory name.
// Takes rendering (string) which is the output of Render.
//
// Returns error when the file cannot be written.
func Write(root, name, rendering string) error {
	absolute, err := filepath.Abs(filepath.Join(root, name))
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	sandbox, err := safedisk.NewSandbox(absolute, safedisk.ModeReadWrite)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	writeError := sandbox.WriteFile(expectedName, []byte(rendering), filePermissions)
	if err := errors.Join(writeError, sandbox.Close()); err != nil {
		return fmt.Errorf("snippets: %s: %w", name, err)
	}
	return nil
}

// Render formats diagnostics, statements with Go assembler operands and preprocessed
// tokens grouped by line.
//
// Takes file (*ast.File) which is the parse.
//
// Returns string which is the rendering.
// Returns error when the file's architecture is unknown or an operand cannot be rendered.
func Render(file *ast.File) (string, error) {
	architecture, err := architectures.New(file.GOARCH)
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	tables := architecture.Rules().Tables
	var builder strings.Builder
	builder.WriteString("diagnostics:\n")
	for _, diagnostic := range file.Diagnostics {
		fmt.Fprintf(&builder, "L%d %s %s: %s\n", diagnostic.Location.Logical().Line, diagnostic.Severity, diagnostic.Stage, diagnostic.Message)
	}
	builder.WriteString("statements:\n")
	for _, statement := range file.Statements {
		fmt.Fprintf(&builder, "L%d %s\n", file.Location(statement).Logical().Line, printer.Statement(file, statement))
		for index, operand := range ast.OperandsOf(statement) {
			rendered, renderError := printer.GoDebug(tables, operand)
			if renderError != nil {
				return "", fmt.Errorf("snippets: operand %d of line %d: %w", index, file.Location(statement).Logical().Line, renderError)
			}
			fmt.Fprintf(&builder, "  operand %d: %s\n", index, rendered)
		}
	}
	builder.WriteString("tokens:\n")
	renderTokens(&builder, file.Tokens)
	return builder.String(), nil
}

// createFiles writes a new snippet directory's input and spec.
//
// Takes sandbox (safedisk.Sandbox) which is rooted at the suite directory.
// Takes name (string) which is the new directory's name.
// Takes input ([]byte) which is the assembly.
// Takes specification ([]byte) which is the encoded Spec.
//
// Returns error when the directory exists or a file cannot be written.
func createFiles(sandbox safedisk.Sandbox, name string, input, specification []byte) error {
	if err := sandbox.Mkdir(name, directoryPermissions); err != nil {
		return err
	}
	if err := sandbox.WriteFile(filepath.Join(name, inputName), input, filePermissions); err != nil {
		return err
	}
	return sandbox.WriteFile(filepath.Join(name, specName), specification, filePermissions)
}

// loadAll reads every snippet directory in a sandbox.
//
// Takes sandbox (safedisk.Sandbox) which is rooted at the suite directory.
// Takes root (string) which is the sandbox's absolute root.
//
// Returns []Snippet which holds the snippets in name order.
// Returns error when a snippet is malformed.
func loadAll(sandbox safedisk.Sandbox, root string) ([]Snippet, error) {
	entries, err := sandbox.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	var snippets []Snippet
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		snippet, loadError := loadOne(sandbox, root, entry.Name())
		if loadError != nil {
			return nil, loadError
		}
		snippets = append(snippets, snippet)
	}
	slices.SortFunc(snippets, func(left, right Snippet) int { return strings.Compare(left.Name, right.Name) })
	return snippets, nil
}

// loadOne reads one snippet directory.
//
// Takes sandbox (safedisk.Sandbox) which is rooted at the suite directory.
// Takes root (string) which is the sandbox's absolute root.
// Takes name (string) which is the directory name.
//
// Returns Snippet which is the snippet.
// Returns error which wraps ErrInvalidSnippet for missing input, invalid specifications
// or unreadable files. A missing expected.txt is allowed.
func loadOne(sandbox safedisk.Sandbox, root, name string) (Snippet, error) {
	snippet := Snippet{Name: name, Path: filepath.Join(root, name, inputName), Spec: Spec{Description: "", GOARCH: "", Origin: "", KnownBug: ""}, Input: nil, Expected: nil}
	input, _, err := sandbox.ReadFileLimit(filepath.Join(name, inputName), maximumSnippetBytes)
	if err != nil {
		return snippet, fmt.Errorf("%w: %s: %w", ErrInvalidSnippet, name, err)
	}
	specification, _, err := sandbox.ReadFileLimit(filepath.Join(name, specName), maximumSnippetBytes)
	if err != nil {
		return snippet, fmt.Errorf("%w: %s: %w", ErrInvalidSnippet, name, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(specification))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snippet.Spec); err != nil {
		return snippet, fmt.Errorf("%w: %s: %s: %w", ErrInvalidSnippet, name, specName, err)
	}
	if snippet.Spec.Description == "" || snippet.Spec.GOARCH == "" {
		return snippet, fmt.Errorf("%w: %s: %s needs a description and a goarch", ErrInvalidSnippet, name, specName)
	}
	expected, _, err := sandbox.ReadFileLimit(filepath.Join(name, expectedName), maximumSnippetBytes)
	switch {
	case err == nil:
		snippet.Expected = expected
	case !errors.Is(err, fs.ErrNotExist):
		return snippet, fmt.Errorf("%w: %s: %w", ErrInvalidSnippet, name, err)
	}
	snippet.Input = input
	return snippet, nil
}

// renderTokens writes the preprocessed tokens grouped by the line the Go assembler
// reports for them.
//
// Takes builder (*strings.Builder) which receives the text.
// Takes tokens ([]token.Token) which is the preprocessed stream.
func renderTokens(builder *strings.Builder, tokens []token.Token) {
	line, started := 0, false
	for _, current := range tokens {
		if current.Kind == token.EOF || current.Kind == token.Newline {
			continue
		}
		currentLine := current.Site().Start().Line
		if current.Expansion != nil {
			currentLine = current.Expansion.GoLine()
		}
		if !started || currentLine != line {
			if started {
				builder.WriteByte('\n')
			}
			builder.WriteString("L" + strconv.Itoa(currentLine))
			line, started = currentLine, true
		}
		builder.WriteString(" " + strconv.Quote(current.Text))
	}
	if started {
		builder.WriteByte('\n')
	}
}

// operatingSystem selects js for wasm and linux for all other architectures.
//
// Takes goarch (string) which is the architecture.
//
// Returns string which is the operating system.
func operatingSystem(goarch string) string {
	if goarch == "wasm" {
		return "js"
	}
	return "linux"
}
