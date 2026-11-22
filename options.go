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
	"bytes"
	"cmp"
	"fmt"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/goenv"
	"piko.sh/asmast/parser"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/scanner"
)

const (
	// objectDirectory names the virtual include directory for go_asm.h.
	objectDirectory = "$WORK/b001"

	// defaultGOOS is the operating system used when none is given.
	defaultGOOS = "linux"

	// wrapTwoFormat wraps an error with a sentinel.
	wrapTwoFormat = "%w: %w"

	// DefaultMaximumFileSize limits the source file and each include separately, in bytes.
	DefaultMaximumFileSize = preprocess.DefaultMaximumIncludeBytes

	// DefaultMaximumTotalIncludeBytes is the default cap, in bytes, on the cumulative size
	// of the files one parse includes.
	DefaultMaximumTotalIncludeBytes = preprocess.DefaultMaximumTotalIncludeBytes

	// DefaultMaximumTokens limits the number of tokens the preprocessor emits by default.
	DefaultMaximumTokens = preprocess.DefaultMaximumTokens

	// DefaultMaximumTokenReads is the default cap on the tokens and comments the
	// preprocessor reads across all files, including macro expansions and tokens skipped in
	// disabled regions.
	DefaultMaximumTokenReads = preprocess.DefaultMaximumTokenReads

	// DefaultMaximumScanWarnings is the default cap on the scanner warnings reported for
	// each file.
	DefaultMaximumScanWarnings = scanner.DefaultMaximumDiagnostics

	// DefaultMaximumExpressionDepth is the default cap on the nesting of a constant
	// expression, which bounds the parser's recursion.
	DefaultMaximumExpressionDepth = parser.DefaultMaximumDepth

	// MaximumExpressionDepthCeiling is the highest expression nesting cap
	// WithMaximumExpressionDepth accepts.
	MaximumExpressionDepthCeiling = parser.MaximumDepthCeiling
)

// Option configures a parse.
type Option func(*config)

// config holds the settings of one parse.
type config struct {
	// architecture overrides the architecture chosen from the context or file name.
	architecture *arch.Architecture

	// opener opens include files or defaults to the parse function's opener when nil.
	opener preprocess.IncludeOpener

	// allowABI overrides whether ABI selectors are allowed.
	allowABI *bool

	// goAsmHeader is the content served as go_asm.h, nil for an empty header.
	goAsmHeader []byte

	// context holds the build settings and leaves GOARCH empty for file name detection.
	context goenv.Context

	// packagePath is the -p import path.
	packagePath string

	// defines holds extra -D flags.
	defines []string

	// includeDirectories holds extra -I directories, searched before the defaults.
	includeDirectories []string

	// maximumTokens caps the preprocessed token stream.
	maximumTokens int

	// maximumTokenReads caps the tokens and comments the preprocessor reads.
	maximumTokenReads int

	// maximumScanWarnings caps the scanner warnings reported for each file.
	maximumScanWarnings int

	// maximumFileSize caps the parsed file and each include, in bytes.
	maximumFileSize int64

	// maximumTotalIncludeBytes caps the cumulative size of the included files, in bytes.
	maximumTotalIncludeBytes int64

	// maximumExpressionDepth caps the nesting of constant expressions.
	maximumExpressionDepth int

	// mode selects strict or tolerant parsing.
	mode parser.Mode

	// shared selects -shared.
	shared bool

	// dynlink selects -dynlink.
	dynlink bool

	// noEnvironmentDefines drops the -D flags cmd/go would pass.
	noEnvironmentDefines bool

	// noDefaultIncludes drops the default include directories.
	noDefaultIncludes bool
}

// newConfig applies options to the defaults.
//
// Takes options ([]Option) which are the options to apply.
//
// Returns config which holds the result.
// Returns error which wraps ErrInvalidOption when any option is nil.
func newConfig(options []Option) (config, error) {
	settings := config{
		architecture:             nil,
		opener:                   nil,
		allowABI:                 nil,
		goAsmHeader:              nil,
		context:                  goenv.Default(defaultGOOS, ""),
		packagePath:              "",
		defines:                  nil,
		includeDirectories:       nil,
		maximumTokens:            DefaultMaximumTokens,
		maximumTokenReads:        DefaultMaximumTokenReads,
		maximumScanWarnings:      DefaultMaximumScanWarnings,
		maximumFileSize:          DefaultMaximumFileSize,
		maximumTotalIncludeBytes: DefaultMaximumTotalIncludeBytes,
		maximumExpressionDepth:   DefaultMaximumExpressionDepth,
		mode:                     parser.Strict,
		shared:                   false,
		dynlink:                  false,
		noEnvironmentDefines:     false,
		noDefaultIncludes:        false,
	}
	for _, option := range options {
		if option == nil {
			return config{}, fmt.Errorf("%w: nil option", ErrInvalidOption)
		}
		option(&settings)
	}
	return settings, nil
}

// validate checks the parse limits, build context and architecture flags.
//
// Returns error which wraps ErrInvalidOption for invalid limits, an invalid context or
// conflicting architecture flags.
func (c *config) validate() error {
	if c.maximumTokens < 0 || c.maximumTokenReads < 0 || c.maximumScanWarnings < 0 ||
		c.maximumFileSize < 0 || c.maximumTotalIncludeBytes < 0 || c.maximumExpressionDepth < 0 {
		return fmt.Errorf("%w: limits may not be negative", ErrInvalidOption)
	}
	if c.maximumExpressionDepth > MaximumExpressionDepthCeiling {
		return fmt.Errorf("%w: expression depth %d is above the ceiling of %d", ErrInvalidOption, c.maximumExpressionDepth, MaximumExpressionDepthCeiling)
	}
	if err := c.context.Validate(); err != nil {
		return fmt.Errorf(wrapTwoFormat, ErrInvalidOption, err)
	}
	if c.architecture != nil && (c.shared || c.dynlink) {
		return fmt.Errorf("%w: WithArchitecture cannot be combined with WithShared or WithDynlink", ErrInvalidOption)
	}
	return nil
}

// WithGOARCH selects the architecture by name, keeping the other context settings.
//
// Takes goarch (string) which is the architecture, such as "amd64" or "wasm".
//
// Returns Option which sets GOARCH.
func WithGOARCH(goarch string) Option {
	return func(settings *config) {
		settings.context.GOARCH = goarch
	}
}

// WithGOOS selects the operating system, which decides the GOOS_ macro. The default is
// linux.
//
// Takes goos (string) which is the operating system.
//
// Returns Option which sets GOOS.
func WithGOOS(goos string) Option {
	return func(settings *config) {
		settings.context.GOOS = goos
	}
}

// WithContext sets the whole build configuration.
//
// Takes context (goenv.Context) which supplies the target and build settings.
//
// Returns Option which replaces the build configuration.
func WithContext(context goenv.Context) Option {
	return func(settings *config) {
		settings.context = context
	}
}

// WithArchitecture overrides the target selected by GOARCH or the file name. A non-nil
// architecture conflicts with WithShared and WithDynlink.
//
// Takes architecture (*arch.Architecture) which supplies the target or clears the
// override when nil.
//
// Returns Option which sets the architecture override.
func WithArchitecture(architecture *arch.Architecture) Option {
	return func(settings *config) {
		settings.architecture = architecture
	}
}

// WithPackagePath sets the import path, as -p does. It prefixes symbols written with a
// leading middle dot (U+00B7) and decides whether ABI selectors are allowed.
//
// Takes path (string) which is the import path.
//
// Returns Option which sets the package path.
func WithPackagePath(path string) Option {
	return func(settings *config) {
		settings.packagePath = path
	}
}

// WithDefines adds -D flags in the Go assembler's "NAME" or "NAME=VALUE" form.
//
// Takes defines (...string) which lists the macros in definition order.
//
// Returns Option which appends the macro definitions.
func WithDefines(defines ...string) Option {
	return func(settings *config) {
		settings.defines = append(settings.defines, defines...)
	}
}

// WithoutEnvironmentDefines drops the GOOS_, GOARCH_ and other -D flags cmd/go would
// pass, leaving only those given with WithDefines.
//
// Returns Option which disables implicit definitions.
func WithoutEnvironmentDefines() Option {
	return func(settings *config) {
		settings.noEnvironmentDefines = true
	}
}

// WithIncludeDirectories adds -I directories, searched after the file's own directory and
// before the defaults. Under ParseFile's default opener each one is also a sandbox root,
// except a file system or volume root, which confines nothing and is skipped.
//
// Takes directories (...string) which lists the search paths in order.
//
// Returns Option which appends the search directories.
func WithIncludeDirectories(directories ...string) Option {
	return func(settings *config) {
		settings.includeDirectories = append(settings.includeDirectories, directories...)
	}
}

// WithoutDefaultIncludes removes the go_asm.h and bundled header directories from the
// default search path.
//
// Returns Option which disables both directories.
func WithoutDefaultIncludes() Option {
	return func(settings *config) {
		settings.noDefaultIncludes = true
	}
}

// WithOpener selects the fallback opener after go_asm.h and the bundled headers. Use
// preprocess.OSOpener only for trusted source because it allows any host path.
//
// Takes opener (preprocess.IncludeOpener) which opens include files or restores the
// default for ParseFile or ParseFS when nil.
//
// Returns Option which sets the include opener.
func WithOpener(opener preprocess.IncludeOpener) Option {
	return func(settings *config) {
		settings.opener = opener
	}
}

// WithGoAsmHeader copies the header produced by the Go compiler's -asmhdr flag.
//
// Takes content ([]byte) which supplies the definitions for go_asm.h.
//
// Returns Option which replaces the default empty header.
func WithGoAsmHeader(content []byte) Option {
	cloned := bytes.Clone(content)
	return func(settings *config) {
		settings.goAsmHeader = cloned
	}
}

// WithShared selects -shared, which reserves extra registers on some architectures.
//
// Returns Option which enables shared linking.
func WithShared() Option {
	return func(settings *config) {
		settings.shared = true
	}
}

// WithDynlink selects -dynlink, which implies -shared.
//
// Returns Option which enables dynamic linking.
func WithDynlink() Option {
	return func(settings *config) {
		settings.dynlink = true
	}
}

// WithABISelectors overrides the package policy for selectors such as <ABIInternal>.
//
// Takes allowed (bool) which permits selectors when true.
//
// Returns Option which sets the selector policy.
func WithABISelectors(allowed bool) Option {
	return func(settings *config) {
		settings.allowABI = new(allowed)
	}
}

// WithMaximumTokens limits the tokens the preprocessor emits. Exceeding the limit stops
// preprocessing with a fatal diagnostic.
//
// Zero selects DefaultMaximumTokens. Negative limits are invalid.
//
// Takes maximum (int) which sets the limit.
//
// Returns Option which sets the output token limit.
func WithMaximumTokens(maximum int) Option {
	return func(settings *config) {
		settings.maximumTokens = cmp.Or(maximum, DefaultMaximumTokens)
	}
}

// WithMaximumTokenReads limits the tokens and comments read across all files, including
// macro expansions and skipped regions. Exceeding the limit stops preprocessing with a
// fatal diagnostic.
//
// Zero selects DefaultMaximumTokenReads. Negative limits are invalid.
//
// Takes maximum (int) which sets the limit.
//
// Returns Option which sets the token read limit.
func WithMaximumTokenReads(maximum int) Option {
	return func(settings *config) {
		settings.maximumTokenReads = cmp.Or(maximum, DefaultMaximumTokenReads)
	}
}

// WithMaximumScanWarnings limits scanner warnings per file. A single notice reports the
// suppression of further warnings.
//
// Zero selects DefaultMaximumScanWarnings. Negative limits are invalid.
//
// Takes maximum (int) which sets the limit.
//
// Returns Option which sets the scanner warning limit.
func WithMaximumScanWarnings(maximum int) Option {
	return func(settings *config) {
		settings.maximumScanWarnings = cmp.Or(maximum, DefaultMaximumScanWarnings)
	}
}

// WithMaximumFileSize limits the size of each file in bytes.
//
// An oversized source file returns ErrInputTooLarge. An oversized include stops
// preprocessing with a fatal diagnostic.
//
// Zero selects DefaultMaximumFileSize. Negative limits are invalid.
//
// Takes maximum (int64) which sets the limit.
//
// Returns Option which sets the file size limit.
func WithMaximumFileSize(maximum int64) Option {
	return func(settings *config) {
		settings.maximumFileSize = cmp.Or(maximum, DefaultMaximumFileSize)
	}
}

// WithMaximumTotalIncludeBytes limits the combined size of all includes in bytes.
// Exceeding the limit stops preprocessing with a fatal diagnostic.
//
// Zero selects DefaultMaximumTotalIncludeBytes. Negative limits are invalid.
//
// Takes maximum (int64) which sets the limit.
//
// Returns Option which sets the total include size limit.
func WithMaximumTotalIncludeBytes(maximum int64) Option {
	return func(settings *config) {
		settings.maximumTotalIncludeBytes = cmp.Or(maximum, DefaultMaximumTotalIncludeBytes)
	}
}

// WithMaximumExpressionDepth limits constant expression nesting. Each pair of parentheses
// counts as two levels and each unary operator counts as one.
//
// Zero selects DefaultMaximumExpressionDepth. Negative limits and limits above
// MaximumExpressionDepthCeiling are invalid.
//
// Takes maximum (int) which sets the limit.
//
// Returns Option which sets the expression depth limit.
func WithMaximumExpressionDepth(maximum int) Option {
	return func(settings *config) {
		settings.maximumExpressionDepth = cmp.Or(maximum, DefaultMaximumExpressionDepth)
	}
}

// WithTolerant lets parsing resume on the next line when a statement starts with a
// non-identifier.
//
// The parser reports problems as warnings and keeps operands on unknown instructions.
// Fatal preprocessor errors still end the token stream.
//
// Returns Option which enables tolerant parsing.
func WithTolerant() Option {
	return func(settings *config) {
		settings.mode = parser.Tolerant
	}
}
