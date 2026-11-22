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
	"strconv"
	"strings"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
	"piko.sh/safeconv"
)

const (
	// predicateSelectTokens is the number of tokens of "Psel, $imm](" in an SVE predicate
	// select.
	predicateSelectTokens = 6

	// predicateImmediateOffset is the position of the immediate within those tokens.
	predicateImmediateOffset = 3

	// vectorLengthMinimumTokens is the fewest tokens an operand with a (VL*n) prefix has.
	vectorLengthMinimumTokens = 5

	// vectorLengthTokens is the number of tokens of "VL*n)".
	vectorLengthTokens = 4

	// vectorLengthCountOffset is the position of n within those tokens.
	vectorLengthCountOffset = 2

	// registerShiftLookahead is the position of the shift operator after "(n)" in a shifted
	// register written R(n)<<s.
	registerShiftLookahead = 3
)

var (
	// eofToken is returned when an operand has no more tokens.
	eofToken = token.Token{File: nil, Expansion: nil, Text: "EOF", Span: zeroSpan(), Kind: token.EOF}
)

// start begins parsing an operand.
//
// Takes items ([]int) which holds the operand's token indices.
func (p *parser) start(items []int) {
	p.input = items
	p.inputPosition = 0
}

// address parses an operand into storage valid for the current statement.
//
// Takes items ([]int) which holds the operand's token indices.
//
// Returns *address which describes the operand.
func (p *parser) address(items []int) *address {
	p.start(items)
	parsed := p.newAddress(items[0], items[len(items)-1]+1)
	errorsBefore := p.errorCount
	p.operand(parsed)
	if p.errorCount != errorsBefore {
		parsed.failed = true
	}
	return parsed
}

// operand parses the current operand into target.
//
// Takes target (*address) which receives the operand.
func (p *parser) operand(target *address) {
	if len(p.input) == 0 {
		p.errorf("empty operand: cannot happen")
		return
	}
	var prefix rune
	switch kind := p.peek(); kind {
	case '$', '*':
		prefix = rune(kind)
		p.next()
	default:
	}
	target.prefix = prefix
	current := p.next()
	if current.Kind == token.Identifier && p.identifierOperand(target, current, prefix) {
		return
	}
	if p.predicateSelect(target, current) {
		return
	}
	if current.Kind == '[' {
		if prefix != 0 {
			p.errorf("illegal use of register list")
		}
		p.registerList(target)
		p.expectOperandEnd()
		return
	}
	if p.vectorLengthMultiple(target) {
		return
	}
	if !p.constantOperand(target, current, prefix) {
		return
	}
	p.registerIndirect(target, prefix)
	p.expectOperandEnd()
}

// identifierOperand resolves an identifier as a register, special operand or symbol.
//
// Takes target (*address) which receives the operand.
// Takes current (token.Token) which is the identifier token.
// Takes prefix (rune) which is the operand prefix.
//
// Returns bool which is true when the operand is complete.
func (p *parser) identifierOperand(target *address, current token.Token, prefix rune) bool {
	name := current.Value()
	if register, present := p.tables.Registers[name]; present {
		p.registerOperand(target, name, register, true, prefix)
		return true
	}
	if _, isPrefix := p.tables.Prefixes[name]; isPrefix && p.peek() == '(' {
		p.registerOperand(target, name, 0, false, prefix)
		return true
	}
	return p.symbolOrSpecial(target, name, prefix)
}

// symbolOrSpecial parses a special operand or a symbol reference.
//
// Takes target (*address) which receives the operand.
// Takes name (string) which is the identifier's substituted text.
// Takes prefix (rune) which is the operand prefix.
//
// Returns bool which is true when the operand is complete.
func (p *parser) symbolOrSpecial(target *address, name string, prefix rune) bool {
	if p.rules.SpecialOperands {
		if _, ok := p.tables.SpecialOperands[name]; ok {
			target.kind = kindSpecial
			target.special = name
		}
	}
	if target.kind != kindSpecial {
		p.symbolReference(target, name, p.qualifySymbol(name), prefix)
	}
	return p.peek() == token.EOF
}

// predicateSelect recognises the ARM64 SVE operand [Psel, $imm](Pn.T). The index retains
// all 64 bits as a signed integer.
//
// Takes target (*address) which receives the operand.
// Takes current (token.Token) which is the operand's first token after any prefix.
//
// Returns bool which is true when the operand was recognised.
func (p *parser) predicateSelect(target *address, current token.Token) bool {
	if current.Kind != '[' || !p.rules.SVE {
		return false
	}
	base := p.inputPosition
	predicatePosition, position, extension, ok := p.predicateShape(base)
	if !ok {
		return false
	}
	p.inputPosition = position + 1
	selectReference, selectOK := p.lookupRegister(p.inputToken(base).Value(), p.input[base])
	predicateReference, predicateOK := p.lookupRegister(p.inputToken(predicatePosition).Value(), p.input[predicatePosition])
	value := p.atoi(p.inputToken(base + predicateImmediateOffset).Value())
	if !selectOK || !predicateOK {
		p.errorf("invalid registers in pregsel operand")
		return true
	}
	switch extension {
	case "B", "H", "S", "D", "Q":
	default:
		p.errorf("invalid P register arrangement: %s", extension)
		return true
	}
	target.kind = kindRegister
	target.predicate = true
	target.setIndexRegister(selectReference)
	target.setBaseRegister(predicateReference)
	target.predicateIndex = safeconv.Uint64ToInt64Reinterpret(value)
	target.predicateArrangement = extension
	p.expectOperandEnd()
	return true
}

// predicateShape checks the tokens of [Psel, $imm](Pn.T) after the '[' at base.
//
// Takes base (int) which is the input position after the '['.
//
// Returns int which is the input position of the predicate register.
// Returns int which is the input position of the closing ')'.
// Returns string which is the predicate arrangement, possibly empty.
// Returns bool which is false when the tokens do not have the shape.
func (p *parser) predicateShape(base int) (predicatePosition, closing int, extension string, ok bool) {
	if base+predicateSelectTokens > len(p.input) || !p.kindsAt(base, token.Identifier, ',', '$', token.Integer, ']', '(') {
		return 0, 0, "", false
	}
	position := base + predicateSelectTokens
	if position >= len(p.input) || p.inputToken(position).Kind != token.Identifier {
		return 0, 0, "", false
	}
	predicatePosition = position
	position++
	if position < len(p.input) && p.inputToken(position).Kind == '.' {
		position++
		if position < len(p.input) && p.inputToken(position).Kind == token.Identifier {
			extension = p.inputToken(position).Value()
			position++
		}
	}
	if position >= len(p.input) || p.inputToken(position).Kind != ')' {
		return 0, 0, "", false
	}
	return predicatePosition, position, extension, true
}

// registerOperand parses an operand starting with a register.
//
// Takes target (*address) which receives the operand.
// Takes name (string) which is the register's substituted name.
// Takes resolvedRegister (int16) which is the register number when resolved is true.
// Takes resolved (bool) which is true when name was already found in tables.Registers.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) registerOperand(target *address, name string, resolvedRegister int16, resolved bool, prefix rune) {
	nameIndex := p.input[p.inputPosition-1]
	if resolved && p.peek() == token.EOF {
		p.simpleRegisterOperand(target, name, nameIndex, resolvedRegister, prefix)
		return
	}
	switch {
	case p.atRegisterShift():
		target.kind = kindShift
		p.registerShift(target, name, nameIndex, prefix)
		p.optionalShiftBase(target)
	case p.atRegisterExtension():
		target.kind = kindRegister
		p.registerExtension(target, name, nameIndex, prefix)
		p.expectOperandEnd()
		return
	default:
		first, second, scale, ok := p.register(name, nameIndex, prefix)
		if ok {
			if scale != 0 {
				p.errorf("expected simple register reference")
			}
			target.kind = kindRegister
			target.setBaseRegister(first)
			target.register = first.Register
			if second != nil {
				p.errorf("cannot happen (Addr.Reg2)")
			}
		}
	}
	p.expectOperandEnd()
}

// simpleRegisterOperand records a single register already found by name.
//
// Takes target (*address) which receives the register.
// Takes name (string) which is the register name.
// Takes nameIndex (int) which is the register's token index.
// Takes resolvedRegister (int16) which is the register's table number.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) simpleRegisterOperand(target *address, name string, nameIndex int, resolvedRegister int16, prefix rune) {
	if prefix != 0 && prefix != '*' {
		p.errorf("prefix %c not allowed for register: %c%s", prefix, prefix, name)
	}
	target.kind = kindRegister
	target.setBaseRegister(ast.RegisterReference{Name: name, Start: nameIndex, End: nameIndex + 1, Number: -1, Register: resolvedRegister})
	target.register = resolvedRegister
}

// optionalShiftBase parses a trailing "(Rbase)" when present. An invalid register leaves
// a placeholder after the diagnostic.
//
// Takes target (*address) which receives the shift base register.
func (p *parser) optionalShiftBase(target *address) {
	if p.peek() != '(' {
		return
	}
	p.next()
	baseToken := p.next()
	baseName := baseToken.Value()
	if !p.atStartOfRegister(baseName) {
		p.errorf("expected register; found %s", baseName)
	}
	base, _ := p.registerReference(baseName, p.input[p.inputPosition-1])
	target.shiftBase = p.arena.registerReference(base)
	target.register = base.Register
	p.get(')')
}

// vectorLengthMultiple parses an ARM64 SVE operand prefixed by (VL*imm) or (-VL*imm). The
// multiplier wraps to int64.
//
// Takes target (*address) which receives the operand.
//
// Returns bool which is true when the prefix was recognised.
func (p *parser) vectorLengthMultiple(target *address) bool {
	if !p.rules.SVE || len(p.input) < vectorLengthMinimumTokens || p.inputToken(0).Kind != '(' {
		return false
	}
	position := 1
	sign := int64(1)
	switch p.inputToken(position).Kind {
	case '-':
		sign = -1
		position++
	case '+':
		position++
	default:
	}
	if position+vectorLengthTokens > len(p.input) || p.inputToken(position).Value() != "VL" || !p.kindsAt(position+1, '*', token.Integer, ')') {
		return false
	}
	if !p.descend() {
		return true
	}
	defer p.ascend()
	multiplier := safeconv.Uint64ToInt64Reinterpret(p.atoi(p.inputToken(position+vectorLengthCountOffset).Value())) * sign
	target.vectorLength = &multiplier
	p.input = p.input[position+vectorLengthTokens:]
	p.inputPosition = 0
	if len(p.input) == 0 {
		p.errorf("empty operand: cannot happen")
		return true
	}
	innerStart := p.input[0]
	outerStart := target.start
	inner := *target
	inner.vectorLength = nil
	p.operand(&inner)
	if inner.vectorLength == nil {
		inner.vectorLength = &multiplier
		inner.innerStart = innerStart
	}
	inner.start = outerStart
	*target = inner
	return true
}

// constantOperand parses a constant or an offset before a register indirection.
//
// Takes target (*address) which receives the operand.
// Takes current (token.Token) which is the operand's first token after any prefix.
// Takes prefix (rune) which is the operand prefix.
//
// Returns bool which is true when parsing continues with a register indirection.
func (p *parser) constantOperand(target *address, current token.Token, prefix rune) bool {
	haveConstant, ok := p.startsConstant(current)
	if !ok {
		return false
	}
	if !haveConstant {
		return true
	}
	p.back()
	if p.have(token.Float) || p.have(token.String) {
		p.literalConstant(target, prefix)
		return false
	}
	expression, value := p.expression()
	target.offsetExpression = expression
	target.offset = safeconv.Uint64ToInt64Reinterpret(value)
	if p.peek() == '(' {
		return true
	}
	switch prefix {
	case '$':
		target.kind = kindConstant
	case '*':
		target.kind = kindIndirect
	default:
		target.kind = kindMemory
	}
	p.expectOperandEnd()
	return false
}

// startsConstant distinguishes a constant from register indirection.
//
// Takes current (token.Token) which is the operand's first token after any prefix.
//
// Returns bool which is true when the operand starts with a constant.
// Returns bool which is false after an error.
func (p *parser) startsConstant(current token.Token) (constant, ok bool) {
	switch current.Kind {
	case token.Integer, token.Float, token.String, token.Char, '+', '-', '~':
		return true, true
	case '(':
		next := p.next()
		if next.Kind == token.EOF {
			p.errorf("missing right parenthesis")
			return false, false
		}
		registerName := next.Value()
		p.back()
		haveConstant := !p.atStartOfRegister(registerName)
		if !haveConstant {
			p.back()
		}
		return haveConstant, true
	default:
		return false, true
	}
}

// literalConstant parses a float or string immediate.
//
// Takes target (*address) which receives the operand.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) literalConstant(target *address, prefix rune) {
	if p.have(token.Float) {
		if prefix != '$' {
			p.errorf("floating-point constant must be an immediate")
		}
		target.kind = kindFloat
		target.floatExpression, target.floatValue = p.floatExpression()
		p.expectOperandEnd()
		return
	}
	if prefix != '$' {
		p.errorf("string constant must be an immediate")
		return
	}
	literal := p.get(token.String).Value()
	value, err := strconv.Unquote(literal)
	if err != nil {
		p.errorf("string parse error: %s", err)
	}
	target.kind = kindString
	target.stringLiteral = literal
	target.stringValue = value
	p.expectOperandEnd()
}

// atStartOfRegister recognises a register name or a register prefix followed by '('.
//
// Takes name (string) which is the identifier.
//
// Returns bool which is true at a register.
func (p *parser) atStartOfRegister(name string) bool {
	if _, present := p.tables.Registers[name]; present {
		return true
	}
	_, prefix := p.tables.Prefixes[name]
	return prefix && p.peek() == '('
}

// atRegisterShift checks for a shift after a register.
//
// Returns bool which is true when a shift follows.
func (p *parser) atRegisterShift() bool {
	if p.rules.Shift == arch.ShiftNone {
		return false
	}
	if p.peek().IsShift() {
		return true
	}
	if p.peek() != '(' || len(p.input)-p.inputPosition <= registerShiftLookahead {
		return false
	}
	return p.at('(', token.Integer, ')') && p.inputToken(p.inputPosition+registerShiftLookahead).Kind.IsShift()
}

// atRegisterExtension checks for a register extension.
//
// Returns bool which is true when '.' or '[' follows on an architecture with extensions.
func (p *parser) atRegisterExtension() bool {
	if !p.rules.Extensions {
		return false
	}
	return p.peek() == '.' || p.peek() == '['
}

// lookupRegister resolves a plain register name without consuming tokens.
//
// Takes name (string) which is the register name.
// Takes at (int) which is the name's token index.
//
// Returns ast.RegisterReference which is the reference.
// Returns bool which is false when the name is not a register.
func (p *parser) lookupRegister(name string, at int) (ast.RegisterReference, bool) {
	register, present := p.tables.Registers[name]
	reference := ast.RegisterReference{Name: name, Start: at, End: at + 1, Number: -1, Register: register}
	return reference, present
}

// registerReference resolves a name or a prefix with a parenthesised number. When the
// architecture rejects a parsed number, the diagnostic uses zero to match the Go
// assembler.
//
// Takes name (string) which is the register name or prefix.
// Takes at (int) which is the name's token index.
//
// Returns ast.RegisterReference which is the reference.
// Returns bool which is false when the register is invalid.
func (p *parser) registerReference(name string, at int) (ast.RegisterReference, bool) {
	if reference, present := p.lookupRegister(name, at); present {
		return reference, true
	}
	reference := ast.RegisterReference{Name: name, Start: at, End: at + 1, Number: -1, Register: 0}
	if _, prefix := p.tables.Prefixes[name]; !prefix {
		p.errorf("expected register; found %s", name)
		return reference, false
	}
	p.get('(')
	numberToken := p.get(token.Integer)
	number, err := strconv.ParseInt(numberToken.Value(), 10, 16)
	closing := p.get(')')
	if closing.Kind == ')' {
		reference.End = p.input[p.inputPosition-1] + 1
	}
	if err != nil {
		p.errorf("parsing register list: %s", err)
		return reference, false
	}
	reference.Number = int(number)
	register, ok := p.tables.RegisterNumber(name, int(number))
	if !ok {
		p.errorf("illegal register %s(%d)", name, 0)
		return reference, false
	}
	reference.Register = register
	return reference, true
}

// register parses a register with an optional second register and scale.
//
// Takes name (string) which is the register name.
// Takes at (int) which is the name's token index.
// Takes prefix (rune) which is the operand prefix.
//
// Returns ast.RegisterReference which is the first register.
// Returns *ast.RegisterReference which is the second register, or nil.
// Returns int which is the scale, zero when none.
// Returns bool which reports whether all supplied registers resolved.
func (p *parser) register(name string, at int, prefix rune) (ast.RegisterReference, *ast.RegisterReference, int, bool) {
	first, ok := p.registerReference(name, at)
	if !ok {
		return first, nil, 0, false
	}
	if prefix != 0 && prefix != '*' {
		p.errorf("prefix %c not allowed for register: %c%s", prefix, prefix, name)
	}
	var second *ast.RegisterReference
	switch p.peek() {
	case ':', ',', '+':
		switch p.next().Kind {
		case ',':
			if !p.rules.PairComma {
				p.errorf("(register,register) not supported on this architecture")
				return first, nil, 0, true
			}
		case '+':
			if !p.rules.PairPlus {
				p.errorf("(register+register) not supported on this architecture")
				return first, nil, 0, true
			}
		default:
		}
		secondToken := p.next()
		reference, secondOK := p.registerReference(secondToken.Value(), p.lastIndex())
		if !secondOK {
			return first, p.arena.registerReference(reference), 0, false
		}
		second = p.arena.registerReference(reference)
	default:
	}
	scale := 0
	if p.peek() == '*' {
		p.next()
		scale = p.parseScale(p.next().Value())
	}
	return first, second, scale, true
}

// parseScale validates an index scale.
//
// Takes text (string) which is the scale as written.
//
// Returns int which is 1, 2, 4 or 8, or zero after an error.
func (p *parser) parseScale(text string) int {
	switch text {
	case "1", "2", "4", "8":
		return int(text[0] - '0')
	}
	p.errorf("bad scale: %s", text)
	return 0
}

// qualifySymbol adds the package prefix to a name starting with '.'.
//
// Takes name (string) which is the substituted symbol name.
//
// Returns string which is the qualified name.
func (p *parser) qualifySymbol(name string) string {
	if strings.HasPrefix(name, ".") {
		return p.packagePrefix + name
	}
	return name
}

// symbolReference parses a symbol with optional attributes, offset and pseudo-register.
//
// Takes target (*address) which receives the operand.
// Takes rawName (string) which is the symbol's substituted name as written.
// Takes name (string) which is the qualified name.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) symbolReference(target *address, rawName string, name string, prefix rune) {
	switch prefix {
	case 0:
		target.kind = kindMemory
	case '$':
		target.kind = kindAddress
	case '*':
		target.kind = kindIndirect
	}
	nameIndex := p.lastIndex()
	symbol := p.arena.symbols.next()
	*symbol = ast.Symbol{Name: rawName, Qualified: name, ABI: "", Start: nameIndex, End: nameIndex + 1, Static: false}
	isStatic, abi := p.symbolAttributes(name, true)
	symbol.Static = isStatic
	symbol.ABI = abi
	symbol.End = p.lastIndex() + 1
	if p.peek() == '+' || p.peek() == '-' {
		var value uint64
		target.offsetExpression, value = p.expression()
		target.offset = safeconv.Uint64ToInt64Reinterpret(value)
	}
	target.symbol = symbol
	target.symbolName = name
	if p.peek() == token.EOF {
		if prefix == 0 && p.isJump {
			target.kind = kindLabel
			return
		}
		p.errorf("illegal or missing addressing mode for symbol %s", name)
		return
	}
	p.get('(')
	register := p.get(token.Identifier).Value()
	p.get(')')
	p.setPseudoRegister(target, register, isStatic, prefix)
}

// setPseudoRegister records a pseudo-register reference such as (SB).
//
// Takes target (*address) which receives the reference.
// Takes register (string) which is the pseudo-register name.
// Takes isStatic (bool) which is true for a static symbol.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) setPseudoRegister(target *address, register string, isStatic bool, prefix rune) {
	if target.register != 0 {
		p.errorf("internal error: reg %s already set in pseudo", register)
	}
	switch register {
	case "FP":
		target.storageClass = storageParam
	case "PC":
		if prefix != 0 {
			p.errorf("illegal addressing mode for PC")
		}
		target.kind = kindBranch
	case "SB":
		target.storageClass = storageExtern
		if isStatic {
			target.storageClass = storageStatic
		}
	case "SP":
		target.storageClass = storageAuto
	default:
		p.errorf("expected pseudo-register; found %s", register)
	}
	target.pseudo = register
	if prefix == '$' {
		target.kind = kindAddress
	}
}

// symbolAttributes parses an optional <> or <ABI> clause.
//
// Takes name (string) which is the symbol, for messages.
// Takes issueError (bool) which reports malformed clauses when true.
//
// Returns bool which is true for a static symbol.
// Returns string which is the ABI selector, or "".
func (p *parser) symbolAttributes(name string, issueError bool) (bool, string) {
	if p.peek() != '<' {
		return false, ""
	}
	p.next()
	isStatic := false
	abi := ""
	switch p.peek() {
	case '>':
		isStatic = true
	case token.Identifier:
		selector := p.get(token.Identifier).Value()
		switch {
		case !p.allowABI:
			if issueError {
				p.errorf("ABI selector only permitted when compiling runtime, reference was to %q", name)
			}
		case selector != "ABI0" && selector != "ABIInternal":
			if issueError {
				p.errorf("malformed ABI selector %q in reference to %q", selector, name)
			}
		default:
			abi = selector
		}
	default:
	}
	p.get('>')
	return isStatic, abi
}
