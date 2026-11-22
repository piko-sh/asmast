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

package decode

import (
	"container/heap"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"piko.sh/asmast"
	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/resolve"
	"piko.sh/safeconv"
)

const (
	// widthByte, widthWord, widthLong, widthQuad and widthOcta are the raw directive widths
	// in bytes.
	widthByte, widthWord, widthLong, widthQuad, widthOcta = 1, 2, 4, 8, 16

	// errorTextFormat wraps a sentinel error with detail text.
	errorTextFormat = "%w: %s"

	// wrapTwoFormat wraps a sentinel error around another error.
	wrapTwoFormat = "%w: %w"

	// DefaultMaximumRunBytes limits how many bytes Expand decodes per run by default.
	DefaultMaximumRunBytes = 1 << 16

	// decodedPrologue starts the source a run's instructions are parsed in.
	decodedPrologue = "TEXT ·decoded(SB), $0\n"

	// decodedName is the file name decoded instructions are parsed under.
	decodedName = "decoded.s"
)

var (
	// ErrUnsupported reports missing architecture tables or an unsupported architecture.
	ErrUnsupported = errors.New("decode: architecture not supported")

	// ErrInvalid reports a decoder failure or invalid directive operands.
	ErrInvalid = errors.New("decode: not a valid instruction")

	// ErrTruncated reports a decoded length that exceeds the remaining bytes.
	ErrTruncated = errors.New("decode: run ends inside an instruction")

	// ErrUnparsed reports that asmast could not parse a decoded instruction.
	ErrUnparsed = errors.New("decode: Go syntax not parsed")

	// ErrParseLimit reports a preprocessing error such as exceeding the token limit. The
	// entry error also wraps ErrUnparsed and the *diag.Error so errors.Is can match
	// diag.ErrPreprocess.
	ErrParseLimit = errors.New("decode: parse limit reached")

	// ErrSplit reports an instruction that starts inside a directive.
	ErrSplit = errors.New("decode: instruction straddles directives")

	// ErrRunTooLarge reports a run that exceeds the decoding limit.
	ErrRunTooLarge = errors.New("decode: run exceeds the maximum run size")

	// ErrCancelled reports interrupted expansion. The returned error also wraps the
	// cancellation cause.
	ErrCancelled = errors.New("decode: expansion cancelled")

	// rawWidths maps directives to byte widths before the x86 WORD adjustment.
	rawWidths = map[string]int{"BYTE": widthByte, "WORD": widthLong, "LONG": widthLong, "DWORD": widthQuad,
		"QUAD": widthQuad, "OCTA": widthOcta}

	// firstDecodedLine is the line of the first decoded instruction, after decodedPrologue.
	firstDecodedLine = strings.Count(decodedPrologue, "\n") + 1
)

// Decoded is one instruction decoded from raw encodings.
type Decoded struct {
	// Err explains why decoding or parsing failed and is nil on success.
	Err error

	// Instruction points to the parsed instruction or is nil on failure. Its range matches
	// the first directive in Origin.
	Instruction *ast.Instruction

	// Text holds the Go assembly spelling when available.
	Text string

	// Origin lists the original directives that supplied the instruction bytes.
	Origin []*ast.Instruction

	// Offset is where its bytes start in the run.
	Offset int

	// Length gives the instruction size in bytes or the distance to skip on failure.
	Length int

	// Target holds the destination byte offset or -1 for a target before the run or an
	// instruction without a known target.
	Target int

	// External reports a target before the first byte or strictly past the end. A target
	// exactly at the end is internal.
	External bool
}

// Option configures Expand.
type Option func(*settings)

// ParseLimits bounds each parse of decoded instructions.
//
// Zero selects the parser default. A negative limit leaves all submitted instructions
// unparsed.
type ParseLimits struct {
	// MaximumTokens caps preprocessed tokens.
	MaximumTokens int

	// MaximumTokenReads caps token reads during preprocessing.
	MaximumTokenReads int

	// MaximumExpressionDepth caps nesting in constant expressions.
	MaximumExpressionDepth int
}

// Run is a run of consecutive raw directives and what they decode to.
type Run struct {
	// Err wraps ErrRunTooLarge when the run exceeds the size limit and is nil otherwise.
	Err error

	// Directives lists the original raw directives in source order.
	Directives []*ast.Instruction

	// Decoded lists instructions and decoding failures in byte order.
	Decoded []Decoded

	// Bytes are the run's bytes in memory order.
	Bytes []byte

	// starts holds the byte offset each directive starts at, then the run's length.
	starts []int

	// invalidDirectives marks directives whose operands were not integer immediates.
	invalidDirectives []bool

	// First indexes the first directive among the function's instructions, excluding labels
	// and other statements.
	First int
}

// settings holds Expand's configuration.
type settings struct {
	// parseLimits are applied to every parse of decoded instructions.
	parseLimits ParseLimits

	// maximumRunBytes caps the bytes of a run that is decoded.
	maximumRunBytes int
}

// offsetHeap is a min-heap of pending branch targets.
type offsetHeap []int

// Len returns the number of pending targets.
//
// Returns int which is the count.
func (h offsetHeap) Len() int { return len(h) }

// Less orders targets by offset.
//
// Takes left (int) which indexes the first target.
// Takes right (int) which indexes the second target.
//
// Returns bool which is true when left's offset is smaller.
func (h offsetHeap) Less(left, right int) bool { return h[left] < h[right] }

// Swap exchanges two targets.
//
// Takes left (int) which indexes the first target.
// Takes right (int) which indexes the second target.
func (h offsetHeap) Swap(left, right int) { h[left], h[right] = h[right], h[left] }

// Push appends an integer target and ignores other types.
//
// Takes value (any) which is the int offset, as container/heap requires.
func (h *offsetHeap) Push(value any) {
	if offset, ok := value.(int); ok {
		*h = append(*h, offset)
	}
}

// Pop removes the last target and panics if the heap is empty.
//
// Returns any which is the int offset, as container/heap requires.
func (h *offsetHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

// resume skips embedded data after a jump without skipping earlier branch targets.
//
// Takes next (int) which is the offset after the jump.
// Takes target (int) which is the jump's target.
//
// Returns int which is the first pending offset at or after next, capped at target.
func (h *offsetHeap) resume(next, target int) int {
	for h.Len() > 0 && (*h)[0] < next {
		heap.Pop(h)
	}
	if h.Len() > 0 && (*h)[0] < target {
		return (*h)[0]
	}
	return target
}

// IsRaw reports whether an instruction is a raw directive.
//
// Takes instruction (*ast.Instruction) which may be nil.
//
// Returns bool which is true for WORD, BYTE, LONG, QUAD, DWORD and OCTA.
func IsRaw(instruction *ast.Instruction) bool {
	if instruction == nil {
		return false
	}
	_, ok := rawWidths[instruction.Canonical]
	return ok
}

// WithParseLimits sets parser limits for decoded instructions.
//
// Takes limits (ParseLimits) which bounds each parse.
//
// Returns Option which applies the parser limits.
func WithParseLimits(limits ParseLimits) Option {
	return func(current *settings) {
		current.parseLimits = limits
	}
}

// WithMaximumRunBytes limits the size of each run Expand decodes.
//
// Larger runs retain their bytes and directives but have no decoded instructions. Their
// Err field wraps ErrRunTooLarge.
//
// Takes maximum (int) which sets the byte limit when positive and leaves it unchanged
// otherwise.
//
// Returns Option which applies the cap.
func WithMaximumRunBytes(maximum int) Option {
	return func(current *settings) {
		if maximum > 0 {
			current.maximumRunBytes = maximum
		}
	}
}

// Expand decodes runs of consecutive raw directives in a function.
//
// A nil function produces no runs or error. Otherwise Expand requires non-nil tables even
// for an empty body. An unsupported architecture leaves gathered runs undecoded.
// Cancellation preserves completed runs. Individual failures appear in Run.Err or
// Decoded.Err.
//
// Takes function (*resolve.Function) which supplies the raw directives.
// Takes tables (*arch.Tables) which describes its architecture.
// Takes options (...Option) which set the run size cap and parse limits.
//
// Returns []Run which lists gathered runs in source order or is nil if none were found.
// Returns error which matches ErrUnsupported for missing tables or runs without a
// decoder, or ErrCancelled on cancellation.
func Expand(ctx context.Context, function *resolve.Function, tables *arch.Tables, options ...Option) ([]Run, error) {
	if function == nil {
		return nil, nil
	}
	if tables == nil {
		return nil, ErrUnsupported
	}
	current := settings{parseLimits: ParseLimits{MaximumTokens: 0, MaximumTokenReads: 0, MaximumExpressionDepth: 0}, maximumRunBytes: DefaultMaximumRunBytes}
	for _, option := range options {
		if option != nil {
			option(&current)
		}
	}
	runs := gather(function.Body, tables)
	if len(runs) == 0 {
		return nil, nil
	}
	decoder, ok := decoders[tables.GOARCH]
	if !ok {
		return runs, fmt.Errorf(errorTextFormat, ErrUnsupported, tables.GOARCH)
	}
	parseOptions := []asmast.Option{
		asmast.WithGOARCH(tables.GOARCH),
		asmast.WithoutDefaultIncludes(),
		asmast.WithTolerant(),
		asmast.WithOpener(preprocess.MapOpener{}),
		asmast.WithMaximumTokens(current.parseLimits.MaximumTokens),
		asmast.WithMaximumTokenReads(current.parseLimits.MaximumTokenReads),
		asmast.WithMaximumExpressionDepth(current.parseLimits.MaximumExpressionDepth),
	}
	for index := range runs {
		if err := ctx.Err(); err != nil {
			return runs, fmt.Errorf(wrapTwoFormat, ErrCancelled, context.Cause(ctx))
		}
		if len(runs[index].Bytes) > current.maximumRunBytes {
			runs[index].Err = fmt.Errorf("%w: %d bytes, more than %d; raise it with decode.WithMaximumRunBytes", ErrRunTooLarge, len(runs[index].Bytes), current.maximumRunBytes)
			continue
		}
		decoded, err := decodeRun(ctx, &runs[index], decoder, tables.Instructions, parseOptions)
		if err != nil {
			return runs, err
		}
		runs[index].Decoded = decoded
	}
	return runs, nil
}

// gather groups consecutive raw directives into runs. Any other statement, including a
// label, breaks a run.
//
// Takes body ([]ast.Statement) which are the function's statements.
// Takes tables (*arch.Tables) which gives the byte order and widths.
//
// Returns []Run which holds the runs, without decoded instructions.
func gather(body []ast.Statement, tables *arch.Tables) []Run {
	var runs []Run
	var order binary.AppendByteOrder = binary.LittleEndian
	if tables.BigEndian {
		order = binary.BigEndian
	}
	x86 := tables.Family == arch.FamilyAMD64 || tables.Family == arch.FamilyI386
	instructionIndex := 0
	inRun := false
	for _, statement := range body {
		instruction, isInstruction := statement.(*ast.Instruction)
		if !isInstruction {
			inRun = false
			continue
		}
		currentIndex := instructionIndex
		instructionIndex++
		if !IsRaw(instruction) {
			inRun = false
			continue
		}
		if !inRun {
			runs = append(runs, Run{Err: nil, First: currentIndex, Directives: nil, Decoded: nil, Bytes: nil, starts: nil, invalidDirectives: nil})
			inRun = true
		}
		run := &runs[len(runs)-1]
		run.Directives = append(run.Directives, instruction)
		run.starts = append(run.starts, len(run.Bytes))
		bytesOut, valid := appendDirective(run.Bytes, instruction, width(instruction.Canonical, x86), order)
		run.Bytes = bytesOut
		run.invalidDirectives = append(run.invalidDirectives, !valid)
	}
	for index := range runs {
		runs[index].starts = append(runs[index].starts, len(runs[index].Bytes))
	}
	return runs
}

// width finds the byte width of one raw operand.
//
// Takes canonical (string) which is the directive.
// Takes x86 (bool) which is true on 386 and amd64, where WORD is two bytes.
//
// Returns int which is the width.
func width(canonical string, x86 bool) int {
	if x86 && canonical == "WORD" {
		return widthWord
	}
	return rawWidths[canonical]
}

// appendDirective appends one fixed-width value per operand.
//
// A missing operand list or a non-immediate operand contributes one zero value. OCTA
// stores the immediate in the low eight bytes and clears the high eight.
//
// Takes out ([]byte) which receives the bytes.
// Takes instruction (*ast.Instruction) which is the directive.
// Takes size (int) which is its width.
// Takes order (binary.AppendByteOrder) which is the architecture's byte order.
//
// Returns []byte which is out with the bytes appended.
// Returns bool which reports whether the directive has operands and all are integer
// immediates.
func appendDirective(out []byte, instruction *ast.Instruction, size int, order binary.AppendByteOrder) ([]byte, bool) {
	operands := instruction.Operands
	if len(operands) == 0 {
		return append(out, make([]byte, size)...), false
	}
	var zeroQuad [widthQuad]byte
	valid := true
	for _, operand := range operands {
		var value uint64
		if immediate, ok := operand.(*ast.Immediate); ok {
			value = immediate.Value
		} else {
			valid = false
		}
		switch size {
		case widthByte:
			out = append(out, byte(value))
		case widthWord:
			out = order.AppendUint16(out, uint16(value))
		case widthLong:
			out = order.AppendUint32(out, uint32(value))
		case widthOcta:
			if order == binary.BigEndian {
				out = order.AppendUint64(append(out, zeroQuad[:]...), value)
			} else {
				out = append(order.AppendUint64(out, value), zeroQuad[:]...)
			}
		default:
			out = order.AppendUint64(out, value)
		}
	}
	return out, valid
}

// decodeRun decodes and parses a run, skipping data after forward unconditional jumps up
// to the next known target.
//
// Takes run (*Run) which supplies the bytes and original directives.
// Takes decoder (architectureDecoder) which decodes the architecture.
// Takes known (map[string]arch.Instruction) which are the assembler's mnemonics.
// Takes parseOptions ([]asmast.Option) which configure the parse.
//
// Returns []Decoded which holds the instructions.
// Returns error which wraps ErrCancelled when ctx ends first.
func decodeRun(ctx context.Context, run *Run, decoder architectureDecoder, known map[string]arch.Instruction, parseOptions []asmast.Option) ([]Decoded, error) {
	var out []Decoded
	var pending offsetHeap
	for offset := 0; offset < len(run.Bytes); {
		entry, text := decodeAt(run, decoder, known, offset)
		out = append(out, entry)
		next := offset + max(entry.Length, 1)
		if entry.Err == nil && entry.Target >= next && entry.Target < len(run.Bytes) && !unconditional(text) {
			heap.Push(&pending, entry.Target)
		}
		if entry.Err == nil && unconditional(text) && entry.Target > next && entry.Target <= len(run.Bytes) {
			next = pending.resume(next, entry.Target)
		}
		offset = next
	}
	if err := parse(ctx, out, parseOptions); err != nil {
		return nil, err
	}
	return out, nil
}

// decodeAt decodes one instruction. Decoder errors take precedence over invalid
// directives, truncation and a start inside a directive, in that order.
//
// Takes run (*Run) which supplies the bytes and original directives.
// Takes decoder (architectureDecoder) which decodes the architecture.
// Takes known (map[string]arch.Instruction) which are the assembler's mnemonics.
// Takes offset (int) which is where the instruction starts.
//
// Returns Decoded which is the instruction, not yet parsed.
// Returns string which is its Go syntax.
func decodeAt(run *Run, decoder architectureDecoder, known map[string]arch.Instruction, offset int) (Decoded, string) {
	found, err := guarded(decoder.decode, run.Bytes[offset:], safeconv.IntToUint64(offset))
	if err == nil && decoder.respell != nil {
		found.text = decoder.respell(found.text, known)
	}
	length := found.length
	if err == nil && length <= 0 {
		err = fmt.Errorf("%w: zero-length instruction", ErrInvalid)
	}
	if err != nil {
		length = max(length, decoder.step)
	}
	origin, hasInvalid := origins(run, offset, length)
	entry := Decoded{
		Err:         err,
		Instruction: nil,
		Text:        found.text,
		Offset:      offset,
		Length:      length,
		Target:      -1,
		External:    false,
		Origin:      origin,
	}
	switch {
	case err == nil && hasInvalid:
		entry.Err = fmt.Errorf("%w: non-immediate raw directive operand", ErrInvalid)
	case err == nil && offset+length > len(run.Bytes):
		entry.Err = ErrTruncated
	case err == nil && !startsAtDirective(run.starts, offset):
		entry.Err = ErrSplit
	}
	if found.hasTarget {
		if found.target < 0 {
			entry.External = true
		} else {
			entry.Target = found.target
			entry.External = found.target > len(run.Bytes)
		}
	}
	return entry, found.text
}

// unconditional reports whether Go syntax is an unconditional jump.
//
// Takes text (string) which is the instruction.
//
// Returns bool which is true for JMP, B, and the BR of ppc64 and s390x.
func unconditional(text string) bool {
	mnemonic, _, _ := strings.Cut(text, " ")
	return mnemonic == "JMP" || mnemonic == "B" || mnemonic == "BR"
}

// guarded converts decoder panics into errors wrapping ErrInvalid.
//
// Takes decoder (decoder) which reads the first instruction in data.
// Takes data ([]byte) which holds the bytes.
// Takes offset (uint64) which is their offset in the run.
//
// Returns decodedInstruction which is the instruction.
// Returns error which wraps ErrInvalid when the decoder failed or panicked.
func guarded(decoder decoder, data []byte, offset uint64) (found decodedInstruction, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			found = decodedInstruction{text: "", length: 0, target: 0, hasTarget: false}
			err = fmt.Errorf("%w: decoder panicked: %v", ErrInvalid, recovered)
		}
	}()
	return decoder(data, offset)
}

// startsAtDirective tests whether an offset begins a directive.
//
// Takes starts ([]int) which lists directive offsets followed by the run length.
// Takes offset (int) which is the instruction's first byte.
//
// Returns bool which is true at a directive's start.
func startsAtDirective(starts []int, offset int) bool {
	if len(starts) <= 1 {
		return false
	}
	_, found := slices.BinarySearch(starts[:len(starts)-1], offset)
	return found
}

// origins finds the directives that overlap an instruction.
//
// Takes run (*Run) which supplies the bytes and original directives.
// Takes offset (int) which is the instruction's first byte.
// Takes length (int) which is its length.
//
// Returns []*ast.Instruction which holds the directives.
// Returns bool which is true when an overlapping directive was invalid.
func origins(run *Run, offset, length int) ([]*ast.Instruction, bool) {
	if len(run.Directives) == 0 {
		return nil, false
	}
	index, exact := slices.BinarySearch(run.starts[:len(run.Directives)], offset)
	if !exact && index > 0 {
		index--
	}
	var out []*ast.Instruction
	invalid := false
	end := offset + length
	for ; index < len(run.Directives) && run.starts[index] < end; index++ {
		if run.starts[index+1] > offset {
			out = append(out, run.Directives[index])
			if index < len(run.invalidDirectives) && run.invalidDirectives[index] {
				invalid = true
			}
		}
	}
	return out, invalid
}

// parse attaches parsed instructions to decoded entries.
//
// A batch failure marks all submitted entries as unparsed. Lines with diagnostics or
// without exactly one statement are retried individually.
//
// Takes out ([]Decoded) which receives the parsed instructions or errors.
// Takes parseOptions ([]asmast.Option) which configure the parse.
//
// Returns error which wraps ErrCancelled when ctx ends first.
func parse(ctx context.Context, out []Decoded, parseOptions []asmast.Option) error {
	var source strings.Builder
	source.WriteString(decodedPrologue)
	var lines []int
	for index := range out {
		if out[index].Err == nil {
			lines = append(lines, index)
			source.WriteString("\t" + out[index].Text + "\n")
		}
	}
	if len(lines) == 0 {
		return nil
	}
	file, err := asmast.ParseFile(ctx, decodedName, []byte(source.String()), parseOptions...)
	if errors.Is(err, asmast.ErrCancelled) {
		return fmt.Errorf(wrapTwoFormat, ErrCancelled, err)
	}
	if err != nil {
		markUnparsed(out, lines, err)
		return nil
	}
	if fatal := preprocessFatal(file); fatal != nil {
		markUnparsed(out, lines, fatal)
		return nil
	}
	program := resolve.Resolve(file)
	if len(file.Diagnostics) == 0 && onOwnLines(file, program, len(lines)) {
		for position, index := range lines {
			assignParsed(&out[index], program.Functions[0].Body[position])
		}
		return nil
	}
	return assignByLine(ctx, out, lines, file, program, parseOptions)
}

// onOwnLines checks for one statement per decoded line in source order.
//
// Takes file (*ast.File) which is the batch parse.
// Takes program (*resolve.Program) which holds its function.
// Takes count (int) which is how many instructions were parsed.
//
// Returns bool which is true when the statements line up with the instructions.
func onOwnLines(file *ast.File, program *resolve.Program, count int) bool {
	if len(program.Functions) != 1 || len(program.Functions[0].Body) != count {
		return false
	}
	for position, statement := range program.Functions[0].Body {
		if file.Location(statement).Logical().Line != firstDecodedLine+position {
			return false
		}
	}
	return true
}

// assignByLine matches statements by line and retries lines with diagnostics, missing
// statements or multiple statements in isolation.
//
// Takes out ([]Decoded) which receives the parsed instructions or errors.
// Takes lines ([]int) which are the indexes of out that were parsed, in source order.
// Takes file (*ast.File) which is the batch parse.
// Takes program (*resolve.Program) which holds its function.
// Takes parseOptions ([]asmast.Option) which configure single parses.
//
// Returns error which wraps ErrCancelled when ctx ends first.
func assignByLine(ctx context.Context, out []Decoded, lines []int, file *ast.File, program *resolve.Program, parseOptions []asmast.Option) error {
	byLine, failing := statementsByLine(file, program)
	for position, index := range lines {
		line := firstDecodedLine + position
		statement, found := byLine[line]
		if found && statement != nil && !failing[line] {
			assignParsed(&out[index], statement)
			continue
		}
		if err := parseSingle(ctx, &out[index], parseOptions); err != nil {
			return err
		}
	}
	return nil
}

// parseSingle parses one decoded instruction on its own so errors cannot affect peers.
//
// Takes entry (*Decoded) which receives the instruction or ErrUnparsed.
// Takes parseOptions ([]asmast.Option) which configure the parse.
//
// Returns error which wraps ErrCancelled when ctx ends first.
func parseSingle(ctx context.Context, entry *Decoded, parseOptions []asmast.Option) error {
	text := decodedPrologue + "\t" + entry.Text + "\n"
	file, err := asmast.ParseFile(ctx, decodedName, []byte(text), parseOptions...)
	if errors.Is(err, asmast.ErrCancelled) {
		return fmt.Errorf(wrapTwoFormat, ErrCancelled, err)
	}
	if err != nil {
		entry.Err = fmt.Errorf("%w: %s: %w", ErrUnparsed, entry.Text, err)
		return nil
	}
	if fatal := preprocessFatal(file); fatal != nil {
		entry.Err = fmt.Errorf("%w: %s: %w", ErrUnparsed, entry.Text, fatal)
		return nil
	}
	program := resolve.Resolve(file)
	if len(program.Functions) != 1 || len(program.Functions[0].Body) != 1 {
		entry.Err = fmt.Errorf(errorTextFormat, ErrUnparsed, entry.Text)
		return nil
	}
	assignParsed(entry, program.Functions[0].Body[0])
	return nil
}

// statementsByLine indexes statements and diagnostics by logical line number.
//
// Takes file (*ast.File) which is the batch parse.
// Takes program (*resolve.Program) which holds its function.
//
// Returns map[int]ast.Statement which maps each occupied line to its only statement or
// nil for multiple statements.
// Returns map[int]bool which holds the lines with diagnostics.
func statementsByLine(file *ast.File, program *resolve.Program) (map[int]ast.Statement, map[int]bool) {
	failing := make(map[int]bool, len(file.Diagnostics))
	for _, diagnostic := range file.Diagnostics {
		failing[diagnostic.Location.Logical().Line] = true
	}
	byLine := map[int]ast.Statement{}
	for _, function := range program.Functions {
		for _, statement := range function.Body {
			line := file.Location(statement).Logical().Line
			if _, seen := byLine[line]; seen {
				byLine[line] = nil
				continue
			}
			byLine[line] = statement
		}
	}
	return byLine, failing
}

// preprocessFatal finds the first preprocessing error.
//
// Takes file (*ast.File) which is the parse.
//
// Returns error which wraps ErrParseLimit and the *diag.Error or is nil when
// preprocessing succeeded.
func preprocessFatal(file *ast.File) error {
	for _, diagnostic := range file.Diagnostics {
		if diagnostic.Stage == diag.StagePreprocess && diagnostic.Severity == diag.SeverityError {
			return fmt.Errorf(wrapTwoFormat, ErrParseLimit, &diag.Error{Diagnostic: diagnostic})
		}
	}
	return nil
}

// markUnparsed gives every parsed line the same ErrUnparsed reason.
//
// Takes out ([]Decoded) which receives the errors.
// Takes lines ([]int) which are the indexes that were parsed.
// Takes reason (error) which each entry wraps alongside ErrUnparsed.
func markUnparsed(out []Decoded, lines []int, reason error) {
	for _, index := range lines {
		out[index].Err = fmt.Errorf(wrapTwoFormat, ErrUnparsed, reason)
	}
}

// assignParsed attaches an instruction with the range of its first directive or records
// ErrUnparsed. Jumps and instructions with known targets tolerate bad operands because
// relative targets can use decoder syntax such as ".+N".
//
// Takes entry (*Decoded) which receives Instruction or Err.
// Takes statement (ast.Statement) which is the parsed statement.
func assignParsed(entry *Decoded, statement ast.Statement) {
	instruction, ok := statement.(*ast.Instruction)
	if !ok || instruction.Canonical == "" || len(entry.Origin) == 0 {
		entry.Err = fmt.Errorf(errorTextFormat, ErrUnparsed, entry.Text)
		return
	}
	if !instruction.Jump && entry.Target < 0 && !entry.External && hasBadOperand(instruction) {
		entry.Err = fmt.Errorf(errorTextFormat, ErrUnparsed, entry.Text)
		return
	}
	instruction.Range = entry.Origin[0].Range
	entry.Instruction = instruction
}

// hasBadOperand reports whether an instruction contains any BadOperand.
//
// Takes instruction (*ast.Instruction) which is the instruction to inspect.
//
// Returns bool which is true when any operand failed to parse.
func hasBadOperand(instruction *ast.Instruction) bool {
	for _, operand := range instruction.Operands {
		if _, bad := operand.(*ast.BadOperand); bad {
			return true
		}
	}
	return false
}
