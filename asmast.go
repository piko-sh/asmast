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

package asmast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/include"
	"piko.sh/asmast/internal/limitread"
	"piko.sh/asmast/parser"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/source"
)

// closingOpener is an include opener that holds resources until it is closed.
type closingOpener interface {
	preprocess.IncludeOpener

	io.Closer
}

// resolveArchitecture uses the explicit architecture, then GOARCH, then the file name.
//
// Takes name (string) which supplies the fallback architecture suffix.
//
// Returns *arch.Architecture which describes the target.
// Returns error which wraps ErrNoArchitecture for a missing target or ErrInvalidOption
// for an unsupported target.
func (c *config) resolveArchitecture(name string) (*arch.Architecture, error) {
	if c.architecture != nil {
		return c.architecture, nil
	}
	goarch := c.context.GOARCH
	if goarch == "" {
		goarch = goenv.ArchitectureOf(name)
	}
	if goarch == "" {
		return nil, fmt.Errorf("%w: %s", ErrNoArchitecture, name)
	}
	architecture, err := architectures.New(goarch, arch.WithShared(c.shared || c.dynlink))
	if err != nil {
		return nil, fmt.Errorf(wrapTwoFormat, ErrInvalidOption, err)
	}
	return architecture, nil
}

// allDefines returns the environment's -D flags followed by the extra ones.
//
// Returns []string which holds the flags.
func (c *config) allDefines() []string {
	var defines []string
	if !c.noEnvironmentDefines {
		defines = c.context.AssemblerDefines(c.packagePath, c.dynlink)
		if c.abiSelectorsAllowed() && !goenv.AllowsABISelectors(c.packagePath) {
			for _, experiment := range c.context.Experiments() {
				defines = append(defines, "GOEXPERIMENT_"+experiment)
			}
		}
	}
	return append(defines, c.defines...)
}

// allIncludeDirectories returns the extra -I directories followed by the defaults.
//
// Returns []string which holds the directories.
func (c *config) allIncludeDirectories() []string {
	directories := append([]string(nil), c.includeDirectories...)
	if !c.noDefaultIncludes {
		directories = append(directories, objectDirectory, include.Directory)
	}
	return directories
}

// includeOpener tries go_asm.h and the bundled headers before the configured opener.
//
// Returns preprocess.IncludeOpener which searches in that order.
func (c *config) includeOpener() preprocess.IncludeOpener {
	header := c.goAsmHeader
	if header == nil {
		header = []byte{}
	}
	virtual := preprocess.MapOpener{path.Join(objectDirectory, "go_asm.h"): header}
	return preprocess.ChainOpener{virtual, include.Opener{}, c.opener}
}

// abiSelectorsAllowed checks the explicit override before the package policy.
//
// Returns bool which reports whether the parser accepts ABI selectors.
func (c *config) abiSelectorsAllowed() bool {
	if c.allowABI != nil {
		return *c.allowABI
	}
	return goenv.AllowsABISelectors(c.packagePath)
}

// ParseFile parses a copy of the supplied assembly source.
//
// By default, #include can read go_asm.h, bundled headers and regular files confined to
// the source directory and WithIncludeDirectories roots. A bare name uses the working
// directory. File system and volume roots are skipped. Use
// WithOpener(preprocess.OSOpener{}) only for trusted source because it allows any host
// path.
//
// Takes name (string) which supplies the file name for positions, include searches and
// architecture detection.
// Takes content ([]byte) which contains the assembly source.
// Takes options (...Option) which configure the parse.
//
// Returns *ast.File which holds the syntax tree and source diagnostics, or nil on error.
// Returns error which reports invalid options, an unresolved architecture, oversized
// input, cancellation or failure to prepare or close the include sandboxes.
func ParseFile(ctx context.Context, name string, content []byte, options ...Option) (*ast.File, error) {
	settings, architecture, err := prepareConfig(name, options, nil)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > settings.maximumFileSize {
		return nil, fmt.Errorf("%w: %s is %d bytes, more than %d; raise it with WithMaximumFileSize", ErrInputTooLarge, name, len(content), settings.maximumFileSize)
	}
	if settings.opener != nil {
		return parseContent(ctx, name, content, &settings, architecture)
	}
	rooted, err := preprocess.NewRootedOpener(append([]string{filepath.Dir(name)}, settings.includeDirectories...)...)
	if err != nil {
		return nil, fmt.Errorf(wrapTwoFormat, ErrRead, err)
	}
	return parseAndClose(ctx, name, content, &settings, architecture, rooted)
}

// ParseFS reads and parses a regular file from fsys.
//
// Includes use the same file system unless WithOpener supplies a non-nil opener. ParseFS
// and the default file system opener check file types before opening files. If a named
// pipe replaces a file between those operations, opening the pipe can block even after
// cancellation. On Unix, prefer ParseFile with its default opener for directories that
// may change during parsing.
//
// Takes fsys (fs.FS) which provides the source file.
// Takes name (string) which is the path in fsys.
// Takes options (...Option) which configure the parse.
//
// Returns *ast.File which holds the syntax tree and source diagnostics, or nil on error.
// Returns error which reports invalid settings, an unresolved architecture, oversized
// input, cancellation or failure to read or close the source file.
func ParseFS(ctx context.Context, fsys fs.FS, name string, options ...Option) (*ast.File, error) {
	if fsys == nil {
		return nil, fmt.Errorf("%w: nil file system", ErrInvalidOption)
	}
	settings, architecture, err := prepareConfig(name, options, preprocess.FSOpener{FS: fsys})
	if err != nil {
		return nil, err
	}
	info, err := fs.Stat(fsys, name)
	if err != nil {
		return nil, fmt.Errorf(wrapTwoFormat, ErrRead, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrRead, name)
	}
	file, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf(wrapTwoFormat, ErrRead, err)
	}
	content, readError := limitread.All(file, settings.maximumFileSize)
	closeError := file.Close()
	switch {
	case errors.Is(readError, limitread.ErrTooLarge):
		return nil, fmt.Errorf("%w: %s is more than %d bytes; raise it with WithMaximumFileSize", ErrInputTooLarge, name, settings.maximumFileSize)
	case readError != nil:
		return nil, fmt.Errorf(wrapTwoFormat, ErrRead, readError)
	case closeError != nil:
		return nil, fmt.Errorf(wrapTwoFormat, ErrRead, closeError)
	}
	return parseContent(ctx, name, content, &settings, architecture)
}

// parseAndClose installs the include opener in settings and closes it after parsing.
//
// Takes name (string) which is the file name.
// Takes content ([]byte) which contains the assembly source.
// Takes settings (*config) which holds the validated settings.
// Takes architecture (*arch.Architecture) which describes the target.
// Takes opener (closingOpener) which opens include files.
//
// Returns *ast.File which holds the parse result, or nil if parsing or closing fails.
// Returns error which joins any parse error with an ErrRead error if closing fails.
func parseAndClose(ctx context.Context, name string, content []byte, settings *config, architecture *arch.Architecture, opener closingOpener) (*ast.File, error) {
	settings.opener = opener
	file, parseError := parseContent(ctx, name, content, settings, architecture)
	if closeError := opener.Close(); closeError != nil {
		return nil, errors.Join(parseError, fmt.Errorf(wrapTwoFormat, ErrRead, closeError))
	}
	return file, parseError
}

// prepareConfig validates the options and resolves the target architecture.
//
// Takes name (string) which supplies the fallback architecture suffix.
// Takes options ([]Option) which configure the parse.
// Takes defaultOpener (preprocess.IncludeOpener) which replaces a nil opener and may
// itself be nil.
//
// Returns config which holds the validated settings.
// Returns *arch.Architecture which describes the target.
// Returns error which reports invalid options or a missing or unsupported target.
func prepareConfig(name string, options []Option, defaultOpener preprocess.IncludeOpener) (config, *arch.Architecture, error) {
	settings, err := newConfig(options)
	if err != nil {
		return config{}, nil, err
	}
	if err := settings.validate(); err != nil {
		return config{}, nil, err
	}
	if settings.opener == nil {
		settings.opener = defaultOpener
	}
	architecture, err := settings.resolveArchitecture(name)
	if err != nil {
		return config{}, nil, err
	}
	return settings, architecture, nil
}

// parseContent preprocesses the source and parses the resulting tokens.
//
// When parsing stops before a fatal preprocessor error, the earlier parser failure takes
// precedence. The file retains preprocessor warnings.
//
// Takes name (string) which is the file name.
// Takes content ([]byte) which contains the assembly source.
// Takes settings (*config) which receives the resolved GOARCH.
// Takes architecture (*arch.Architecture) which describes the target.
//
// Returns *ast.File which holds the syntax tree and sorted diagnostics.
// Returns error which wraps ErrCancelled and the cause on cancellation or
// ErrInvalidOption for an invalid parser configuration.
func parseContent(ctx context.Context, name string, content []byte, settings *config, architecture *arch.Architecture) (*ast.File, error) {
	goarch := architecture.Info().GOARCH
	settings.context.GOARCH = goarch
	file := source.NewFile(name, content)
	preprocessed, err := preprocess.Run(ctx, file, preprocess.Options{
		Opener:                   settings.includeOpener(),
		Defines:                  settings.allDefines(),
		IncludeDirectories:       settings.allIncludeDirectories(),
		MaximumTokens:            settings.maximumTokens,
		MaximumTokenReads:        settings.maximumTokenReads,
		MaximumScanWarnings:      settings.maximumScanWarnings,
		MaximumIncludeBytes:      settings.maximumFileSize,
		MaximumTotalIncludeBytes: settings.maximumTotalIncludeBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrCancelled, name, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrCancelled, name, context.Cause(ctx))
	}
	parsed, err := parser.Parse(preprocessed.Tokens, parser.Options{
		Architecture:      architecture,
		PackagePath:       settings.packagePath,
		AllowABISelectors: settings.abiSelectorsAllowed(),
		Truncated:         preprocessed.Fatal,
		Mode:              settings.mode,
		MaximumDepth:      settings.maximumExpressionDepth,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalidOption, name, err)
	}
	preprocessDiagnostics := preprocessed.Diagnostics
	if preprocessed.Fatal && parsed.Stopped {
		preprocessDiagnostics = preprocessDiagnostics.Without(diag.SeverityError)
	}
	diagnostics := make(diag.List, 0, len(preprocessDiagnostics)+len(parsed.Diagnostics))
	diagnostics = append(diagnostics, preprocessDiagnostics...)
	diagnostics = append(diagnostics, parsed.Diagnostics...)
	diagnostics.Sort()
	return &ast.File{
		Source:      file,
		Macros:      preprocessed.Macros,
		Tokens:      preprocessed.Tokens,
		Statements:  parsed.Statements,
		Comments:    preprocessed.Comments,
		Directives:  preprocessed.Directives,
		Disabled:    preprocessed.Disabled,
		Includes:    preprocessed.Includes,
		Diagnostics: diagnostics,
		GOARCH:      goarch,
		PackagePath: settings.packagePath,
	}, nil
}
