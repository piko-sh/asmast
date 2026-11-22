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

	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
)

const (
	// highBit is the position of the sign bit of a 64-bit value.
	highBit = 63

	// shiftCountLimitARM is the exclusive limit of an ARM shift count.
	shiftCountLimitARM = 32

	// shiftCountLimitARM64 is the exclusive limit of an ARM64 shift count.
	shiftCountLimitARM64 = 64

	// registerPC is the Go assembler's pseudo-register number for PC.
	registerPC = -4

	// vectorRegisterMask wraps ARM64 V and Z register numbers in a list.
	vectorRegisterMask = 31

	// predicateRegisterMask wraps ARM64 P register numbers in a list.
	predicateRegisterMask = 15

	// armListRegisters is the number of registers an ARM register list can name.
	armListRegisters = 16

	// armRegisterG is the number of g, R10, in an ARM register list.
	armRegisterG = 10
)

// listState carries a register list's running checks.
type listState struct {
	// arrangement is the ARM64 arrangement of the first register.
	arrangement int64

	// firstRegister is the first ARM64 register number, or -1.
	firstRegister int

	// nextRegister is the expected next ARM64 register number.
	nextRegister int

	// count counts ARM64 registers.
	count int

	// scale is an SVE range size minus one.
	scale int

	// bits is the ARM register mask.
	bits uint16
}

// registerShift parses an ARM or ARM64 shifted register.
//
// Takes target (*address) which receives the shift.
// Takes name (string) which is the shifted register's name.
// Takes at (int) which is the name's token index.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) registerShift(target *address, name string, at int, prefix rune) {
	if prefix != 0 {
		p.errorf("prefix %c not allowed for shifted register: $%s", prefix, name)
	}
	register, ok := p.registerReference(name, at)
	if !ok {
		return
	}
	target.setBaseRegister(register)
	target.shiftOperator = p.next().Kind
	p.shiftCount(target, p.next())
	if p.rules.Hooks.Shift != nil {
		if err := p.rules.Hooks.Shift(register.Register); err != nil {
			p.errorf(plainFormat, err)
		}
	}
}

// shiftCount parses an integer count or, on ARM, a register. Counts of 32 or more on ARM
// and 64 or more on ARM64 trigger a diagnostic unless the high bit of the uint64 count is
// set.
//
// Takes target (*address) which receives the count.
// Takes countToken (token.Token) which is the count's first token.
func (p *parser) shiftCount(target *address, countToken token.Token) {
	text := countToken.Value()
	switch countToken.Kind {
	case token.Identifier:
		if p.rules.Shift == arch.ShiftARM64 {
			p.errorf("rhs of shift must be integer: %s", text)
			return
		}
		countRegister, countOK := p.registerReference(text, p.lastIndex())
		if !countOK {
			p.errorf("rhs of shift must be register or integer: %s", text)
		}
		target.countRegister = p.arena.registerReference(countRegister)
	case token.Integer, '(':
		p.back()
		expression, value := p.expression()
		target.count = expression
		target.countValue = value
		limit := uint64(shiftCountLimitARM)
		if p.rules.Shift == arch.ShiftARM64 {
			limit = shiftCountLimitARM64
		}
		if !highBitSet(value) && value >= limit {
			p.errorf("register shift count too large: %s", text)
		}
	default:
		p.errorf("unexpected %s in register shift", countToken.String())
	}
}

// registerExtension parses a register with an extension, arrangement or lane.
//
// Takes target (*address) which receives the extension.
// Takes name (string) which is the register's name.
// Takes at (int) which is the name's token index.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) registerExtension(target *address, name string, at int, prefix rune) {
	if prefix != 0 {
		p.errorf("prefix %c not allowed for shifted register: $%s", prefix, name)
	}
	register, ok := p.registerReference(name, at)
	if !ok {
		p.errorf("unexpected %s in register extension", name)
		return
	}
	extension := ""
	switch p.peek() {
	case token.LeftShift:
		extension = "LSL"
	case '.':
		p.get('.')
		extension = p.next().Value()
	default:
	}
	number, isIndex := p.extensionNumber(target)
	isAmount := !isIndex
	memory := target.kind == kindMemory
	if memory {
		target.setIndexRegister(register)
		target.index = register.Register
		target.indexShift = number
	} else {
		target.setBaseRegister(register)
		target.register = register.Register
		target.hasExtension = true
		target.extensionNumber = number
	}
	target.extension = extension
	if p.rules.Hooks.Extension == nil {
		p.errorf("register extension not supported on this architecture")
		return
	}
	operand := arch.Operand{Name: name, Register: register.Register, Memory: memory}
	if err := p.rules.Hooks.Extension(operand, extension, number, isAmount, isIndex); err != nil {
		p.errorf(plainFormat, err)
	}
}

// extensionNumber parses the <<amount or [index] after a register extension.
//
// Takes target (*address) which records which was written.
//
// Returns int which is the amount or index, zero when neither was written.
// Returns bool which is true for an index.
func (p *parser) extensionNumber(target *address) (number int, isIndex bool) {
	switch p.peek() {
	case token.LeftShift:
		p.get(token.LeftShift)
		amount, err := strconv.ParseInt(p.get(token.Integer).Value(), 10, 16)
		if err != nil {
			p.errorf("parsing left shift amount: %s", err)
		}
		target.extensionShift = true
		return int(int16(amount)), false
	case '[':
		p.get('[')
		index, err := strconv.ParseInt(p.get(token.Integer).Value(), 10, 16)
		p.get(']')
		if err != nil {
			p.errorf("parsing element index: %s", err)
		}
		target.extensionIndex = true
		return int(int16(index)), true
	default:
		return 0, false
	}
}

// registerIndirect parses a memory operand with a base or index register.
//
// Takes target (*address) which receives the indirection.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) registerIndirect(target *address, prefix rune) {
	p.get('(')
	nameToken := p.next()
	name := nameToken.Value()
	first, second, scale, ok := p.register(name, p.lastIndex(), 0)
	if !ok {
		p.errorf("indirect through non-register %s", nameToken.String())
	}
	if p.rules.SVE && (p.peek() == '.' || p.peek() == token.LeftShift) {
		p.sveIndirect(target, first)
		return
	}
	p.get(')')
	target.kind = kindMemory
	if first.Register < 0 {
		p.pseudoIndirect(target, name, second, prefix)
		return
	}
	target.setBaseRegister(first)
	target.register = first.Register
	if second != nil {
		if p.registerPairIndirect(target, second, prefix, scale) {
			return
		}
		p.errorf("indirect through register pair")
	}
	if prefix == '$' {
		target.kind = kindAddress
	}
	if first.Register == registerPC && prefix != 0 {
		p.errorf("illegal addressing mode for PC")
	}
	p.indexForms(target, scale, prefix)
}

// pseudoIndirect handles (SB), (FP), (SP) or (PC) after a symbol.
//
// Takes target (*address) which receives the reference.
// Takes name (string) which is the pseudo-register.
// Takes second (*ast.RegisterReference) which is a second register, if any.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) pseudoIndirect(target *address, name string, second *ast.RegisterReference, prefix rune) {
	if second != nil {
		p.errorf("cannot use pseudo-register in pair")
		return
	}
	if name != "PC" && target.storageClass == storageNone {
		p.errorf("cannot reference %s without a symbol", name)
	}
	p.setPseudoRegister(target, name, false, prefix)
}

// registerPairIndirect handles (R1, R2) on ARM and ARM64 and (R1+R2) on PPC64.
//
// Takes target (*address) which receives the pair.
// Takes second (*ast.RegisterReference) which is the second register.
// Takes prefix (rune) which is the operand prefix.
// Takes scale (int) which is the scale after the pair.
//
// Returns bool which is true when the pair form applied.
func (p *parser) registerPairIndirect(target *address, second *ast.RegisterReference, prefix rune, scale int) bool {
	if p.rules.PairComma {
		if prefix != 0 || scale != 0 {
			p.errorf("illegal address mode for register pair")
			return true
		}
		target.kind = kindRegisterPair
		target.setIndexRegister(*second)
		target.pairSeparator = ','
		target.offset = int64(second.Register)
		return true
	}
	if p.rules.PairPlus {
		if prefix != 0 || scale != 0 {
			p.errorf("illegal address mode for register+register")
			return true
		}
		target.kind = kindMemory
		target.scale = 0
		target.setIndexRegister(*second)
		target.index = second.Register
		return true
	}
	return false
}

// indexForms parses a scaled, shifted or extended index with or without a base register.
//
// Takes target (*address) which receives the index.
// Takes scale (int) which is the scale written on the base.
// Takes prefix (rune) which is the operand prefix.
func (p *parser) indexForms(target *address, scale int, prefix rune) {
	if scale == 0 && p.peek() == '(' {
		p.next()
		indexToken := p.next()
		indexName := indexToken.Value()
		indexAt := p.lastIndex()
		if p.atRegisterExtension() || p.atRegisterShift() {
			p.registerExtension(target, indexName, indexAt, prefix)
		} else {
			p.plainIndex(target, indexToken, indexAt)
		}
		p.get(')')
		return
	}
	if scale != 0 {
		if !p.rules.ScaleOnly {
			p.errorf("%s doesn't support scaled register format", p.rules.Name)
		}
		target.setIndexRegister(target.baseRegister)
		target.index = target.register
		target.clearBaseRegister()
		target.register = 0
		target.scale = scale
	}
}

// plainIndex parses the index register of (R)(R*scale).
//
// Takes target (*address) which receives the index.
// Takes indexToken (token.Token) which is the index register's name.
// Takes indexAt (int) which is its token index.
func (p *parser) plainIndex(target *address, indexToken token.Token, indexAt int) {
	index, second, indexScale, ok := p.register(indexToken.Value(), indexAt, 0)
	if !ok {
		p.errorf("indirect through non-register %s", indexToken.String())
	}
	if second != nil {
		p.errorf("unimplemented two-register form")
	}
	target.setIndexRegister(index)
	target.index = index.Register
	if indexScale != 0 && indexScale != 1 && !p.rules.ScaledIndex {
		p.errorf("%s doesn't support scaled register format", p.rules.Name)
	} else {
		target.scale = indexScale
	}
}

// sveIndirect parses ARM64 SVE addressing. The shift amount retains the result of
// ParseInt even on error, so overflow clamps to the int16 range.
//
// Takes target (*address) which receives the operand.
// Takes first (ast.RegisterReference) which is the first register.
func (p *parser) sveIndirect(target *address, first ast.RegisterReference) {
	extension, modifier := p.sveQualifiers()
	amount := 0
	if p.peek() == token.LeftShift {
		p.get(token.LeftShift)
		value, _ := strconv.ParseInt(p.get(token.Integer).Value(), 10, 16)
		amount = int(value)
	}
	p.get(')')
	target.kind = kindMemory
	if extension != "" {
		p.checkSVEArrangement(first.Register, extension)
	}
	if p.peek() != '(' {
		target.setBaseRegister(first)
		target.register = first.Register
		target.baseArrangement = extension
		target.indexModifier = modifier
		target.indexShift = amount
		return
	}
	target.scalable = true
	p.get('(')
	baseToken := p.next()
	base, ok := p.registerReference(baseToken.Value(), p.lastIndex())
	if !ok {
		p.errorf("expected register")
	}
	baseExtension := ""
	if p.peek() == '.' {
		p.get('.')
		baseExtension = p.next().Value()
	}
	p.get(')')
	if baseExtension != "" {
		p.checkSVEArrangement(base.Register, baseExtension)
	}
	target.setBaseRegister(base)
	target.register = base.Register
	target.baseArrangement = baseExtension
	target.setIndexRegister(first)
	target.index = first.Register
	target.indexArrangement = extension
	target.indexModifier = modifier
	target.indexShift = amount
	target.offset = 0
	target.offsetExpression = nil
}

// sveQualifiers parses the .T and .UXTW or .SXTW qualifiers after an SVE memory register.
//
// Returns string which is the arrangement, possibly empty.
// Returns string which is the modifier, possibly empty.
func (p *parser) sveQualifiers() (extension, modifier string) {
	if p.peek() != '.' {
		return "", ""
	}
	p.get('.')
	text := p.next().Value()
	if text == "UXTW" || text == "SXTW" {
		return "", text
	}
	if p.peek() == '.' {
		p.get('.')
		modifier = p.next().Value()
		if modifier != "UXTW" && modifier != "SXTW" {
			p.errorf("unknown modifier %s", modifier)
		}
	}
	return text, modifier
}

// checkSVEArrangement validates an arrangement on an SVE memory register.
//
// Takes register (int16) which is the register number.
// Takes extension (string) which is the arrangement.
func (p *parser) checkSVEArrangement(register int16, extension string) {
	scalable, err := p.tables.Within(register, "REG_Z0", "REG_Z31")
	if err != nil {
		p.errorf("%v", err)
		return
	}
	if !scalable {
		p.errorf("arrangement not allowed for this register")
		return
	}
	switch extension {
	case "B", "H", "S", "D", "Q":
	default:
		p.errorf("unknown arrangement %s", extension)
	}
}

// registerList parses a register list after its opening '['.
//
// Takes target (*address) which receives the list.
func (p *parser) registerList(target *address) {
	target.kind = kindList
	switch p.rules.List {
	case arch.ListX86:
		p.registerListX86(target)
	case arch.ListARM, arch.ListARM64:
		p.registerListARM(target)
	default:
		p.errorf("unexpected register list")
	}
}

// registerListARM parses an ARM or ARM64 register list.
//
// Takes target (*address) which receives the list.
func (p *parser) registerListARM(target *address) {
	state := listState{firstRegister: -1, nextRegister: -1, count: 0, scale: 0, arrangement: 0, bits: 0}
	for {
		current := p.next()
		switch current.Kind {
		case ']':
			p.finishListARM(&state)
			return
		case token.EOF:
			p.errorf("missing ']' in register list")
			return
		default:
		}
		if p.rules.List == arch.ListARM64 {
			p.listItemARM64(target, &state, current)
		} else {
			p.listItemARM(target, &state, current)
		}
		if p.peek() != ']' {
			p.get(',')
		}
	}
}

// finishListARM validates the completed list.
//
// Takes state (*listState) which carries the checks.
func (p *parser) finishListARM(state *listState) {
	if p.rules.List != arch.ListARM64 || p.rules.Hooks.ListCount == nil {
		return
	}
	if err := p.rules.Hooks.ListCount(state.count, state.scale); err != nil {
		p.errorf(plainFormat, err)
	}
}

// listItemARM64 parses one entry of an ARM64 register list.
//
// Takes target (*address) which receives the entry.
// Takes state (*listState) which carries the checks.
// Takes current (token.Token) which is the register name.
func (p *parser) listItemARM64(target *address, state *listState, current token.Token) {
	name := current.Value()
	register, ok := p.registerReference(name, p.lastIndex())
	if !ok {
		p.errorf("invalid register: %s", name)
	}
	base, mask := p.listBase(name)
	number := int(register.Register - base)
	p.get('.')
	extension := p.next().Value()
	arrangement := p.listArrangement(register.Register-base, name, extension)
	switch {
	case state.firstRegister == -1:
		state.firstRegister = number
		state.nextRegister = number
		state.arrangement = arrangement
	case arrangement != state.arrangement:
		p.errorf("inconsistent arrangement in ARM64 register list")
	case state.nextRegister != number:
		p.errorf("incontiguous register in ARM64 register list: %s", name)
	}
	item := ast.RegisterListItem{Arrangement: extension, HighArrangement: "", High: nil, Low: register}
	if p.peek() == '-' && name != "" && name[0] == 'Z' {
		p.next()
		highName := p.next().Value()
		if highName == "" || highName[0] != 'Z' {
			p.errorf("invalid register in register range: %s", highName)
		}
		high, highOK := p.registerReference(highName, p.lastIndex())
		if !highOK {
			p.errorf("invalid register: %s", highName)
		}
		p.get('.')
		highExtension := p.next().Value()
		if p.listArrangement(high.Register-base, highName, highExtension) != state.arrangement {
			p.errorf("inconsistent arrangement in ARM64 register list range")
		}
		state.scale = int(high.Register - register.Register)
		item.High = p.arena.registerReference(high)
		item.HighArrangement = highExtension
	} else {
		state.count++
		state.nextRegister = (state.nextRegister + 1) & mask
	}
	target.list = append(target.list, item)
}

// listBase returns the base register number and wrap mask for an ARM64 list register.
//
// Takes name (string) which is the register name.
//
// Returns int16 which is the base register number.
// Returns int which is the mask for the register count.
func (p *parser) listBase(name string) (int16, int) {
	if name == "" {
		p.errorf("invalid register in register list: %s", name)
		return 0, vectorRegisterMask
	}
	switch name[0] {
	case 'V':
		return p.tables.Registers["V0"], vectorRegisterMask
	case 'Z':
		return p.tables.Registers["Z0"], vectorRegisterMask
	case 'P':
		return p.tables.Registers["P0"], predicateRegisterMask
	default:
	}
	p.errorf("invalid register in register list: %s", name)
	return 0, vectorRegisterMask
}

// listArrangement validates an ARM64 list arrangement through the architecture hook.
//
// Takes register (int16) which is the register's offset from its base.
// Takes name (string) which is the register name.
// Takes extension (string) which is the arrangement.
//
// Returns int64 which is the encoded arrangement.
func (p *parser) listArrangement(register int16, name, extension string) int64 {
	if p.rules.Hooks.ListArrangement == nil {
		return 0
	}
	arrangement, err := p.rules.Hooks.ListArrangement(register, name, extension)
	if err != nil {
		p.errorf(plainFormat, err)
	}
	return arrangement
}

// listItemARM parses one entry of an ARM register list.
//
// Takes target (*address) which receives the entry.
// Takes state (*listState) which carries the checks.
// Takes current (token.Token) which is the register name.
func (p *parser) listItemARM(target *address, state *listState, current token.Token) {
	low, lowReference := p.registerNumber(current.Value())
	item := ast.RegisterListItem{Arrangement: "", HighArrangement: "", High: nil, Low: lowReference}
	high := low
	if p.peek() == '-' {
		p.next()
		highToken := p.next()
		var highReference ast.RegisterReference
		high, highReference = p.registerNumber(highToken.Value())
		item.High = p.arena.registerReference(highReference)
	}
	if high < low {
		low, high = high, low
	}
	for count := 0; low <= high && count < armListRegisters; count++ {
		if state.bits&(1<<low) != 0 {
			p.errorf("register R%d already in list", low)
		}
		state.bits |= 1 << low
		low++
	}
	target.list = append(target.list, item)
}

// registerNumber resolves an ARM list register.
//
// Takes name (string) which is the register name.
//
// Returns uint16 which is the register number.
// Returns ast.RegisterReference which is the resolved register.
func (p *parser) registerNumber(name string) (uint16, ast.RegisterReference) {
	at := p.lastIndex()
	reference := ast.RegisterReference{Name: name, Start: at, End: at + 1, Number: -1, Register: p.tables.Registers[name]}
	if p.rules.RegisterGInLists && name == "g" {
		return armRegisterG, reference
	}
	if name == "" || name[0] != 'R' {
		p.errorf("expected g or R0 through R15; found %s", name)
		return 0, reference
	}
	register, ok := p.registerReference(name, at)
	if !ok {
		return 0, register
	}
	number := register.Register - p.tables.Registers["R0"]
	if number < 0 {
		p.errorf("expected g or R0 through R15; found %s", name)
		return 0, register
	}
	return uint16(number), register
}

// registerListX86 parses an x86 register range such as [Z0-Z3].
//
// Takes target (*address) which receives the list.
func (p *parser) registerListX86(target *address) {
	lowToken := p.next()
	lowName := lowToken.Value()
	lowAt := p.lastIndex()
	low, ok := p.tables.Registers[lowName]
	if !ok {
		if lowName == "EOF" {
			p.errorf("register list: expected ']', found EOF")
		} else {
			p.errorf("register list: bad low register in `[%s`", lowName)
		}
		return
	}
	if kind := p.next().Kind; kind != '-' {
		p.errorf("register list: expected '-' after `[%s`, found %s", lowName, kind.GoString())
		return
	}
	highName := p.next().Value()
	highAt := p.lastIndex()
	high, ok := p.tables.Registers[highName]
	if !ok {
		p.errorf("register list: bad high register in `[%s-%s`", lowName, highName)
		return
	}
	if kind := p.next().Kind; kind != ']' {
		p.errorf("register list: expected ']' after `[%s-%s`, found %s", lowName, highName, kind.GoString())
	}
	lowReference := ast.RegisterReference{Name: lowName, Start: lowAt, End: lowAt + 1, Number: -1, Register: low}
	highReference := ast.RegisterReference{Name: highName, Start: highAt, End: highAt + 1, Number: -1, Register: high}
	target.list = append(target.list, ast.RegisterListItem{Arrangement: "", HighArrangement: "", High: p.arena.registerReference(highReference), Low: lowReference})
	target.register = low
}
