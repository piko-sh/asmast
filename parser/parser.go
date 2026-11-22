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

package parser

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const (
	// CodeParse is the code of statement and operand diagnostics.
	CodeParse diag.Code = "ASM300"

	// DefaultMaximumDepth limits expression nesting when no positive limit is set.
	DefaultMaximumDepth = 10000

	// MaximumDepthCeiling limits recursion even when callers request a higher depth.
	MaximumDepthCeiling = 100000

	// CodePseudo is the code of pseudo-instruction diagnostics.
	CodePseudo diag.Code = "ASM400"

	// CodeSuffix is the code of suffix diagnostics.
	CodeSuffix diag.Code = "ASM500"

	// CodeLabel is the code of label diagnostics.
	CodeLabel diag.Code = "ASM600"

	// UnlinkablePackage is the package path the Go assembler uses without -p.
	UnlinkablePackage = "<unlinkable>"

	// plainFormat formats an error's text as a message.
	plainFormat = "%s"

	// operandsTwo is a two-operand statement.
	operandsTwo = 2

	// operandsThree is a three-operand statement.
	operandsThree = 3

	// operandsFour is a four-operand jump.
	operandsFour = 4

	// asciiDelete starts the range of bytes always escaped in package paths.
	asciiDelete = 0x7F

	// tokensPerStatementEstimate is the rough preprocessed token count per statement used to
	// pre-size the statement slice.
	tokensPerStatementEstimate = 8

	// minimumStatementCapacity is the smallest non-empty statement slice pre-allocation.
	minimumStatementCapacity = 8
)

// Mode selects how the parser treats source the Go assembler rejects.
type Mode uint8

const (
	// Strict reports syntax errors and stops when a statement starts without an identifier.
	Strict Mode = iota

	// Tolerant reports warnings, skips lines with invalid statement starts and retains
	// operands of unknown instructions.
	Tolerant
)

// lineOutcome says how reading a statement's operands ended.
type lineOutcome uint8

const (
	// lineContinue allows another operand.
	lineContinue lineOutcome = iota

	// lineDone means the statement is complete.
	lineDone

	// lineLabel means the word was a label and reading restarts.
	lineLabel

	// lineStop ends parsing.
	lineStop
)

var (
	// ErrMissingArchitecture is returned by Parse when Options.Architecture is nil or has no
	// tables.
	ErrMissingArchitecture = errors.New("parser: an architecture with tables is required")

	// unknownLocation is where a diagnostic with no source position is reported.
	unknownLocation = source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
)

// Options configures a parse.
type Options struct {
	// Architecture supplies the required parsing rules and tables.
	Architecture *arch.Architecture

	// PackagePath prefixes symbols that start with a middle dot (U+00B7). An empty path
	// selects UnlinkablePackage.
	PackagePath string

	// AllowABISelectors permits <ABIInternal> style selectors, which the Go assembler allows
	// only for runtime-related packages.
	AllowABISelectors bool

	// Truncated suppresses diagnostics at and after the end of a token stream cut short by a
	// fatal preprocessing error.
	Truncated bool

	// Mode selects strict or tolerant parsing and defaults to Strict.
	Mode Mode

	// MaximumDepth limits expression nesting.
	//
	// Integer parentheses add two levels and unary operators add one. Nonpositive limits
	// select DefaultMaximumDepth. Larger limits cannot exceed MaximumDepthCeiling.
	MaximumDepth int
}

// Result is the outcome of a parse.
type Result struct {
	// Statements holds the statements in order.
	Statements []ast.Statement

	// Diagnostics holds the parse diagnostics.
	Diagnostics diag.List

	// Stopped reports whether parsing stopped before reaching EOF.
	Stopped bool
}

// pendingLabel is a label waiting for the next instruction.
type pendingLabel struct {
	// name is the label name.
	name string

	// at is the token index of the label.
	at int
}

// pendingJump is a jump whose label target is not yet defined.
type pendingJump struct {
	// label is the target label.
	label string

	// at is the token index of the jump statement.
	at int
}

// parser holds the state of one parse.
type parser struct {
	// rules supplies the architecture's capabilities.
	rules *arch.Rules

	// tables supplies the architecture's data.
	tables *arch.Tables

	// labels holds the labels defined in the current function.
	labels map[string]bool

	// dataAddress holds the next free offset of each DATA symbol.
	dataAddress map[string]int64

	// packagePrefix replaces a leading '.' in symbol names.
	packagePrefix string

	// tokens is the preprocessed token stream.
	tokens []token.Token

	// input holds the token indices of the operand being parsed.
	input []int

	// pendingLabels holds labels waiting for the next instruction.
	pendingLabels []pendingLabel

	// toPatch holds jumps to labels not yet seen.
	toPatch []pendingJump

	// addresses holds operand addresses for reuse from one statement to the next.
	addresses []*address

	// statementAddresses holds the current jump instruction's parsed addresses for reuse.
	statementAddresses []*address

	// inlineAddresses backs statementAddresses for jumps with up to four operands.
	inlineAddresses [operandsFour]*address

	// items backs the operand index slices until the next statement.
	items []int

	// operandSlots holds the current statement's operands, reused like items.
	operandSlots [][]int

	// result accumulates the output.
	result Result

	// arena allocates high-volume AST nodes in small contiguous slabs.
	arena nodeArena

	// position is the index of the next token in the stream.
	position int

	// lineIndex identifies the token used to locate diagnostics, or -1 before the first
	// statement.
	lineIndex int

	// errorLine is the line of the most recent error.
	errorLine int

	// errorCount counts the errors reported.
	errorCount int

	// statementStart is the token index where the current statement starts.
	statementStart int

	// inputPosition is the cursor within input.
	inputPosition int

	// depth is the current expression nesting.
	depth int

	// maximumDepth caps the expression nesting.
	maximumDepth int

	// addressesUsed counts the addresses the current statement has taken.
	addressesUsed int

	// stage is the stage errors are attributed to.
	stage diag.Stage

	// sawCode is true once anything other than a newline has been read.
	sawCode bool

	// isJump records whether the most recent machine instruction was a jump.
	isJump bool

	// allowABI permits ABI selectors.
	allowABI bool

	// truncated is true when the stream ends at a fatal preprocessor error.
	truncated bool

	// readEOF is true once the parser has asked for the end of the stream.
	readEOF bool

	// tolerant selects tolerant parsing.
	tolerant bool
}

// parse collects statements and checks unresolved jumps at EOF only if no errors were
// reported.
func (p *parser) parse() {
	for {
		p.stage = diag.StageParse
		statement, ok := p.statement()
		if !ok {
			break
		}
		if statement != nil {
			p.result.Statements = append(p.result.Statements, statement)
		}
	}
	if p.errorCount == 0 {
		p.stage = diag.StageResolve
		p.patch()
	}
}

// statement reads and parses one statement.
//
// Returns ast.Statement which is nil when parsing stops.
// Returns bool which is false at the end of the input or after a fatal error.
func (p *parser) statement() (ast.Statement, bool) {
	p.addressesUsed = 0
	p.items = p.items[:0]
	current, ok := p.line()
	p.operandSlots = current.operands[:0]
	if !ok {
		return nil, false
	}
	statementRange := ast.Range{Start: current.start, End: current.end}
	if statement, handled := p.pseudo(current, statementRange); handled {
		return statement, true
	}
	instruction, present := p.tables.Instructions[current.word]
	if !present {
		p.errorf("unrecognized instruction %q", current.word)
		if p.tolerant {
			return p.instruction(current, arch.Instruction{Canonical: "", Suffixes: nil, Jump: false}, statementRange), true
		}
		return &ast.BadStatement{Mnemonic: current.word, Operands: nil, Range: statementRange}, true
	}
	return p.instruction(current, instruction, statementRange), true
}

// nextToken skips build comments and '#' tokens.
//
// Returns int which indexes the next token or equals len(p.tokens) past the stream.
func (p *parser) nextToken() int {
	for {
		index := p.position
		if index >= len(p.tokens) {
			p.readEOF = true
			return len(p.tokens)
		}
		next := p.tokens[index]
		if next.Kind != token.EOF {
			p.position++
		} else {
			p.readEOF = true
		}
		if next.Kind == token.BuildComment {
			if p.sawCode {
				p.errorf("misplaced //go:build comment")
			}
			continue
		}
		if next.Kind != token.Newline {
			p.sawCode = true
		}
		if next.Kind == '#' {
			continue
		}
		return index
	}
}

// tokenAt returns the token at index, or eofToken when index is out of bounds.
//
// Takes index (int) which is a token stream index.
//
// Returns token.Token which is the token at index, or eofToken.
func (p *parser) tokenAt(index int) token.Token {
	if index < 0 || index >= len(p.tokens) {
		return eofToken
	}
	return p.tokens[index]
}

// line collects leading labels and reads the next statement.
//
// Returns line which holds the word, suffixes and operands.
// Returns bool which is false at the end of input or after a fatal error.
func (p *parser) line() (line, bool) {
	var current line
	for {
		index := p.skipNewlines()
		next := p.tokenAt(index)
		if next.Kind == token.EOF {
			return current, false
		}
		if next.Kind != token.Identifier {
			p.errorf("expected identifier, found %q", next.Text)
			if !p.tolerant {
				return current, false
			}
			p.skipLine()
			continue
		}
		current = line{word: next.Text, suffixes: nil, operands: p.operandSlots[:0], start: index, end: index + 1}
		label, outcome := p.operands(&current)
		switch outcome {
		case lineStop:
			return current, false
		case lineLabel:
			p.pendingLabels = append(p.pendingLabels, pendingLabel{name: current.word, at: index})
			p.result.Statements = append(p.result.Statements, label)
		default:
			return current, true
		}
	}
}

// skipLine resumes parsing after the next newline.
func (p *parser) skipLine() {
	for {
		index := p.nextToken()
		if kind := p.tokenAt(index).Kind; kind == token.Newline || kind == token.EOF {
			return
		}
	}
}

// skipNewlines skips newlines and semicolons and records the statement's line.
//
// Returns int which is the index of the first token of the statement.
func (p *parser) skipNewlines() int {
	for {
		index := p.nextToken()
		p.statementStart = index
		p.lineIndex = index
		switch p.tokenAt(index).Kind {
		case token.Newline, ';':
			continue
		default:
		}
		return index
	}
}

// operands reads statement suffixes and splits the operands.
//
// Takes current (*line) which receives the operands.
//
// Returns *ast.Label which is the label statement when the word was a label.
// Returns lineOutcome which distinguishes a complete statement, a label and a request to
// stop parsing.
func (p *parser) operands(current *line) (*ast.Label, lineOutcome) {
	state := operandState{nesting: 0, colon: -1, kind: p.tokenAt(current.start).Kind}
	for state.kind != token.Newline && state.kind != ';' {
		items, label, outcome := p.operandItems(current, &state)
		if outcome != lineContinue {
			return label, outcome
		}
		p.addOperand(current, &state, items)
	}
	return nil, lineDone
}

// operandItems reads one operand. The returned indices share storage with p.items until
// the next statement.
//
// Takes current (*line) which holds the statement.
// Takes state (*operandState) which tracks nesting and separators.
//
// Returns []int which holds the operand's token indices.
// Returns *ast.Label which is set when the word was a label.
// Returns lineOutcome which tells the caller whether to append the operand, record a
// label or stop reading.
func (p *parser) operandItems(current *line, state *operandState) ([]int, *ast.Label, lineOutcome) {
	first := len(p.items)
	for {
		index := p.nextToken()
		state.kind = p.tokenAt(index).Kind
		current.end = index
		if len(current.operands) == 0 && len(p.items) == first {
			label, handled := p.suffixOrLabel(current, state.kind, index)
			if label != nil {
				return nil, label, lineLabel
			}
			if handled {
				continue
			}
		}
		if outcome, boundary := p.operandBoundary(current, state); boundary {
			last := len(p.items)
			return p.items[first:last:last], nil, outcome
		}
		state.track()
		p.items = append(p.items, index)
	}
}

// operandBoundary checks for a separator, a second colon ending the statement or EOF
// ending the parse.
//
// Takes current (*line) which holds the statement.
// Takes state (*operandState) which tracks nesting and separators.
//
// Returns lineOutcome which says how the operand ended.
// Returns bool which is true when the operand ended.
func (p *parser) operandBoundary(current *line, state *operandState) (lineOutcome, bool) {
	if state.kind == token.EOF {
		if !p.truncated {
			p.errorf("unexpected EOF")
		}
		return lineStop, true
	}
	if !state.separator() {
		return lineContinue, false
	}
	if !p.colonSeparator(current, state) {
		return lineDone, true
	}
	return lineContinue, true
}

// suffixOrLabel parses a suffix or label after the leading word. A colon after suffixes
// still names the label after the leading word.
//
// Takes current (*line) which holds the statement.
// Takes kind (token.Kind) which is the token just read.
// Takes index (int) which is that token's index.
//
// Returns *ast.Label which is set when the word is a label.
// Returns bool which is true when the token was handled.
func (p *parser) suffixOrLabel(current *line, kind token.Kind, index int) (*ast.Label, bool) {
	if p.rules.Suffixes && kind == '.' {
		suffix := p.tokenAt(p.nextToken())
		if suffix.Kind != token.Identifier {
			p.errorf("instruction suffix expected identifier, found %s", suffix.String())
		}
		current.suffixes = append(current.suffixes, suffix.Text)
		return nil, true
	}
	if kind == ':' {
		node := p.arena.labels.next()
		*node = ast.Label{Name: current.word, Start: current.start, End: index + 1}
		return node, true
	}
	return nil, false
}

// colonSeparator records an x86 AX:DX separator. A second colon ends the statement
// without discarding the remaining tokens on the line.
//
// Takes current (*line) which holds the statement.
// Takes state (*operandState) which tracks nesting and separators.
//
// Returns bool which is false after a second colon, which ends the statement.
func (p *parser) colonSeparator(current *line, state *operandState) bool {
	if state.kind != ':' {
		return true
	}
	if state.colon >= 0 {
		p.errorf("invalid ':' in operand")
		return false
	}
	state.colon = len(current.operands)
	return true
}

// addOperand appends an operand, swapping an x86 AX:DX pair into DX, AX.
//
// Takes current (*line) which receives the operand.
// Takes state (*operandState) which tracks nesting and separators.
// Takes items ([]int) which holds the operand's token indices.
func (p *parser) addOperand(current *line, state *operandState, items []int) {
	if len(items) == 0 {
		if len(current.operands) > 0 || state.kind == ',' || state.colon >= 0 {
			p.errorf("missing operand")
		}
		return
	}
	current.operands = append(current.operands, items)
	if state.colon >= 0 && len(current.operands) == state.colon+2 {
		current.operands[state.colon], current.operands[state.colon+1] = current.operands[state.colon+1], current.operands[state.colon]
		state.colon = -1
	}
}

// instruction parses a machine instruction and records its labels and jumps.
//
// Takes current (line) which holds the statement's tokens.
// Takes instruction (arch.Instruction) which describes the word.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which is the instruction.
func (p *parser) instruction(current line, instruction arch.Instruction, statementRange ast.Range) ast.Statement {
	p.isJump = instruction.Jump
	operands := p.arena.operands(len(current.operands))
	if p.isJump {
		p.statementAddresses = p.statementAddresses[:0]
	}
	for _, items := range current.operands {
		parsed := p.address(items)
		if !p.isJump && parsed.register < 0 {
			p.errorf("illegal use of pseudo-register in %s", current.word)
		}
		operands = append(operands, parsed.node(p))
		if p.isJump {
			p.statementAddresses = append(p.statementAddresses, parsed)
		}
	}
	if len(current.suffixes) > 0 {
		p.stage = diag.StageSuffix
		p.checkSuffix(current, instruction)
	}
	p.stage = diag.StageResolve
	p.defineLabels()
	if p.isJump {
		p.jumpTarget(p.statementAddresses, instruction.Canonical, statementRange.Start)
	}
	node := p.arena.instructions.next()
	*node = ast.Instruction{
		Mnemonic:  current.word,
		Canonical: instruction.Canonical,
		Suffixes:  current.suffixes,
		Operands:  operands,
		Range:     statementRange,
		Jump:      instruction.Jump,
	}
	return node
}

// checkSuffix validates instruction suffixes.
//
// Takes current (line) which holds the suffixes.
// Takes instruction (arch.Instruction) which describes the word.
func (p *parser) checkSuffix(current line, instruction arch.Instruction) {
	suffix := "." + strings.Join(current.suffixes, ".")
	if p.rules.Hooks.Suffix == nil {
		p.errorf("unrecognized suffix .%q", suffix)
		return
	}
	if err := p.rules.Hooks.Suffix(current.word, instruction, suffix); err != nil {
		p.errorf(plainFormat, err.Error())
	}
}

// defineLabels attaches pending labels to the current instruction. A duplicate leaves the
// list pending, so the next instruction can report the duplicate again.
func (p *parser) defineLabels() {
	for _, label := range p.pendingLabels {
		if p.labels[label.name] {
			p.errorf("label %q multiply defined", label.name)
			return
		}
		p.labels[label.name] = true
	}
	p.pendingLabels = p.pendingLabels[:0]
}

// jumpTarget records jumps to undefined labels.
//
// A symbol with no base register or offset counts as a label even if operand parsing
// failed. This includes name(SP) and name(FP) but excludes SB references.
//
// Takes addresses ([]*address) which holds the parsed operands.
// Takes canonical (string) which is the instruction's canonical name.
// Takes at (int) which is the statement's first token index.
func (p *parser) jumpTarget(addresses []*address, canonical string, at int) {
	target := p.targetOperand(addresses, canonical)
	if target == nil || target.symbol == nil || target.offset != 0 || target.register != 0 {
		return
	}
	if target.storageClass == storageExtern || target.storageClass == storageStatic || (target.kind != kindLabel && target.kind != kindMemory) {
		return
	}
	if !p.labels[target.symbolName] {
		p.toPatch = append(p.toPatch, pendingJump{label: target.symbolName, at: at})
	}
}

// targetOperand selects the jump target by operand count and architecture.
//
// Takes addresses ([]*address) which holds the parsed operands.
// Takes canonical (string) which is the instruction's canonical name.
//
// Returns *address which is the target, or nil when there is none.
func (p *parser) targetOperand(addresses []*address, canonical string) *address {
	jump := p.rules.Jump
	switch len(addresses) {
	case 1:
		return addresses[0]
	case operandsTwo:
		if slices.Contains(jump.FirstOperandTwoArgs, canonical) {
			return addresses[0]
		}
		return addresses[1]
	case operandsThree:
		if jump.ThreeOperands {
			return addresses[2]
		}
		if jump.ThreeOperandsConstantFirst && addresses[0].kind == kindConstant {
			return addresses[2]
		}
	case operandsFour:
		if jump.FourOperands {
			return addresses[len(addresses)-1]
		}
	default:
	}
	return nil
}

// patch reports the first undefined label and leaves the queue intact on failure. The
// next TEXT can report the same jump again.
//
// The diagnostic points to the current TEXT or EOF and lists the jump as a related
// location.
func (p *parser) patch() {
	for _, jump := range p.toPatch {
		if !p.labels[jump.label] {
			p.errorfRelated(p.tokenAt(jump.at).Site(), "jump to the label", "undefined label %s", jump.label)
			return
		}
	}
	p.toPatch = p.toPatch[:0]
}

// errorf reports at most one diagnostic per line. Diagnostics stop once the parser
// reaches the end of a truncated stream.
//
// Takes format (string) which is the message format.
// Takes arguments (...any) which are the format arguments.
func (p *parser) errorf(format string, arguments ...any) {
	p.errorfRelated(unknownLocation, "", format, arguments...)
}

// errorfRelated reports an error as errorf does, with a related location when known.
//
// Takes related (source.Location) which is a related location, possibly unknown.
// Takes note (string) which explains the related location.
// Takes format (string) which is the message format.
// Takes arguments (...any) which are the format arguments.
func (p *parser) errorfRelated(related source.Location, note, format string, arguments ...any) {
	lineNumber := p.currentLine()
	if lineNumber == p.errorLine || (p.truncated && p.readEOF) {
		return
	}
	p.errorLine = lineNumber
	p.errorCount++
	location := unknownLocation
	if p.statementStart < len(p.tokens) {
		location = p.tokens[p.statementStart].Site()
		if location.File != nil && location.Start().Line != lineNumber {
			offset := location.File.LineStart(lineNumber)
			location.Span = source.Span{Start: offset, End: offset}
		}
	}
	var relatedLocations []diag.Related
	if related.Known() {
		relatedLocations = []diag.Related{{Location: related, Message: note}}
	}
	p.result.Diagnostics = append(p.result.Diagnostics, diag.Diagnostic{
		Location: location,
		Code:     stageCode(p.stage),
		Message:  fmt.Sprintf(format, arguments...),
		Related:  relatedLocations,
		Severity: p.severity(),
		Stage:    p.stage,
	})
}

// currentLine returns the Go assembler's line number of the current statement.
//
// Returns int which is the line, or zero before the first statement.
func (p *parser) currentLine() int {
	if p.lineIndex < 0 || p.lineIndex >= len(p.tokens) {
		return 0
	}
	return goLine(p.tokens[p.lineIndex])
}

// severity selects warnings in tolerant mode and errors otherwise.
//
// Returns diag.Severity which is the severity.
func (p *parser) severity() diag.Severity {
	if p.tolerant {
		return diag.SeverityWarning
	}
	return diag.SeverityError
}

// line is one statement's word, suffixes and operands as token index lists.
type line struct {
	// word is the instruction word as written.
	word string

	// suffixes holds the suffix identifiers.
	suffixes []string

	// operands holds each operand's token indices.
	operands [][]int

	// start is the token index of the word.
	start int

	// end is the token index of the terminator.
	end int
}

// operandState tracks separators and nesting within a statement.
type operandState struct {
	// nesting is the depth of open parentheses and brackets.
	nesting int

	// colon is the index of the operand before an AX:DX colon, or -1.
	colon int

	// kind is the kind of the last token read.
	kind token.Kind
}

// separator recognises newlines and semicolons at any depth. Commas and colons separate
// operands only outside parentheses and brackets.
//
// Returns bool which is true at a separator.
func (s *operandState) separator() bool {
	return s.kind == token.Newline || s.kind == ';' || (s.nesting == 0 && (s.kind == ',' || s.kind == ':'))
}

// track updates the nesting depth for the last token.
func (s *operandState) track() {
	switch s.kind {
	case '(', '[':
		s.nesting++
	case ')', ']':
		s.nesting--
	default:
	}
}

// Parse builds statements from preprocessed tokens.
//
// Syntax problems appear in Result.Diagnostics. Instructions must end with a newline or
// semicolon.
//
// Takes tokens ([]token.Token) which is the stream, ending with EOF.
// Takes options (Options) which configures the parse.
//
// Returns Result which holds the statements and diagnostics.
// Returns error which is ErrMissingArchitecture if the architecture, rules or tables are
// missing and nil otherwise.
func Parse(tokens []token.Token, options Options) (Result, error) {
	rules := options.Architecture.Rules()
	if rules == nil || rules.Tables == nil {
		return Result{Statements: nil, Diagnostics: nil, Stopped: true}, ErrMissingArchitecture
	}
	packagePath := options.PackagePath
	if packagePath == "" {
		packagePath = UnlinkablePackage
	}
	state := &parser{
		rules:              rules,
		tables:             rules.Tables,
		labels:             map[string]bool{},
		dataAddress:        nil,
		packagePrefix:      pathToPrefix(packagePath),
		tokens:             tokens,
		input:              nil,
		pendingLabels:      nil,
		toPatch:            nil,
		arena:              newNodeArena(),
		result:             Result{Statements: make([]ast.Statement, 0, initialStatementCapacity(len(tokens))), Diagnostics: nil, Stopped: false},
		position:           0,
		lineIndex:          -1,
		errorLine:          -1,
		errorCount:         0,
		statementStart:     0,
		inputPosition:      0,
		stage:              diag.StageParse,
		sawCode:            false,
		isJump:             false,
		allowABI:           options.AllowABISelectors,
		truncated:          options.Truncated,
		tolerant:           options.Mode == Tolerant,
		depth:              0,
		maximumDepth:       effectiveDepth(options.MaximumDepth),
		addresses:          nil,
		statementAddresses: nil,
		inlineAddresses:    [operandsFour]*address{nil, nil, nil, nil},
		addressesUsed:      0,
		items:              nil,
		operandSlots:       nil,
		readEOF:            false,
	}
	state.statementAddresses = state.inlineAddresses[:0]
	state.parse()
	state.result.Stopped = !state.readEOF
	return state.result, nil
}

// initialStatementCapacity estimates the initial capacity of the statement slice from the
// token stream length.
//
// Takes tokenCount (int) which is the number of tokens in the stream.
//
// Returns int which is the initial statement slice capacity.
func initialStatementCapacity(tokenCount int) int {
	if tokenCount <= 0 {
		return 0
	}
	return max(minimumStatementCapacity, tokenCount/tokensPerStatementEstimate)
}

// goLine finds the diagnostic line for a token.
//
// A literal newline advances the line number. Expanded tokens use the line recorded by
// the macro expansion.
//
// Takes current (token.Token) which is the token just read.
//
// Returns int which is the reported line.
func goLine(current token.Token) int {
	line := current.Site().Start().Line
	switch {
	case current.Kind == token.Newline && current.Expansion == nil:
		line++
	case current.Expansion != nil:
		line = current.Expansion.GoLine()
	}
	return line
}

// stageCode maps a stage to its diagnostic code.
//
// Takes stage (diag.Stage) which identifies where the problem occurred.
//
// Returns diag.Code which is the code.
func stageCode(stage diag.Stage) diag.Code {
	switch stage {
	case diag.StagePseudo:
		return CodePseudo
	case diag.StageSuffix:
		return CodeSuffix
	case diag.StageResolve:
		return CodeLabel
	default:
		return CodeParse
	}
}

// pathToPrefix escapes an import path for use in symbol names.
//
// Takes path (string) which is the import path.
//
// Returns string which is the escaped prefix.
func pathToPrefix(path string) string {
	slash := strings.LastIndex(path, "/")
	needsEscape := func(index int) bool {
		character := path[index]
		return character <= ' ' || (character == '.' && index > slash) || character == '%' || character == '"' || character >= asciiDelete
	}
	escapes := 0
	for index := range len(path) {
		if needsEscape(index) {
			escapes++
		}
	}
	if escapes == 0 {
		return path
	}
	const hexDigits = "0123456789abcdef"
	escaped := make([]byte, 0, len(path)+2*escapes)
	for index := range len(path) {
		character := path[index]
		if needsEscape(index) {
			escaped = append(escaped, '%', hexDigits[character>>4], hexDigits[character&0xF])
			continue
		}
		escaped = append(escaped, character)
	}
	return string(escaped)
}

// effectiveDepth applies the default and ceiling to the expression nesting limit.
//
// Takes configured (int) which is Options.MaximumDepth.
//
// Returns int which is the cap.
func effectiveDepth(configured int) int {
	if configured <= 0 {
		return DefaultMaximumDepth
	}
	return min(configured, MaximumDepthCeiling)
}
