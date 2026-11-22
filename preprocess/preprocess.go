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

package preprocess

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"piko.sh/asmast/diag"
	"piko.sh/asmast/scanner"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const (
	// DefaultMaximumTokens caps the number of output tokens by default.
	DefaultMaximumTokens = 1 << 20

	// DefaultMaximumTokenReads is the default cap on the tokens and comments a run reads,
	// including macro expansions and tokens skipped in disabled regions.
	DefaultMaximumTokenReads = 1 << 24

	// DefaultMaximumIncludeBytes is the default cap on the size of each included file.
	DefaultMaximumIncludeBytes int64 = 64 << 20

	// DefaultMaximumTotalIncludeBytes is the default cap on the cumulative size of the files
	// one run includes.
	DefaultMaximumTotalIncludeBytes int64 = 256 << 20

	// maximumNesting is the Go assembler's limit on nested macro expansions per token.
	maximumNesting = 100

	// maximumStack is the Go assembler's limit on the depth of the input stack.
	maximumStack = 100

	// CodePreprocess is the code of every preprocessor diagnostic.
	CodePreprocess diag.Code = "ASM200"

	// commandLineName is the file name the Go assembler gives -D values.
	commandLineName = "command line"

	// wordDefine is the #define directive word.
	wordDefine = "define"

	// wordUndef is the #undef directive word.
	wordUndef = "undef"

	// wordIfdef is the #ifdef directive word.
	wordIfdef = "ifdef"

	// wordIfndef is the #ifndef directive word.
	wordIfndef = "ifndef"

	// wordElse is the #else directive word.
	wordElse = "else"

	// wordEndif is the #endif directive word.
	wordEndif = "endif"

	// wordInclude is the #include directive word.
	wordInclude = "include"

	// wordLine is the #line directive word.
	wordLine = "line"

	// tokenLimitFormat reports a run that produced MaximumTokens tokens.
	tokenLimitFormat = "token limit of %d exceeded; raise it with asmast.WithMaximumTokens (preprocess.Options.MaximumTokens)"

	// readLimitFormat reports a run that read MaximumTokenReads tokens and comments.
	readLimitFormat = "token read limit of %d exceeded by macro expansion, comments or skipped code; " +
		"raise it with asmast.WithMaximumTokenReads (preprocess.Options.MaximumTokenReads)"

	// includeSizeFormat reports an include larger than MaximumIncludeBytes.
	includeSizeFormat = "%w; raise it with asmast.WithMaximumFileSize (preprocess.Options.MaximumIncludeBytes)"

	// outsideRootsFormat reports an include whose every candidate lies outside the
	// RootedOpener's roots.
	outsideRootsFormat = "%w: %q is outside the include roots; add its directory with " +
		"asmast.WithIncludeDirectories, or for trusted source read any host path with " +
		"asmast.WithOpener(preprocess.OSOpener{})"

	// cancellationInterval is how many token and comment reads pass between cancellation
	// checks.
	cancellationInterval = 1 << 12

	// wrapTwoFormat wraps an error with a sentinel.
	wrapTwoFormat = "%w: %w"

	// totalIncludeFormat reports includes that would pass MaximumTotalIncludeBytes.
	totalIncludeFormat = "%w: the included files would exceed %d bytes in total; " +
		"raise it with asmast.WithMaximumTotalIncludeBytes (preprocess.Options.MaximumTotalIncludeBytes)"
)

// Options configures a preprocessor run.
//
// Non-positive limits select the defaults. Exceeding a token or include limit stops the
// run with a fatal diagnostic.
type Options struct {
	// Opener opens include files. A nil opener rejects every include.
	Opener IncludeOpener

	// Defines holds -D flags in the Go assembler's syntax, "NAME" or "NAME=VALUE".
	Defines []string

	// IncludeDirectories holds the -I search directories, tried after the directory of the
	// top-level file.
	IncludeDirectories []string

	// MaximumTokens caps the number of output tokens excluding EOF.
	MaximumTokens int

	// MaximumTokenReads limits work across files, including comments, macro expansions and
	// tokens in disabled branches.
	MaximumTokenReads int

	// MaximumScanWarnings caps scanner warnings per file and defaults to
	// scanner.DefaultMaximumDiagnostics.
	MaximumScanWarnings int

	// MaximumIncludeBytes caps the size of each included file in bytes.
	MaximumIncludeBytes int64

	// MaximumTotalIncludeBytes caps the total bytes included in one run.
	MaximumTotalIncludeBytes int64
}

// DirectiveKind names a preprocessor directive.
type DirectiveKind uint8

const (
	// DirectiveDefine is #define.
	DirectiveDefine DirectiveKind = iota

	// DirectiveUndef is #undef.
	DirectiveUndef

	// DirectiveIfdef is #ifdef.
	DirectiveIfdef

	// DirectiveIfndef is #ifndef.
	DirectiveIfndef

	// DirectiveElse is #else.
	DirectiveElse

	// DirectiveEndif is #endif.
	DirectiveEndif

	// DirectiveInclude is #include.
	DirectiveInclude

	// DirectiveLine is #line.
	DirectiveLine

	// DirectiveUnknown marks an unrecognised directive word.
	DirectiveUnknown
)

var (
	// directiveWords spells each directive, indexed by DirectiveKind.
	directiveWords = [...]string{
		DirectiveDefine: wordDefine, DirectiveUndef: wordUndef, DirectiveIfdef: wordIfdef, DirectiveIfndef: wordIfndef,
		DirectiveElse: wordElse, DirectiveEndif: wordEndif, DirectiveInclude: wordInclude, DirectiveLine: wordLine,
		DirectiveUnknown: "unknown",
	}

	// directiveKinds maps each directive word to its kind.
	directiveKinds = map[string]DirectiveKind{
		wordDefine: DirectiveDefine, wordUndef: DirectiveUndef, wordIfdef: DirectiveIfdef, wordIfndef: DirectiveIfndef,
		wordElse: DirectiveElse, wordEndif: DirectiveEndif, wordInclude: DirectiveInclude, wordLine: DirectiveLine,
	}
)

// String names the directive.
//
// Returns string which is the directive word or "unknown" for an unrecognised kind.
func (k DirectiveKind) String() string {
	if int(k) < len(directiveWords) {
		return directiveWords[k]
	}
	return "unknown"
}

// Directive records one preprocessor directive.
type Directive struct {
	// Hash is the location of the '#'.
	Hash source.Location

	// Name holds the macro name, include path or #line file name.
	Name string

	// Word is the directive word as written, such as "define".
	Word string

	// Location covers the directive from '#' to its last token.
	Location source.Location

	// Kind classifies the directive.
	Kind DirectiveKind

	// Active is false for a directive skipped inside a disabled region.
	Active bool
}

// Macro is a macro definition.
type Macro struct {
	// Name is the macro name.
	Name string

	// Parameters is nil for an object-like macro. A function-like macro with no parameters
	// has an empty non-nil slice.
	Parameters []string

	// Body holds replacement tokens with middle dots and division slashes replaced. Treat
	// Body as read-only because -D definitions of "1" share storage.
	Body []token.Token

	// Definition is the location of the macro name in its #define, or a zero Location for a
	// -D flag.
	Definition source.Location
}

// Result is the outcome of preprocessing a file.
type Result struct {
	// Macros maps each macro defined at the end of the run to its definition.
	Macros map[string]*Macro

	// Tokens is the token stream the parser reads, ending with EOF.
	Tokens []token.Token

	// Comments groups comments by file in the order the files were opened.
	Comments []scanner.Comment

	// Directives holds every directive seen, including skipped ones.
	Directives []Directive

	// Disabled holds the regions skipped by #ifdef, #ifndef and #else.
	Disabled []source.Location

	// Includes holds each included file in the order it was opened.
	Includes []*source.File

	// Diagnostics holds the scanner warnings and any preprocessor error.
	Diagnostics diag.List

	// Fatal reports whether a preprocessor error stopped the run early.
	Fatal bool
}

// reader supplies tokens from a file or macro expansion.
type reader interface {
	// next returns the next token, or EOF at the end of this reader.
	//
	// Returns token.Token which is the next token.
	next() token.Token

	// adjacent reports whether the token after previous starts right where previous ended,
	// which decides whether a #define takes parameters.
	//
	// Takes previous (token.Token) which is the earlier token.
	// Takes next (token.Token) which is the following token.
	//
	// Returns bool which is true when the two touch.
	adjacent(previous, next token.Token) bool
}

// fileReader reads tokens from a file.
type fileReader struct {
	// scanner is the file's scanner.
	scanner *scanner.Scanner
}

// next returns the scanner's next token.
//
// Returns token.Token which is the next token.
func (r *fileReader) next() token.Token {
	return r.scanner.Next()
}

// adjacent reports whether next starts at the offset where previous ended.
//
// Takes previous (token.Token) which is the earlier token.
// Takes next (token.Token) which is the following token.
//
// Returns bool which is true when the two touch.
func (*fileReader) adjacent(previous, next token.Token) bool {
	return previous.File == next.File && previous.Span.End == next.Span.Start
}

// sliceReader replays the tokens of a macro expansion.
type sliceReader struct {
	// frame is stamped onto every returned token when non-nil.
	frame *source.Expansion

	// tokens holds the expansion being replayed.
	tokens []token.Token

	// buffer is a reusable scratch slice owned by this reader for substituted expansions.
	buffer []token.Token

	// end is the EOF token returned after the last token.
	end token.Token

	// position is the index of the next token.
	position int
}

// next returns the next expansion token.
//
// Returns token.Token which is the next token, or EOF after the last.
func (r *sliceReader) next() token.Token {
	if r.position >= len(r.tokens) {
		return r.end
	}
	next := r.tokens[r.position]
	r.position++
	if r.frame != nil {
		next.Expansion = r.frame
	}
	return next
}

// adjacent reports true, because the Go assembler's Slice reports its token index as the
// column, so consecutive tokens always look adjacent.
//
// Returns bool which is always true.
func (*sliceReader) adjacent(_, _ token.Token) bool {
	return true
}

// preprocessor holds the state of one run.
type preprocessor struct {
	// opener opens include files.
	opener IncludeOpener

	// cancelled is the cause that stopped the run when its context ended, nil otherwise.
	cancelled error

	// macros holds the defined macros.
	macros map[string]*Macro

	// lastText is the text of the most recent token returned by next.
	lastText string

	// argSlices holds per-parameter views into argTokens during one macro invocation.
	argSlices [][]token.Token

	// freeReaders holds exhausted slice readers for reuse within this run.
	freeReaders []*sliceReader

	// argTokens holds scratch tokens while reading a function-like macro's arguments.
	argTokens []token.Token

	// stack holds input readers with the active reader last.
	stack []reader

	// expansionChunk holds unused slots of the current source.Expansion slab.
	expansionChunk []source.Expansion

	// macroChunk holds unused slots of the current Macro slab.
	macroChunk []Macro

	// macroTokenChunk holds unused slots of the current stored macro body slab.
	macroTokenChunk []token.Token

	// macroBody holds scratch tokens while parsing one #define body.
	macroBody []token.Token

	// scanners holds every file scanner, to collect comments at the end.
	scanners []*scanner.Scanner

	// searchDirectories holds the include search path.
	searchDirectories []string

	// ifdefStack holds whether each open #ifdef branch is enabled.
	ifdefStack []bool

	// result accumulates the output.
	result Result

	// peekToken is the token held back by a function-like macro used without '('.
	peekToken token.Token

	// lastStack is the most recent token read from the stack.
	lastStack token.Token

	// tokens collects the preprocessed output tokens in pooled pages.
	tokens tokenBuffer

	// options configures the run.
	options Options

	// checkedReads is the value of reads at the last cancellation check.
	checkedReads int

	// disabledOpen is the index of the disabled region being extended, or -1.
	disabledOpen int

	// reads counts token and comment reads against MaximumTokenReads.
	reads int

	// totalIncludeBytes tracks the cumulative bytes read across all #include files.
	totalIncludeBytes int64

	// expansionNextSize is the chunk size for the next source.Expansion slab.
	expansionNextSize int

	// macroNextSize is the chunk size for the next Macro slab.
	macroNextSize int

	// macroTokenNextSize is the chunk size for the next macro body token slab.
	macroTokenNextSize int

	// failed is true once a fatal error has been recorded.
	failed bool

	// peek is true when peekToken is held back.
	peek bool

	// beginningOfLine is true when the next token starts a line.
	beginningOfLine bool
}

// newPreprocessor prepares a run over file.
//
// Takes file (*source.File) which supplies the input, with nil treated as empty.
// Takes options (Options) which configures the run.
//
// Returns *preprocessor which is ready to run.
func newPreprocessor(file *source.File, options Options) *preprocessor {
	if file == nil {
		file = source.NewFile("", nil)
	}
	opener := options.Opener
	if opener == nil {
		opener = MapOpener{}
	}
	options.MaximumTokens = positiveOr(options.MaximumTokens, DefaultMaximumTokens)
	options.MaximumTokenReads = positiveOr(options.MaximumTokenReads, DefaultMaximumTokenReads)
	options.MaximumScanWarnings = positiveOr(options.MaximumScanWarnings, scanner.DefaultMaximumDiagnostics)
	options.MaximumIncludeBytes = positiveOr(options.MaximumIncludeBytes, DefaultMaximumIncludeBytes)
	options.MaximumTotalIncludeBytes = positiveOr(options.MaximumTotalIncludeBytes, DefaultMaximumTotalIncludeBytes)
	state := &preprocessor{
		options:            options,
		opener:             opener,
		macros:             make(map[string]*Macro),
		peekToken:          token.Token{File: nil, Expansion: nil, Text: "", Span: source.Span{Start: 0, End: 0}, Kind: token.EOF},
		lastStack:          token.Token{File: nil, Expansion: nil, Text: "", Span: source.Span{Start: 0, End: 0}, Kind: token.EOF},
		lastText:           "",
		stack:              nil,
		freeReaders:        nil,
		argTokens:          nil,
		argSlices:          nil,
		expansionChunk:     nil,
		macroChunk:         nil,
		macroTokenChunk:    nil,
		macroBody:          nil,
		scanners:           nil,
		searchDirectories:  append([]string{filepath.Dir(file.Name())}, options.IncludeDirectories...),
		ifdefStack:         nil,
		totalIncludeBytes:  0,
		disabledOpen:       -1,
		cancelled:          nil,
		reads:              0,
		checkedReads:       0,
		expansionNextSize:  initialExpansionSlab,
		macroNextSize:      initialMacroSlab,
		macroTokenNextSize: initialMacroTokenSlab,
		failed:             false,
		tokens:             tokenBuffer{current: nil, pages: nil, used: 0, total: 0},
		result: Result{
			Macros:      nil,
			Tokens:      nil,
			Comments:    nil,
			Directives:  nil,
			Disabled:    nil,
			Includes:    nil,
			Diagnostics: nil,
			Fatal:       false,
		},
		peek:            false,
		beginningOfLine: true,
	}
	state.pushFile(file)
	return state
}

// run collects tokens up to but excluding the token that caused a fatal error.
func (p *preprocessor) run(ctx context.Context) {
	p.predefine()
	for !p.failed {
		next := p.next(ctx)
		if p.failed {
			break
		}
		if next.Kind == token.EOF {
			p.tokens.append(next)
			return
		}
		if p.tokens.total >= p.options.MaximumTokens {
			p.fail(next, fmt.Sprintf(tokenLimitFormat, p.options.MaximumTokens))
			break
		}
		p.tokens.append(next)
	}
	p.result.Fatal = true
	p.tokens.append(token.EOFToken(p.lastStack.Site()))
}

// predefine installs -D macros with a default replacement of "1".
func (p *preprocessor) predefine() {
	limit := p.options.MaximumTokenReads
	for _, define := range p.options.Defines {
		name, value := define, "1"
		if index := strings.IndexRune(define, '='); index > 0 {
			name, value = define[:index], define[index+1:]
		}
		if !p.validDefineName(name, limit) {
			return
		}
		bodyTokens, ok := p.defineBody(value, limit)
		if !ok {
			return
		}
		p.macros[name] = p.newMacro(name, nil, bodyTokens, source.Location{File: nil, Span: source.Span{Start: 0, End: 0}})
	}
}

// validDefineName checks that a -D name is a single identifier.
//
// Takes name (string) which is the macro name before '='.
// Takes limit (int) which caps the tokens scanned.
//
// Returns bool which is false after a fatal diagnostic.
func (p *preprocessor) validDefineName(name string, limit int) bool {
	if isSimpleIdentifier(name) {
		return true
	}
	nameTokens, exceeded := tokeniseLimited(name, limit)
	if exceeded {
		p.failReads(p.lastStack)
		return false
	}
	if len(nameTokens) != 1 || nameTokens[0].Kind != token.Identifier || nameTokens[0].Text != name {
		p.result.Diagnostics = append(p.result.Diagnostics, diag.Diagnostic{
			Location: source.Location{File: nil, Span: source.Span{Start: 0, End: 0}},
			Code:     CodePreprocess,
			Message:  fmt.Sprintf("parsing -D: %q is not a valid identifier name", name),
			Related:  nil,
			Severity: diag.SeverityError,
			Stage:    diag.StagePreprocess,
		})
		p.failed = true
		return false
	}
	return true
}

// defineBody tokenises a -D macro value, reusing the shared immutable body for the common
// default value "1".
//
// Takes value (string) which is the value after '=', or "1" when omitted.
// Takes limit (int) which caps the cumulative tokens read.
//
// Returns []token.Token which holds the macro body tokens.
// Returns bool which is false when the token limit was exceeded.
func (p *preprocessor) defineBody(value string, limit int) ([]token.Token, bool) {
	if value == "1" {
		p.reads++
		return commandLineOneBody, true
	}
	bodyTokens, bodyExceeded := tokeniseLimited(value, max(limit-p.reads, 1))
	if bodyExceeded {
		p.failReads(p.lastStack)
		return nil, false
	}
	p.reads += len(bodyTokens)
	return bodyTokens, true
}

// pushFile adds a scanner that counts comments against the remaining read budget.
//
// Takes file (*source.File) which is the file to read.
func (p *preprocessor) pushFile(file *source.File) {
	report := func(diagnostic diag.Diagnostic) {
		p.result.Diagnostics = append(p.result.Diagnostics, diagnostic)
	}
	fileScanner := scanner.New(file, report,
		scanner.WithMaximumTokens(max(p.options.MaximumTokenReads-p.reads, 1)),
		scanner.WithCommentTokens(),
		scanner.WithMaximumDiagnostics(p.options.MaximumScanWarnings),
		scanner.WithLimitHandler(func(span source.Span) {
			p.failReads(token.EOFToken(source.Location{File: file, Span: span}))
		}))
	p.scanners = append(p.scanners, fileScanner)
	p.stack = append(p.stack, &fileReader{scanner: fileScanner})
}

// push pushes a reader, enforcing the Go assembler's stack limit.
//
// Takes next (reader) which is the reader to push.
func (p *preprocessor) push(next reader) {
	if p.failed {
		return
	}
	if len(p.stack) > maximumStack {
		p.fail(p.lastStack, "input recursion")
		return
	}
	p.stack = append(p.stack, next)
}

// stackNext skips ordinary comments and reads the next token. Skipped comments count
// towards both the read limit and cancellation checks.
//
// Returns token.Token which is the next token.
func (p *preprocessor) stackNext(ctx context.Context) token.Token {
	for {
		if p.failed {
			return token.EOFToken(p.lastStack.Site())
		}
		p.reads++
		if p.reads > p.options.MaximumTokenReads {
			p.failReads(p.lastStack)
			return token.EOFToken(p.lastStack.Site())
		}
		if p.stopIfCancelled(ctx) {
			return token.EOFToken(p.lastStack.Site())
		}
		next := p.stack[len(p.stack)-1].next()
		for next.Kind == token.EOF && len(p.stack) > 1 {
			top := p.stack[len(p.stack)-1]
			p.stack[len(p.stack)-1] = nil
			p.stack = p.stack[:len(p.stack)-1]
			if exhausted, ok := top.(*sliceReader); ok {
				p.releaseReader(exhausted)
			}
			next = p.stack[len(p.stack)-1].next()
		}
		if next.Kind != token.Comment {
			p.lastStack = next
			return next
		}
	}
}

// enabled reports whether tokens are currently passed through.
//
// Returns bool which is true outside any disabled #ifdef branch.
func (p *preprocessor) enabled() bool {
	return len(p.ifdefStack) == 0 || p.ifdefStack[len(p.ifdefStack)-1]
}

// next expands macros and returns the next parser token.
//
// Returns token.Token which is the next token.
func (p *preprocessor) next(ctx context.Context) token.Token {
	if p.peek {
		p.peek = false
		held := p.peekToken
		p.lastText = held.Text
		return held
	}
	for nesting := 0; nesting < maximumNesting && !p.failed; {
		next := p.stackNext(ctx)
		if next.Kind == '#' {
			return p.directive(ctx, next)
		}
		if macro := p.macroAt(next); macro != nil {
			nesting++
			p.invoke(ctx, macro, next)
			continue
		}
		if next.Kind == token.EOF && len(p.ifdefStack) > 0 {
			p.fail(next, "unclosed #ifdef or #ifndef")
			return next
		}
		p.beginningOfLine = next.Kind == token.Newline
		if p.enabled() {
			p.disabledOpen = -1
			p.lastText = next.Text
			return next
		}
		p.recordDisabled(next)
	}
	if !p.failed {
		p.fail(p.lastStack, "recursive macro invocation")
	}
	return p.lastStack
}

// directive handles a directive and preserves its '#' token.
//
// Takes hashToken (token.Token) which is the '#'.
//
// Returns token.Token which is the '#'.
func (p *preprocessor) directive(ctx context.Context, hashToken token.Token) token.Token {
	if !p.beginningOfLine {
		p.fail(hashToken, "'#' must be first item on line")
		return hashToken
	}
	p.beginningOfLine = p.hash(ctx, hashToken)
	p.lastText = "#"
	return hashToken
}

// macroAt returns the macro an identifier names, or nil.
//
// Takes current (token.Token) which is the token.
//
// Returns *Macro which is the macro, or nil when the token is not a macro name.
func (p *preprocessor) macroAt(current token.Token) *Macro {
	if current.Kind != token.Identifier {
		return nil
	}
	return p.macros[current.Text]
}

// recordDisabled extends the current disabled region with a skipped token.
//
// Takes skipped (token.Token) which is the token being skipped.
func (p *preprocessor) recordDisabled(skipped token.Token) {
	site := skipped.Site()
	if p.disabledOpen >= 0 {
		region := &p.result.Disabled[p.disabledOpen]
		if region.File == site.File && site.Span.End >= region.Span.End {
			region.Span.End = site.Span.End
			return
		}
	}
	p.result.Disabled = append(p.result.Disabled, site)
	p.disabledOpen = len(p.result.Disabled) - 1
}

// hash processes a directive after its '#'.
//
// Takes hashToken (token.Token) which is the '#'.
//
// Returns bool which reports whether the directive was processed.
func (p *preprocessor) hash(ctx context.Context, hashToken token.Token) bool {
	word := p.stackNext(ctx)
	if word.Kind != token.Identifier {
		p.expectText(word, "expected identifier after '#'")
		return false
	}
	directive := Directive{
		Hash:     hashToken.Location(),
		Name:     "",
		Word:     word.Text,
		Location: hashToken.Location(),
		Kind:     directiveKind(word.Text),
		Active:   true,
	}
	if !p.enabled() {
		switch word.Text {
		case wordElse, wordEndif, wordIfdef, wordIfndef, wordLine:
		default:
			directive.Active = false
			p.recordDirective(directive)
			return false
		}
	}
	switch word.Text {
	case wordDefine:
		directive.Name = p.define(ctx)
	case wordElse:
		p.elseDirective(ctx)
	case wordEndif:
		p.endif(ctx)
	case wordIfdef:
		directive.Name = p.ifdef(ctx, true)
	case wordIfndef:
		directive.Name = p.ifdef(ctx, false)
	case wordInclude:
		directive.Name = p.include(ctx)
	case wordLine:
		directive.Name = p.line(ctx)
	case wordUndef:
		directive.Name = p.undef(ctx)
	default:
		p.fail(word, "unexpected token after '#':", word.Text)
	}
	p.recordDirective(directive)
	return true
}

// recordDirective stores a directive, extending its location to the last token read.
//
// Takes directive (Directive) which is the directive to store.
func (p *preprocessor) recordDirective(directive Directive) {
	end := p.lastStack.Location()
	if end.File == directive.Location.File && end.Span.End > directive.Location.Span.End {
		directive.Location.Span.End = end.Span.End
	}
	p.result.Directives = append(p.result.Directives, directive)
}

// macroName reads the macro name after a directive.
//
// Returns token.Token which is the name token.
func (p *preprocessor) macroName(ctx context.Context) token.Token {
	name := p.stackNext(ctx)
	if name.Kind != token.Identifier {
		p.expectText(name, "expected identifier after # directive")
	}
	return name
}

// define processes #define.
//
// Returns string which is the defined name.
func (p *preprocessor) define(ctx context.Context) string {
	name := p.macroName(ctx)
	parameters, body := p.macroDefinition(ctx, name)
	if p.failed {
		return name.Text
	}
	if p.macros[name.Text] != nil {
		p.fail(name, "redefinition of macro:", name.Text)
		return name.Text
	}
	p.macros[name.Text] = p.newMacro(name.Text, parameters, body, name.Location())
	return name.Text
}

// macroDefinition reads the parameters and body of a #define.
//
// Takes name (token.Token) which is the macro name.
//
// Returns []string which holds the parameters, or nil for an object-like macro.
// Returns []token.Token which holds the body.
func (p *preprocessor) macroDefinition(ctx context.Context, name token.Token) ([]string, []token.Token) {
	top := p.stack[len(p.stack)-1]
	next := p.stackNext(ctx)
	if next.Kind == token.Newline || next.Kind == token.EOF {
		return nil, nil
	}
	var parameters []string
	if next.Kind == '(' && top == p.stack[len(p.stack)-1] && top.adjacent(name, next) {
		parameters, next = p.parameters(ctx, name)
	}
	p.macroBody = p.macroBody[:0]
	for next.Kind != token.Newline {
		if next.Kind == token.EOF {
			p.fail(next, "missing newline in definition for macro:", name.Text)
			return nil, nil
		}
		if next.Kind == '\\' {
			next = p.stackNext(ctx)
			if next.Kind != token.Newline && next.Kind != '\\' {
				p.fail(next, `can only escape \ or \n in definition for macro:`, name.Text)
				return nil, nil
			}
		}
		next.Text = token.Substitute(next.Text)
		p.macroBody = append(p.macroBody, next)
		next = p.stackNext(ctx)
	}
	return parameters, p.copyMacroBody(p.macroBody)
}

// parameters reads the formal parameter list of a function-like macro after its '('.
//
// Takes name (token.Token) which is the macro name, for messages.
//
// Returns []string which lists the names, an empty slice for () or nil on failure.
// Returns token.Token which is the first token of the body.
func (p *preprocessor) parameters(ctx context.Context, name token.Token) ([]string, token.Token) {
	acceptParameter := true
	parameters := []string{}
	for !p.failed {
		next := p.stackNext(ctx)
		switch next.Kind {
		case ')':
			return parameters, p.stackNext(ctx)
		case ',':
			if acceptParameter {
				p.fail(next, "bad syntax in definition for macro:", name.Text)
			}
			acceptParameter = true
		case token.Identifier:
			if !acceptParameter {
				p.fail(next, "bad syntax in definition for macro:", name.Text)
			}
			if slices.Contains(parameters, next.Text) {
				p.fail(next, "duplicate argument", next.Text, "in definition for macro:", name.Text)
			}
			parameters = append(parameters, next.Text)
			acceptParameter = false
		default:
			p.fail(next, "bad definition for macro:", name.Text)
		}
	}
	return nil, token.EOFToken(p.lastStack.Site())
}

// invoke expands a macro at the given name token.
//
// Takes macro (*Macro) which is the macro to expand.
// Takes site (token.Token) which is the macro name at the invocation.
func (p *preprocessor) invoke(ctx context.Context, macro *Macro, site token.Token) {
	frame := p.newExpansion(site.Expansion, macro, site)
	if macro.Parameters == nil {
		if expanded := p.expansion(frame, macro.Body, site); expanded != nil {
			p.push(expanded)
		}
		return
	}
	next := p.stackNext(ctx)
	if next.Kind != '(' {
		if next.Kind == token.Newline && next.Expansion == nil && next.File != nil {
			frame.ReportedLine = next.Location().Start().Line + 1
		}
		held := next
		held.Text = p.lastText
		p.peekToken = held
		p.peek = true
		if 1 > p.options.MaximumTokenReads-p.reads {
			p.failReads(site)
			return
		}
		nameToken := site
		nameToken.Kind = token.MacroName
		nameToken.Text = macro.Name
		reader := p.acquireReader(frame, nil, site)
		reader.buffer = append(reader.buffer[:0], nameToken)
		reader.tokens = reader.buffer
		p.push(reader)
		return
	}
	actuals := p.arguments(ctx, macro)
	if p.failed {
		return
	}
	if closing := p.lastStack; site.Expansion == nil && closing.Expansion == nil && closing.File == frame.Site.File && closing.Span.End > frame.Site.Span.End {
		frame.Site.Span.End = closing.Span.End
	}
	reader := p.acquireReader(frame, nil, site)
	expanded, ok := p.substitute(macro.Parameters, macro.Body, actuals, reader.buffer[:0], site)
	if !ok {
		p.releaseReader(reader)
		return
	}
	reader.buffer = expanded
	reader.tokens = expanded
	p.push(reader)
}

// expansion builds a slice reader whose tokens carry the expansion frame, checking the
// token work budget before staging the reader.
//
// Takes frame (*source.Expansion) which is the invocation frame.
// Takes tokens ([]token.Token) which holds the replacement tokens.
// Takes site (token.Token) which is the macro name at the invocation.
//
// Returns *sliceReader which replays the tokens, or nil when the token limit was hit.
func (p *preprocessor) expansion(frame *source.Expansion, tokens []token.Token, site token.Token) *sliceReader {
	if len(tokens) > p.options.MaximumTokenReads-p.reads {
		p.failReads(site)
		return nil
	}
	return p.acquireReader(frame, tokens, site)
}

// substitute replaces each parameter in a macro body with its actual argument, reusing
// destination when its capacity suffices. It checks the expanded size against the work
// budget before allocating so quadratic macro expansions cannot exhaust memory.
//
// Takes parameters ([]string) which holds the macro's formal parameter names.
// Takes body ([]token.Token) which is the macro body.
// Takes actuals ([][]token.Token) which holds each parameter's actual argument tokens.
// Takes destination ([]token.Token) which is a reusable zero-length scratch slice.
// Takes site (token.Token) which is the macro name at the invocation.
//
// Returns []token.Token which is the expansion, owned by the caller.
// Returns bool which is false when the token limit was exceeded.
func (p *preprocessor) substitute(parameters []string, body []token.Token, actuals [][]token.Token, destination []token.Token, site token.Token) ([]token.Token, bool) {
	total, ok := p.measureSubstitution(parameters, body, actuals, site)
	if !ok {
		return nil, false
	}
	if cap(destination) < total {
		destination = make([]token.Token, 0, total)
	}
	expanded := destination[:0]
	for _, bodyToken := range body {
		if bodyToken.Kind == token.Identifier {
			if substitution := parameterSubstitution(parameters, actuals, bodyToken.Text); substitution != nil {
				expanded = append(expanded, substitution...)
				continue
			}
		}
		expanded = append(expanded, bodyToken)
	}
	return expanded, true
}

// measureSubstitution computes the substituted token count and rejects expansions that
// would exceed the work limit before allocating.
//
// Takes parameters ([]string) which holds the macro's formal parameter names.
// Takes body ([]token.Token) which is the macro body.
// Takes actuals ([][]token.Token) which holds each parameter's actual argument tokens.
// Takes site (token.Token) which is the invocation token, for errors.
//
// Returns int which is the total expanded token count.
// Returns bool which is false when the work limit is exceeded.
func (p *preprocessor) measureSubstitution(parameters []string, body []token.Token, actuals [][]token.Token, site token.Token) (int, bool) {
	limit := p.options.MaximumTokenReads
	total := 0
	for _, bodyToken := range body {
		addition := 1
		if bodyToken.Kind == token.Identifier {
			if substitution := parameterSubstitution(parameters, actuals, bodyToken.Text); substitution != nil {
				addition = len(substitution)
			}
		}
		if addition > limit-p.reads-total || addition > math.MaxInt-total {
			p.failReads(site)
			return 0, false
		}
		total += addition
	}
	return total, true
}

// arguments reads the arguments after the opening parenthesis. The returned slices alias
// scratch storage and remain valid only until the next macro invocation.
//
// Takes macro (*Macro) which is the macro being invoked.
//
// Returns [][]token.Token which holds each parameter's actual tokens in parameter order.
func (p *preprocessor) arguments(ctx context.Context, macro *Macro) [][]token.Token {
	p.argTokens = p.argTokens[:0]
	p.argSlices = p.argSlices[:0]
	for !p.failed {
		start := len(p.argTokens)
		terminator := p.argument(ctx, macro)
		end := len(p.argTokens)
		if end == start {
			p.argSlices = append(p.argSlices, nil)
		} else {
			p.argSlices = append(p.argSlices, p.argTokens[start:end:end])
		}
		if terminator.Kind == ')' {
			break
		}
	}
	if p.failed {
		return nil
	}
	if len(macro.Parameters) == 0 && len(p.argSlices) == 1 && p.argSlices[0] == nil {
		return nil
	}
	if len(p.argSlices) != len(macro.Parameters) {
		p.fail(p.lastStack, "wrong arg count for macro", macro.Name)
		return nil
	}
	return p.argSlices
}

// argument appends one argument's tokens to p.argTokens.
//
// Takes macro (*Macro) which is the macro being invoked.
//
// Returns token.Token which is the terminating ',' or ')'.
func (p *preprocessor) argument(ctx context.Context, macro *Macro) token.Token {
	nesting := 0
	for {
		next := p.stackNext(ctx)
		if next.Kind == token.EOF || next.Kind == token.Newline {
			p.fail(next, "unterminated arg list invoking macro:", macro.Name)
			return next
		}
		if nesting == 0 && (next.Kind == ')' || next.Kind == ',') {
			return next
		}
		switch next.Kind {
		case '(':
			nesting++
		case ')':
			nesting--
		default:
		}
		next.Text = token.Substitute(next.Text)
		p.argTokens = append(p.argTokens, next)
	}
}

// ifdef processes #ifdef and #ifndef.
//
// Takes truth (bool) which is true for #ifdef and false for #ifndef.
//
// Returns string which is the tested name.
func (p *preprocessor) ifdef(ctx context.Context, truth bool) string {
	name := p.macroName(ctx)
	p.expectNewline(ctx, "#if[n]def")
	if !p.enabled() {
		truth = false
	} else if _, defined := p.macros[name.Text]; !defined {
		truth = !truth
	}
	p.ifdefStack = append(p.ifdefStack, truth)
	return name.Text
}

// elseDirective processes #else.
func (p *preprocessor) elseDirective(ctx context.Context) {
	p.expectNewline(ctx, "#else")
	if len(p.ifdefStack) == 0 {
		p.fail(p.lastStack, "unmatched #else")
		return
	}
	last := len(p.ifdefStack) - 1
	if len(p.ifdefStack) == 1 || p.ifdefStack[last-1] {
		p.ifdefStack[last] = !p.ifdefStack[last]
	}
}

// endif processes #endif.
func (p *preprocessor) endif(ctx context.Context) {
	p.expectNewline(ctx, "#endif")
	if len(p.ifdefStack) == 0 {
		p.fail(p.lastStack, "unmatched #endif")
		return
	}
	p.ifdefStack = p.ifdefStack[:len(p.ifdefStack)-1]
}

// include processes #include, pushing the included file.
//
// Returns string which is the include name.
func (p *preprocessor) include(ctx context.Context) string {
	nameToken := p.stackNext(ctx)
	if nameToken.Kind != token.String {
		p.expectText(nameToken, "expected string after #include")
	}
	name, err := strconv.Unquote(nameToken.Text)
	if err != nil {
		p.fail(nameToken, "unquoting include file name: ", err)
	}
	p.expectNewline(ctx, "#include")
	if p.failed {
		return name
	}
	if len(p.stack) > maximumStack {
		p.fail(nameToken, "input recursion")
		return name
	}
	remaining := p.options.MaximumTotalIncludeBytes - p.totalIncludeBytes
	limit := min(p.options.MaximumIncludeBytes, max(remaining, 1))
	content, openError := p.openIncludeFile(ctx, name, limit)
	if p.stopNowIfCancelled(ctx) {
		return name
	}
	switch {
	case errors.Is(openError, ErrIncludeTooLarge) && limit < p.options.MaximumIncludeBytes,
		openError == nil && int64(len(content)) > remaining:
		p.fail(nameToken, "#include:", fmt.Errorf(totalIncludeFormat, ErrIncludeTooLarge, p.options.MaximumTotalIncludeBytes))
		return name
	case errors.Is(openError, ErrIncludeTooLarge):
		p.fail(nameToken, "#include:", fmt.Errorf(includeSizeFormat, openError))
		return name
	case openError != nil:
		p.fail(nameToken, "#include:", openError)
		return name
	}
	p.totalIncludeBytes += int64(len(content))
	file := source.NewIncludedFile(name, content, nameToken.Site())
	p.result.Includes = append(p.result.Includes, file)
	p.pushFile(file)
	return name
}

// openIncludeFile tries each candidate until one opens or exceeds the size limit.
//
// If all fail, the first error other than ErrIncludeNotFound takes precedence. A search
// entirely outside the allowed roots produces a single diagnostic.
//
// Takes name (string) which is the requested include path.
// Takes limit (int64) which caps the file size.
//
// Returns []byte which holds the file contents.
// Returns error which reports cancellation, a failed lookup or an oversized file.
func (p *preprocessor) openIncludeFile(ctx context.Context, name string, limit int64) ([]byte, error) {
	var lastError, primaryError error
	outside := true
	for index := -1; index < len(p.searchDirectories); index++ {
		if err := ctx.Err(); err != nil {
			return nil, context.Cause(ctx)
		}
		candidate := name
		if index >= 0 {
			candidate = filepath.Join(p.searchDirectories[index], name)
		}
		content, openError := p.opener.OpenInclude(ctx, candidate, limit)
		if openError == nil || errors.Is(openError, ErrIncludeTooLarge) {
			return content, openError
		}
		outside = outside && errors.Is(openError, errOutsideRoots)
		if !errors.Is(openError, ErrIncludeNotFound) && primaryError == nil {
			primaryError = openError
		}
		lastError = openError
	}
	if primaryError != nil {
		return nil, primaryError
	}
	if outside {
		return nil, fmt.Errorf(outsideRootsFormat, ErrIncludeNotFound, name)
	}
	return nil, lastError
}

// line applies a Plan 9 #line directive.
//
// Returns string which is the file name set by the directive.
func (p *preprocessor) line(ctx context.Context) string {
	number := p.stackNext(ctx)
	if number.Kind != token.Integer {
		p.expectText(number, "expected line number after #line")
	}
	line, err := strconv.Atoi(number.Text)
	if err != nil {
		p.fail(number, "error parsing #line (cannot happen):", err)
	}
	nameToken := p.stackNext(ctx)
	if nameToken.Kind != token.String {
		p.expectText(nameToken, "expected file name in #line")
	}
	name, err := strconv.Unquote(nameToken.Text)
	if err != nil {
		p.fail(nameToken, "unquoting #line file name: ", err)
	}
	end := p.stackNext(ctx)
	if end.Kind != token.Newline {
		p.fail(end, "unexpected token at end of #line: ", end.Kind.GoString())
	}
	if p.failed {
		return name
	}
	if end.File != nil && end.Expansion == nil {
		end.File.AddLineDirective(end.Span.End, name, line)
	}
	return name
}

// undef processes #undef.
//
// Returns string which is the removed name.
func (p *preprocessor) undef(ctx context.Context) string {
	name := p.macroName(ctx)
	if p.macros[name.Text] == nil {
		p.fail(name, "#undef for undefined macro:", name.Text)
	}
	end := p.stackNext(ctx)
	if end.Kind != token.Newline {
		p.fail(end, "syntax error in #undef for macro:", name.Text)
	}
	if p.failed {
		return name.Text
	}
	delete(p.macros, name.Text)
	return name.Text
}

// expectNewline fails unless the next token is a newline.
//
// Takes directive (string) which names the directive for the message.
func (p *preprocessor) expectNewline(ctx context.Context, directive string) {
	next := p.stackNext(ctx)
	if next.Kind != token.Newline {
		p.expectText(next, "expected newline after", directive)
	}
}

// expectText reports a fatal error quoting the offending token.
//
// Takes at (token.Token) which is the offending token.
// Takes arguments (...any) which form the message.
func (p *preprocessor) expectText(at token.Token, arguments ...any) {
	p.fail(at, append(arguments, "; got", strconv.Quote(at.Text))...)
}

// stopIfCancelled ends the run without a diagnostic when ctx has ended, looking at ctx
// once every cancellationInterval reads.
//
// Returns bool which is true when the run was stopped.
func (p *preprocessor) stopIfCancelled(ctx context.Context) bool {
	if p.cancelled == nil && p.reads-p.checkedReads < cancellationInterval {
		return false
	}
	return p.stopNowIfCancelled(ctx)
}

// stopNowIfCancelled ends the run without a diagnostic when ctx has ended.
//
// Returns bool which is true when the run was stopped.
func (p *preprocessor) stopNowIfCancelled(ctx context.Context) bool {
	if p.cancelled != nil {
		return true
	}
	p.checkedReads = p.reads
	if ctx.Err() == nil {
		return false
	}
	p.cancelled = context.Cause(ctx)
	p.failed = true
	return true
}

// failReads stops the run because it read MaximumTokenReads tokens.
//
// Takes at (token.Token) which is where the error is reported.
func (p *preprocessor) failReads(at token.Token) {
	p.fail(at, fmt.Sprintf(readLimitFormat, p.options.MaximumTokenReads))
}

// fail records the first fatal preprocessor error. From then on the input stack yields
// only EOF, so every reading loop ends and the run stops.
//
// Takes at (token.Token) which is where the error is reported.
// Takes arguments (...any) which form the message, joined as fmt.Sprintln does.
func (p *preprocessor) fail(at token.Token, arguments ...any) {
	if p.failed {
		return
	}
	message := strings.TrimSuffix(fmt.Sprintln(arguments...), "\n")
	p.result.Diagnostics = append(p.result.Diagnostics, diag.Diagnostic{
		Location: at.Site(),
		Code:     CodePreprocess,
		Message:  message,
		Related:  nil,
		Severity: diag.SeverityError,
		Stage:    diag.StagePreprocess,
	})
	p.failed = true
}

// Run expands macros and directives until EOF or the first fatal error. Source errors
// appear in the result's diagnostics.
//
// Run checks cancellation at entry, every 4096 reads and around include lookups. A
// blocked read can delay cancellation until the opener returns.
//
// Takes file (*source.File) which supplies the input, with nil treated as empty.
// Takes options (Options) which configures defines, includes and limits.
//
// Returns Result which holds the tokens and diagnostics, or the zero result on
// cancellation.
// Returns error which wraps ErrCancelled and the cancellation cause when Run detects
// cancellation.
func Run(ctx context.Context, file *source.File, options Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf(wrapTwoFormat, ErrCancelled, context.Cause(ctx))
	}
	state := newPreprocessor(file, options)
	state.run(ctx)
	if state.cancelled != nil {
		return Result{}, fmt.Errorf(wrapTwoFormat, ErrCancelled, state.cancelled)
	}
	state.result.Tokens = state.tokens.finish()
	if len(state.scanners) == 1 {
		state.result.Comments = state.scanners[0].TakeComments()
	} else {
		perFile := make([][]scanner.Comment, len(state.scanners))
		for index, fileScanner := range state.scanners {
			perFile[index] = fileScanner.TakeComments()
		}
		state.result.Comments = slices.Concat(perFile...)
	}
	state.result.Macros = state.macros
	return state.result, nil
}

// isSimpleIdentifier reports whether text is a non-empty ASCII Go assembly identifier.
//
// Takes text (string) which is the candidate identifier.
//
// Returns bool which is true for an ASCII identifier without a leading digit.
func isSimpleIdentifier(text string) bool {
	if len(text) == 0 {
		return false
	}
	for index := range len(text) {
		character := text[index]
		isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || character == '_'
		isDigit := index > 0 && character >= '0' && character <= '9'
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

// tokeniseLimited scans text the way the Go assembler scans a -D value, stopping if more
// than limit tokens and comments are found.
//
// Takes text (string) which is the text to scan.
// Takes limit (int) which caps the scanned tokens and comments.
//
// Returns []token.Token which holds the tokens, substituted, without EOF.
// Returns bool which is true when limit was exceeded.
func tokeniseLimited(text string, limit int) ([]token.Token, bool) {
	file := source.NewFile(commandLineName, []byte(text))
	tokenScanner := scanner.New(file, nil, scanner.WithMaximumTokens(limit))
	var tokens []token.Token
	for {
		next := tokenScanner.Next()
		if tokenScanner.Limited() {
			return nil, true
		}
		if next.Kind == token.EOF {
			return tokens, false
		}
		next.Text = token.Substitute(next.Text)
		tokens = append(tokens, next)
	}
}

// directiveKind maps a directive word to its kind.
//
// Takes word (string) which is the directive word.
//
// Returns DirectiveKind which is the matching kind.
func directiveKind(word string) DirectiveKind {
	if kind, ok := directiveKinds[word]; ok {
		return kind
	}
	return DirectiveUnknown
}

// parameterSubstitution returns the argument tokens for name when name is a formal
// parameter with a non-nil argument slice.
//
// Takes parameters ([]string) which holds the formal parameter names.
// Takes actuals ([][]token.Token) which holds the argument slices by parameter index.
// Takes name (string) which is the identifier text to look up.
//
// Returns []token.Token which holds the argument tokens, or nil when not substituted.
func parameterSubstitution(parameters []string, actuals [][]token.Token, name string) []token.Token {
	if index := slices.Index(parameters, name); index >= 0 && index < len(actuals) {
		return actuals[index]
	}
	return nil
}

// positiveOr returns value when it is positive, otherwise fallback.
//
// Takes value (T) which is the configured limit.
// Takes fallback (T) which is the default.
//
// Returns T which is the limit to apply.
func positiveOr[T int | int64](value, fallback T) T {
	if value > 0 {
		return value
	}
	return fallback
}
