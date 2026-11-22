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
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
	"piko.sh/safeconv"
)

// addressKind classifies operands. Zero means no kind has been assigned.
type addressKind uint8

const (
	// kindRegister identifies a single register.
	kindRegister addressKind = iota + 1

	// kindShift identifies a shifted register.
	kindShift

	// kindRegisterPair identifies a pair of registers.
	kindRegisterPair

	// kindMemory identifies a memory reference or bare offset.
	kindMemory

	// kindAddress identifies an address prefixed by $.
	kindAddress

	// kindIndirect identifies an indirect operand prefixed by *.
	kindIndirect

	// kindConstant identifies an immediate integer.
	kindConstant

	// kindFloat identifies a floating-point immediate.
	kindFloat

	// kindString identifies a string immediate.
	kindString

	// kindSpecial identifies an architecture-specific named operand.
	kindSpecial

	// kindList identifies a register list.
	kindList

	// kindBranch identifies a PC-relative branch target.
	kindBranch

	// kindLabel identifies a bare symbol used as a jump target.
	kindLabel
)

// storageClassKind classifies symbols by their addressing mode.
type storageClassKind uint8

const (
	// storageNone marks an operand without a storage class.
	storageNone storageClassKind = iota

	// storageExtern identifies an external symbol such as sym(SB).
	storageExtern

	// storageStatic identifies a file-local symbol such as sym<>(SB).
	storageStatic

	// storageParam identifies a parameter such as name(FP).
	storageParam

	// storageAuto identifies a local variable such as name(SP).
	storageAuto
)

// address holds one operand during validation and AST construction.
type address struct {
	// symbolName is the qualified symbol name.
	symbolName string

	// pseudo is the pseudo-register name.
	pseudo string

	// stringValue is a string constant's value.
	stringValue string

	// stringLiteral is a string constant's literal.
	stringLiteral string

	// special is a special operand's name.
	special string

	// extension is a register extension or arrangement name.
	extension string

	// baseArrangement is an SVE arrangement on the base.
	baseArrangement string

	// indexArrangement is an SVE arrangement on the index.
	indexArrangement string

	// indexModifier is an SVE UXTW or SXTW modifier.
	indexModifier string

	// predicateArrangement is the arrangement of an SVE predicate select.
	predicateArrangement string

	// count is a shift count expression.
	count ast.Expression

	// offsetExpression is the offset or constant expression.
	offsetExpression ast.Expression

	// floatExpression is a float constant expression.
	floatExpression ast.Expression

	// symbol is the symbol, if any.
	symbol *ast.Symbol

	// countRegister is a shift count register.
	countRegister *ast.RegisterReference

	// shiftBase is the register in parentheses after a shift.
	shiftBase *ast.RegisterReference

	// vectorLength wraps the operand in an SVE (VL*n) multiple.
	vectorLength *int64

	// list holds register list entries.
	list []ast.RegisterListItem

	// baseRegister is the register of a register, shift or extension, or the base of a
	// memory operand when hasBaseRegister is true.
	baseRegister ast.RegisterReference

	// indexRegister is the index register, or the second register of a pair, when
	// hasIndexRegister is true.
	indexRegister ast.RegisterReference

	// floatValue is a float constant's value.
	floatValue float64

	// offset stores the signed interpretation of the 64-bit offset or constant.
	offset int64

	// predicateIndex is the immediate of an SVE predicate select.
	predicateIndex int64

	// countValue is a shift count's value.
	countValue uint64

	// start is the index of the operand's first token.
	start int

	// innerStart is the index of the first token after an SVE (VL*n) prefix.
	innerStart int

	// end is the index just past the operand's last token.
	end int

	// extensionNumber is a shift amount or lane index.
	extensionNumber int

	// scale mirrors obj.Addr.Scale for an index.
	scale int

	// indexShift is the shift of an extended index.
	indexShift int

	// prefix is '$', '*' or zero.
	prefix rune

	// shiftOperator is the shift operator.
	shiftOperator token.Kind

	// pairSeparator is ',' or '+' for a pair.
	pairSeparator rune

	// register holds the register number, negative for a pseudo-register or zero when unset.
	register int16

	// index holds the index register number or zero when unset.
	index int16

	// kind selects the operand form.
	kind addressKind

	// storageClass identifies the symbol's storage class.
	storageClass storageClassKind

	// extensionShift is true when an extension had a << amount.
	extensionShift bool

	// extensionIndex is true when an extension had a [ ] index.
	extensionIndex bool

	// hasExtension is true when the register carries an extension.
	hasExtension bool

	// hasBaseRegister is true when baseRegister holds a parsed register.
	hasBaseRegister bool

	// hasIndexRegister is true when indexRegister holds a parsed register.
	hasIndexRegister bool

	// predicate is true for an SVE predicate select.
	predicate bool

	// scalable is true for an SVE extended addressing form.
	scalable bool

	// failed is true when parsing reported an error.
	failed bool
}

var (
	// zeroAddress is an empty address template used to clear reused address structs.
	zeroAddress address
)

// node converts the address to its AST operand.
//
// Takes p (*parser) which supplies the tokens.
//
// Returns ast.Operand which is the operand node.
func (target *address) node(p *parser) ast.Operand {
	if target.vectorLength == nil {
		return target.coreNode(p)
	}
	outer := target.tokenRange()
	inner := *target
	inner.start = target.innerStart
	return &ast.VectorLengthMultiple{Operand: inner.coreNode(p), Range: outer, Multiplier: *target.vectorLength}
}

// tokenRange returns the operand's token range.
//
// Returns ast.Range which covers the operand.
func (target *address) tokenRange() ast.Range {
	return ast.Range{Start: target.start, End: target.end}
}

// setBaseRegister records reference as the operand's base register.
//
// Takes reference (ast.RegisterReference) which is the parsed register.
func (target *address) setBaseRegister(reference ast.RegisterReference) {
	target.baseRegister = reference
	target.hasBaseRegister = true
}

// clearBaseRegister removes any recorded base register from the operand.
func (target *address) clearBaseRegister() {
	target.baseRegister = emptyRegisterReference()
	target.hasBaseRegister = false
}

// setIndexRegister records reference as the operand's index or pair register.
//
// Takes reference (ast.RegisterReference) which is the parsed register.
func (target *address) setIndexRegister(reference ast.RegisterReference) {
	target.indexRegister = reference
	target.hasIndexRegister = true
}

// baseRegisterOrEmpty returns the base register or an empty placeholder when unset.
//
// Returns ast.RegisterReference which is the register reference.
func (target *address) baseRegisterOrEmpty() ast.RegisterReference {
	if !target.hasBaseRegister {
		return emptyRegisterReference()
	}
	return target.baseRegister
}

// indexRegisterOrEmpty returns the index register or an empty placeholder when unset.
//
// Returns ast.RegisterReference which is the register reference.
func (target *address) indexRegisterOrEmpty() ast.RegisterReference {
	if !target.hasIndexRegister {
		return emptyRegisterReference()
	}
	return target.indexRegister
}

// coreNode converts the address, without any vector length wrapper, to its AST operand.
//
// Takes p (*parser) which supplies the tokens.
//
// Returns ast.Operand which is the operand node.
func (target *address) coreNode(p *parser) ast.Operand {
	operandRange := target.tokenRange()
	if target.failed {
		node := p.arena.badOperands.next()
		*node = ast.BadOperand{Range: operandRange}
		return node
	}
	switch target.kind {
	case kindRegister:
		return target.registerNode(p, operandRange)
	case kindShift:
		return &ast.ShiftedRegister{
			Count:         target.count,
			CountRegister: target.countRegister,
			Base:          target.shiftBase,
			Register:      target.baseRegisterOrEmpty(),
			Range:         operandRange,
			CountValue:    target.countValue,
			Operator:      target.shiftOperator,
		}
	case kindRegisterPair:
		return &ast.RegisterPair{First: target.baseRegisterOrEmpty(), Second: target.indexRegisterOrEmpty(), Range: operandRange, Separator: target.pairSeparator}
	case kindConstant:
		return target.immediateNode(p, operandRange, '$')
	case kindFloat:
		return &ast.FloatImmediate{Expression: target.floatExpression, Range: operandRange, Value: target.floatValue}
	case kindString:
		return &ast.StringImmediate{Literal: target.stringLiteral, Value: target.stringValue, Range: operandRange}
	case kindSpecial:
		return &ast.SpecialOperand{Name: target.special, Canonical: p.tables.SpecialOperands[target.special], Range: operandRange}
	case kindList:
		return &ast.RegisterList{Items: target.list, Range: operandRange}
	case kindLabel:
		node := p.arena.labelReferences.next()
		*node = ast.LabelReference{Name: target.symbolName, Offset: target.offsetExpression, Range: operandRange, OffsetValue: target.offset}
		return node
	case kindBranch:
		if target.symbol == nil && !target.hasBaseRegister {
			node := p.arena.branchOffsets.next()
			*node = ast.BranchOffset{Offset: target.offsetExpression, Range: operandRange, OffsetValue: target.offset}
			return node
		}
		return target.memoryNode(p, operandRange)
	case kindMemory, kindAddress, kindIndirect:
		if target.symbol == nil && !target.hasBaseRegister && !target.hasIndexRegister && target.pseudo == "" {
			return target.immediateNode(p, operandRange, target.prefix)
		}
		return target.memoryNode(p, operandRange)
	default:
		node := p.arena.badOperands.next()
		*node = ast.BadOperand{Range: operandRange}
		return node
	}
}

// immediateNode preserves all bits of the signed offset in an unsigned immediate.
//
// Takes p (*parser) which owns the node arena.
// Takes operandRange (ast.Range) which covers the operand.
// Takes prefix (rune) which is the written operand prefix.
//
// Returns ast.Operand which is the immediate node.
func (target *address) immediateNode(p *parser, operandRange ast.Range, prefix rune) ast.Operand {
	node := p.arena.immediates.next()
	*node = ast.Immediate{Expression: target.offsetExpression, Range: operandRange, Value: safeconv.Int64ToUint64Reinterpret(target.offset), Prefix: prefix}
	return node
}

// registerNode converts a register address to its AST operand.
//
// Takes p (*parser) which owns the node arena.
// Takes operandRange (ast.Range) which covers the operand.
//
// Returns ast.Operand which is the register node.
func (target *address) registerNode(p *parser, operandRange ast.Range) ast.Operand {
	if target.predicate {
		return &ast.PredicateSelect{
			Arrangement: target.predicateArrangement,
			Select:      target.indexRegisterOrEmpty(),
			Predicate:   target.baseRegisterOrEmpty(),
			Range:       operandRange,
			Index:       target.predicateIndex,
		}
	}
	if target.hasExtension {
		node := p.arena.extendedRegisters.next()
		*node = ast.ExtendedRegister{
			Extension: target.extension,
			Register:  target.baseRegisterOrEmpty(),
			Range:     operandRange,
			Shift:     shiftOf(target),
			Index:     indexOf(target),
			HasShift:  target.extensionShift,
			HasIndex:  target.extensionIndex,
		}
		return node
	}
	register := target.baseRegisterOrEmpty()
	register.Range = operandRange
	node := p.arena.registers.next()
	*node = ast.Register{RegisterReference: register, Prefix: target.prefix}
	return node
}

// memoryNode converts a memory address to its AST operand.
//
// Takes p (*parser) which owns the node arena.
// Takes operandRange (ast.Range) which covers the operand.
//
// Returns ast.Operand which is the memory node.
func (target *address) memoryNode(p *parser, operandRange ast.Range) ast.Operand {
	var base, index *ast.RegisterReference
	if target.hasBaseRegister {
		base = p.arena.registerReference(target.baseRegister)
	}
	if target.hasIndexRegister {
		index = p.arena.registerReference(target.indexRegister)
	}
	node := p.arena.memories.next()
	*node = ast.Memory{
		Symbol:           target.symbol,
		Offset:           target.offsetExpression,
		Base:             base,
		Index:            index,
		Pseudo:           target.pseudo,
		BaseArrangement:  target.baseArrangement,
		IndexExtension:   target.extension,
		IndexArrangement: target.indexArrangement,
		IndexModifier:    target.indexModifier,
		Range:            operandRange,
		OffsetValue:      target.offset,
		Scale:            target.scale,
		IndexShift:       target.indexShift,
		Prefix:           target.prefix,
		Scalable:         target.scalable,
	}
	return node
}

// newAddress reserves an empty address for tokens [start, end). The parser may reuse the
// address once the statement ends.
//
// Takes start (int) which is the index of the operand's first token.
// Takes end (int) which is the index just past its last token.
//
// Returns *address which is the empty address.
func (p *parser) newAddress(start, end int) *address {
	var reused *address
	if p.addressesUsed == len(p.addresses) {
		reused = new(address)
		p.addresses = append(p.addresses, reused)
	} else {
		reused = p.addresses[p.addressesUsed]
		*reused = zeroAddress
	}
	p.addressesUsed++
	reused.start = start
	reused.end = end
	return reused
}

// shiftOf returns the shift amount of an extension.
//
// Takes target (*address) which is the address.
//
// Returns int which is the amount, zero when none.
func shiftOf(target *address) int {
	if target.extensionShift {
		return target.extensionNumber
	}
	return 0
}

// indexOf returns the lane index of an extension.
//
// Takes target (*address) which is the address.
//
// Returns int which is the index, zero when none.
func indexOf(target *address) int {
	if target.extensionIndex {
		return target.extensionNumber
	}
	return 0
}

// emptyRegisterReference returns an empty placeholder register reference.
//
// Returns ast.RegisterReference which represents an unset register.
func emptyRegisterReference() ast.RegisterReference {
	return ast.RegisterReference{Name: "", Start: 0, End: 0, Number: -1, Register: 0}
}
