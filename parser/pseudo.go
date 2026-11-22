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
	"fmt"
	"math"
	"strconv"
	"strings"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/token"
)

const (
	// textFlagNOSPLIT is the NOSPLIT text flag.
	textFlagNOSPLIT = 4

	// dataSizeWord is a four-byte DATA value.
	dataSizeWord = 4

	// dataSizeDoubleWord is an eight-byte DATA value.
	dataSizeDoubleWord = 8

	// wordText is the TEXT pseudo-instruction.
	wordText = "TEXT"

	// wordData is the DATA pseudo-instruction.
	wordData = "DATA"

	// wordGlobl is the GLOBL pseudo-instruction.
	wordGlobl = "GLOBL"

	// wordPcdata is the PCDATA pseudo-instruction.
	wordPcdata = "PCDATA"

	// wordFuncdata is the FUNCDATA pseudo-instruction.
	wordFuncdata = "FUNCDATA"

	// wordPcalign is the PCALIGN pseudo-instruction.
	wordPcalign = "PCALIGN"
)

// pseudo parses a pseudo-instruction. After a jump, the jump flag stays set and a bare
// symbol in a pseudo-instruction counts as a label.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which is the parsed statement.
// Returns bool which is false when the word is not a pseudo-instruction.
func (p *parser) pseudo(current line, statementRange ast.Range) (ast.Statement, bool) {
	switch current.word {
	case wordData, wordFuncdata, wordGlobl, wordPcdata, wordPcalign, wordText:
	default:
		return nil, false
	}
	p.stage = diag.StagePseudo
	var statement ast.Statement
	switch current.word {
	case wordData:
		statement = p.data(current, statementRange)
	case wordFuncdata:
		statement = p.funcdata(current, statementRange)
	case wordGlobl:
		statement = p.globl(current, statementRange)
	case wordPcdata:
		statement = p.pcdata(current, statementRange)
	case wordPcalign:
		statement = p.pcalign(current, statementRange)
	default:
		statement = p.text(current, statementRange)
	}
	return statement, true
}

// text parses a TEXT directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the TEXT directive or a bad statement.
func (p *parser) text(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != operandsTwo && len(current.operands) != operandsThree {
		p.errorf("expect two or three operands for TEXT")
		return bad(current, statementRange, nil)
	}
	p.stage = diag.StageResolve
	p.patch()
	p.stage = diag.StagePseudo
	clear(p.labels)
	symbolAddress := p.address(current.operands[0])
	operands := p.arena.operands(len(current.operands))
	operands = append(operands, symbolAddress.node(p))
	if !p.validSymbol(wordText, symbolAddress, false) {
		return bad(current, statementRange, operands)
	}
	name := symbolAddress.symbolName
	next := 1
	var flags ast.Operand
	flagValue := int64(0)
	if len(current.operands) == operandsThree {
		flagAddress := p.address(current.operands[1])
		flagValue = p.constantPseudo(wordText, flagAddress)
		flags = flagAddress.node(p)
		operands = append(operands, flags)
		next++
	}
	if symbolAddress.symbol != nil && symbolAddress.symbol.ABI == "ABIInternal" && flagValue&textFlagNOSPLIT == 0 {
		p.errorf("TEXT %q: ABIInternal requires NOSPLIT", name)
	}
	frame, ok := p.frameSize(current.operands[next], name)
	if !ok {
		return bad(current, statementRange, operands)
	}
	operands = append(operands, frame)
	p.defineLabelsAtPseudo()
	node := p.arena.texts.next()
	*node = ast.Text{
		Symbol:     symbolMemory(operands[0]),
		Flags:      flags,
		Frame:      frame,
		Operands:   operands,
		Range:      statementRange,
		FlagsValue: flagValue,
	}
	return node
}

// frameSize parses the $frame-args operand of TEXT.
//
// Takes items ([]int) which holds the operand's token indices.
// Takes name (string) which is the function name, for messages.
//
// Returns *ast.FrameSize which is the parsed operand.
// Returns bool which is false after an error.
func (p *parser) frameSize(items []int, name string) (*ast.FrameSize, bool) {
	if len(items) < operandsTwo || p.tokens[items[0]].Kind != '$' {
		p.errorf("TEXT %s: frame size must be an immediate constant", name)
		return nil, false
	}
	frameStart := items[0]
	frameEnd := items[len(items)-1] + 1
	remaining := items[1:]
	negative := false
	if p.tokens[remaining[0]].Kind == '-' {
		negative = true
		remaining = remaining[1:]
	}
	if len(remaining) == 0 || p.tokens[remaining[0]].Kind != token.Integer {
		p.errorf("TEXT %s: frame size must be an immediate constant", name)
		return nil, false
	}
	frameValue := p.positiveAtoi(p.tokens[remaining[0]].Value())
	if negative {
		frameValue = -frameValue
	}
	argumentsValue := ast.ArgumentSizeUnknown
	remaining = remaining[1:]
	if len(remaining) > 0 {
		if len(remaining) != operandsTwo || p.tokens[remaining[0]].Kind != '-' || p.tokens[remaining[1]].Kind != token.Integer {
			p.errorf("TEXT %s: argument size must be of form -integer", name)
			return nil, false
		}
		argumentsValue = p.positiveAtoi(p.tokens[remaining[1]].Value())
	}
	frame := p.arena.frameSizes.next()
	*frame = ast.FrameSize{Start: frameStart, End: frameEnd, Frame: frameValue, Arguments: argumentsValue}
	return frame, true
}

// data parses a DATA directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the DATA directive or a bad statement.
func (p *parser) data(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != operandsTwo {
		p.errorf("expect two operands for DATA")
		return bad(current, statementRange, nil)
	}
	items := current.operands[0]
	count := len(items)
	if count < operandsThree || p.tokens[items[count-2]].Kind != '/' || p.tokens[items[count-1]].Kind != token.Integer {
		p.errorf("expect /size for DATA argument")
		return bad(current, statementRange, nil)
	}
	sizeText := p.tokens[items[count-1]].Value()
	size, err := strconv.Atoi(sizeText)
	if err != nil {
		p.errorf("bad size for DATA argument: %q", sizeText)
	}
	symbolAddress := p.address(items[:count-2])
	target := p.arena.dataAddresses.next()
	*target = ast.DataAddress{Memory: symbolMemory(symbolAddress.node(p)), Start: items[0], End: items[count-1] + 1, Size: size}
	operands := p.arena.operands(operandsTwo)
	operands = append(operands, target)
	if !p.validSymbol(wordData, symbolAddress, true) {
		return bad(current, statementRange, operands)
	}
	name := symbolAddress.symbolName
	valueAddress := p.address(current.operands[1])
	value := valueAddress.node(p)
	operands = append(operands, value)
	switch valueAddress.kind {
	case kindConstant, kindFloat, kindString, kindAddress:
	default:
		p.errorf("DATA value must be an immediate constant or address")
		return bad(current, statementRange, operands)
	}
	if p.dataAddress == nil {
		p.dataAddress = map[string]int64{}
	}
	if last, ok := p.dataAddress[name]; ok && symbolAddress.offset < last {
		p.errorf("overlapping DATA entry for %s", name)
		return bad(current, statementRange, operands)
	}
	if size > 0 && symbolAddress.offset > math.MaxInt64-int64(size) {
		p.dataAddress[name] = math.MaxInt64
	} else {
		p.dataAddress[name] = symbolAddress.offset + int64(size)
	}
	p.checkDataSize(valueAddress.kind, size)
	node := p.arena.dataStatements.next()
	*node = ast.Data{Target: target, Value: value, Operands: operands, Range: statementRange}
	return node
}

// checkDataSize validates the size of a DATA value.
//
// Takes kind (addressKind) which is the value's kind.
// Takes size (int) which is the DATA size.
func (p *parser) checkDataSize(kind addressKind, size int) {
	switch kind {
	case kindConstant:
		switch size {
		case 1, 2, dataSizeWord, dataSizeDoubleWord:
		default:
			p.errorf("bad int size for DATA argument: %d", size)
		}
	case kindFloat:
		switch size {
		case dataSizeWord, dataSizeDoubleWord:
		default:
			p.errorf("bad float size for DATA argument: %d", size)
		}
	case kindAddress:
		if size != p.tables.PointerSize {
			p.errorf("bad addr size for DATA argument: %d", size)
		}
	default:
	}
}

// globl parses a GLOBL directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the GLOBL directive or a bad statement.
func (p *parser) globl(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != operandsTwo && len(current.operands) != operandsThree {
		p.errorf("expect two or three operands for GLOBL")
		return bad(current, statementRange, nil)
	}
	symbolAddress := p.address(current.operands[0])
	operands := p.arena.operands(len(current.operands))
	operands = append(operands, symbolAddress.node(p))
	if !p.validSymbol(wordGlobl, symbolAddress, false) {
		return bad(current, statementRange, operands)
	}
	next := 1
	var flags ast.Operand
	flagValue := int64(0)
	if len(current.operands) == operandsThree {
		flagAddress := p.address(current.operands[1])
		flagValue = p.constantPseudo(wordGlobl, flagAddress)
		flags = flagAddress.node(p)
		operands = append(operands, flags)
		next++
	}
	sizeAddress := p.address(current.operands[next])
	size := sizeAddress.node(p)
	operands = append(operands, size)
	if !p.validImmediate(wordGlobl, sizeAddress) {
		return bad(current, statementRange, operands)
	}
	node := p.arena.globls.next()
	*node = ast.Globl{
		Symbol:     symbolMemory(operands[0]),
		Flags:      flags,
		Size:       size,
		Operands:   operands,
		Range:      statementRange,
		FlagsValue: flagValue,
		SizeValue:  sizeAddress.offset,
	}
	return node
}

// pcdata parses a PCDATA directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the PCDATA directive or a bad statement.
func (p *parser) pcdata(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != operandsTwo {
		p.errorf("expect two operands for PCDATA")
		return bad(current, statementRange, nil)
	}
	keyAddress := p.address(current.operands[0])
	operands := p.arena.operands(operandsTwo)
	operands = append(operands, keyAddress.node(p))
	if !p.validImmediate(wordPcdata, keyAddress) {
		return bad(current, statementRange, operands)
	}
	valueAddress := p.address(current.operands[1])
	operands = append(operands, valueAddress.node(p))
	if !p.validImmediate(wordPcdata, valueAddress) {
		return bad(current, statementRange, operands)
	}
	p.defineLabelsAtPseudo()
	return &ast.Pcdata{Key: operands[0], Value: operands[1], Operands: operands, Range: statementRange}
}

// pcalign parses a PCALIGN directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the PCALIGN directive or a bad statement.
func (p *parser) pcalign(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != 1 {
		p.errorf("expect one operand for PCALIGN")
		return bad(current, statementRange, nil)
	}
	alignmentAddress := p.address(current.operands[0])
	operands := p.arena.operands(1)
	operands = append(operands, alignmentAddress.node(p))
	if !p.validImmediate(wordPcalign, alignmentAddress) {
		return bad(current, statementRange, operands)
	}
	p.defineLabelsAtPseudo()
	return &ast.Pcalign{Alignment: operands[0], Operands: operands, Range: statementRange}
}

// funcdata parses a FUNCDATA directive.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
//
// Returns ast.Statement which holds the FUNCDATA directive or a bad statement.
func (p *parser) funcdata(current line, statementRange ast.Range) ast.Statement {
	if len(current.operands) != operandsTwo {
		p.errorf("expect two operands for FUNCDATA")
		return bad(current, statementRange, nil)
	}
	indexAddress := p.address(current.operands[0])
	operands := p.arena.operands(operandsTwo)
	operands = append(operands, indexAddress.node(p))
	if !p.validImmediate(wordFuncdata, indexAddress) {
		return bad(current, statementRange, operands)
	}
	symbolAddress := p.address(current.operands[1])
	operands = append(operands, symbolAddress.node(p))
	if !p.validSymbol(wordFuncdata, symbolAddress, true) {
		return bad(current, statementRange, operands)
	}
	p.defineLabelsAtPseudo()
	return &ast.Funcdata{Index: operands[0], Symbol: operands[1], Operands: operands, Range: statementRange}
}

// defineLabelsAtPseudo attaches pending labels to a pseudo-instruction, attributing any
// duplicate to the resolve stage.
func (p *parser) defineLabelsAtPseudo() {
	p.stage = diag.StageResolve
	p.defineLabels()
	p.stage = diag.StagePseudo
}

// validSymbol checks for a symbol relative to SB.
//
// Takes pseudo (string) which names the pseudo-instruction.
// Takes target (*address) which is the operand.
// Takes offsetOK (bool) which allows an offset.
//
// Returns bool which is true when the symbol is valid.
func (p *parser) validSymbol(pseudo string, target *address, offsetOK bool) bool {
	if target.failed {
		return false
	}
	if target.symbol == nil || (target.storageClass != storageExtern && target.storageClass != storageStatic) || target.scale != 0 || target.register != 0 {
		p.errorf("%s symbol %q must be a symbol(SB)", pseudo, symbolName(target))
		return false
	}
	if !offsetOK && target.offset != 0 {
		p.errorf("%s symbol %q must not be offset from SB", pseudo, symbolName(target))
		return false
	}
	return true
}

// constantPseudo reads a bare integer operand. After a jump, a bare label also qualifies
// and contributes zero.
//
// Takes pseudo (string) which names the pseudo-instruction.
// Takes target (*address) which is the operand.
//
// Returns int64 which is the value.
func (p *parser) constantPseudo(pseudo string, target *address) int64 {
	if (target.kind != kindMemory && target.kind != kindLabel) || target.storageClass != storageNone || target.register != 0 || target.index != 0 {
		p.errorf("%s: expected integer constant; found %s", pseudo, p.describe(target))
	}
	return target.offset
}

// validImmediate checks for an immediate constant.
//
// Takes pseudo (string) which names the pseudo-instruction.
// Takes target (*address) which is the operand.
//
// Returns bool which is true for an immediate.
func (p *parser) validImmediate(pseudo string, target *address) bool {
	if target.kind != kindConstant || target.storageClass != storageNone || target.register != 0 || target.index != 0 {
		p.errorf("%s: expected immediate constant; found %s", pseudo, p.describe(target))
		return false
	}
	return true
}

// describe formats an operand for a diagnostic.
//
// Takes target (*address) which is the operand.
//
// Returns string which is the rendering.
func (p *parser) describe(target *address) string {
	switch target.kind {
	case kindConstant:
		return fmt.Sprintf("$%d", target.offset)
	case kindRegister:
		if target.hasBaseRegister {
			return p.tables.RegisterName(target.baseRegister.Register)
		}
	default:
	}
	texts := make([]string, 0, target.end-target.start)
	for _, current := range p.tokens[target.start:min(target.end, len(p.tokens))] {
		texts = append(texts, current.Value())
	}
	return strings.Join(texts, "")
}

// bad builds a BadStatement for a pseudo-instruction that failed early.
//
// Takes current (line) which holds the statement's tokens.
// Takes statementRange (ast.Range) which covers the statement.
// Takes operands ([]ast.Operand) which holds any operands parsed.
//
// Returns ast.Statement which is the bad statement.
func bad(current line, statementRange ast.Range, operands []ast.Operand) ast.Statement {
	return &ast.BadStatement{Mnemonic: current.word, Operands: operands, Range: statementRange}
}

// symbolName returns an address's symbol name or the Go assembler's placeholder.
//
// Takes target (*address) which is the operand.
//
// Returns string which is the name.
func symbolName(target *address) string {
	if target.symbol != nil {
		return target.symbolName
	}
	return "<erroneous symbol>"
}

// symbolMemory returns an operand as a memory node, or nil.
//
// Takes operand (ast.Operand) which may refer to a symbol in memory.
//
// Returns *ast.Memory which is the memory node, or nil.
func symbolMemory(operand ast.Operand) *ast.Memory {
	memory, ok := operand.(*ast.Memory)
	if !ok {
		return nil
	}
	return memory
}
