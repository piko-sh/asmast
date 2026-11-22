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

package ast

import (
	"piko.sh/asmast/token"
)

// RegisterReference names a register directly, as in R10, or by prefix, as in R(10).
type RegisterReference struct {
	// Name is the register name as written, or the prefix of a prefix form.
	Name string

	Range

	// Number is the number in parentheses of a prefix form, or -1.
	Number int

	// Register holds the Go toolchain's register number or zero for an unresolved name.
	Register int16
}

// IsPrefixForm reports whether the reference is written as PREFIX(n).
//
// Returns bool which is true for a prefix form.
func (r RegisterReference) IsPrefixForm() bool {
	return r.Number >= 0
}

// Register is a register operand such as AX, V1 or R(10).
type Register struct {
	RegisterReference

	// Prefix is '*' for an indirect register, otherwise zero.
	Prefix rune
}

// operandNode marks Register as an implementation of Operand.
func (*Register) operandNode() {}

// RegisterPair represents (R1, R2) on ARM and ARM64 or (R1+R2) on PPC64.
type RegisterPair struct {
	// First is the first register.
	First RegisterReference

	// Second is the second register.
	Second RegisterReference

	Range

	// Separator is ',' or '+'.
	Separator rune
}

// operandNode marks RegisterPair as an implementation of Operand.
func (*RegisterPair) operandNode() {}

// ShiftedRegister is an ARM or ARM64 shifted register such as R1<<3 or R2->R3, optionally
// followed by a base register as in R1<<2(R3).
type ShiftedRegister struct {
	// Count holds the shift expression or nil for a register count.
	Count Expression

	// CountRegister names the register that supplies the shift count, if any.
	CountRegister *RegisterReference

	// Base is the register in parentheses after the shift, if any.
	Base *RegisterReference

	// Register is the shifted register.
	Register RegisterReference

	Range

	// CountValue is the evaluated count.
	CountValue uint64

	// Operator is LeftShift, RightShift, ArithmeticShift or Rotate.
	Operator token.Kind
}

// operandNode marks ShiftedRegister as an implementation of Operand.
func (*ShiftedRegister) operandNode() {}

// ExtendedRegister is a register with an ARM64 or Loong64 extension, arrangement or lane,
// such as R1.UXTW<<2, V0.S4, V1.S[2] or Z3.D.
type ExtendedRegister struct {
	// Extension names the suffix after the dot or "LSL" for a bare <<.
	Extension string

	// Register names the register to extend.
	Register RegisterReference

	Range

	// Shift is the left shift amount after <<.
	Shift int

	// Index is the lane index in [ ].
	Index int

	// HasShift is true when a << amount was given.
	HasShift bool

	// HasIndex is true when a [ ] lane index was given.
	HasIndex bool
}

// operandNode marks ExtendedRegister as an implementation of Operand.
func (*ExtendedRegister) operandNode() {}

// Immediate represents an integer operand.
//
// A '$' prefix denotes an immediate. An unprefixed integer is an absolute address. A '*'
// prefix denotes an indirect constant that the assembler accepts but the linker rejects.
type Immediate struct {
	// Expression is the constant expression.
	Expression Expression

	Range

	// Value is the evaluated constant, computed with uint64 arithmetic as the Go assembler
	// does.
	Value uint64

	// Prefix is '$', '*' or zero.
	Prefix rune
}

// operandNode marks Immediate as an implementation of Operand.
func (*Immediate) operandNode() {}

// FloatImmediate is a floating-point immediate such as $(1.5) or $-2.0.
type FloatImmediate struct {
	// Expression is the float expression.
	Expression Expression

	Range

	// Value is the evaluated value.
	Value float64
}

// operandNode marks FloatImmediate as an implementation of Operand.
func (*FloatImmediate) operandNode() {}

// StringImmediate is a string immediate such as $"abc".
type StringImmediate struct {
	// Literal is the quoted literal as written.
	Literal string

	// Value is the unquoted string.
	Value string

	Range
}

// operandNode marks StringImmediate as an implementation of Operand.
func (*StringImmediate) operandNode() {}

// Symbol is a symbol reference inside a memory operand.
type Symbol struct {
	// Name is the symbol as written, after substitution of the middle dot (U+00B7) and the
	// division slash (U+2215).
	Name string

	// Qualified is the name with the package prefix added to a name starting with '.'.
	Qualified string

	// ABI is the ABI selector such as "ABIInternal", or "".
	ABI string

	Range

	// Static is true for a file-local symbol written name<>.
	Static bool
}

// Memory represents a memory operand or address of the form
// [$|*]sym<>+offset(SB)(base)(index*scale) with optional parts.
type Memory struct {
	// Symbol is the symbol, nil when there is none.
	Symbol *Symbol

	// Offset is the offset expression, nil when there is none.
	Offset Expression

	// Base is the base register, nil for a pseudo-register or no base.
	Base *RegisterReference

	// Index is the index register, nil when there is none.
	Index *RegisterReference

	// Pseudo names the pseudo-register "SB", "FP", "SP" or "PC", or is empty if absent.
	Pseudo string

	// BaseArrangement is an SVE arrangement on the base register, such as "D".
	BaseArrangement string

	// IndexExtension is an extension on the index register, such as "UXTW", or "LSL" for
	// (R1)(R2<<3).
	IndexExtension string

	// IndexArrangement is an SVE arrangement on the index register.
	IndexArrangement string

	// IndexModifier is an SVE UXTW or SXTW modifier.
	IndexModifier string

	Range

	// OffsetValue is the evaluated offset.
	OffsetValue int64

	// Scale is the index scale, zero when none was written.
	Scale int

	// IndexShift is the shift amount of an extended or shifted index.
	IndexShift int

	// Prefix is '$' for an address, '*' for an indirect operand, otherwise zero.
	Prefix rune

	// Scalable is true for the ARM64 SVE extended addressing forms, such as
	// (Z1.D.UXTW<<2)(R2) or (R6<<3)(R14), where Index holds the first register written and
	// Base the second.
	Scalable bool
}

// operandNode marks Memory as an implementation of Operand.
func (*Memory) operandNode() {}

// LabelReference is a bare name in a jump, naming a label or a function.
type LabelReference struct {
	// Offset is an offset expression, nil when there is none.
	Offset Expression

	// Name is the name as written.
	Name string

	Range

	// OffsetValue is the evaluated offset.
	OffsetValue int64
}

// operandNode marks LabelReference as an implementation of Operand.
func (*LabelReference) operandNode() {}

// BranchOffset is a PC-relative branch target such as 2(PC).
type BranchOffset struct {
	// Offset is the offset expression.
	Offset Expression

	Range

	// OffsetValue is the evaluated offset in instructions.
	OffsetValue int64
}

// operandNode marks BranchOffset as an implementation of Operand.
func (*BranchOffset) operandNode() {}

// RegisterListItem represents a single register or a range in a register list.
type RegisterListItem struct {
	// Arrangement is the ARM64 arrangement of Low, such as "S4".
	Arrangement string

	// HighArrangement is the arrangement of High in an SVE range.
	HighArrangement string

	// High is the last register of a range, nil for a single register.
	High *RegisterReference

	// Low is the first or only register.
	Low RegisterReference
}

// RegisterList is a register list such as [R0,R2-R4] or [V1.S4, V2.S4].
type RegisterList struct {
	// Items holds the entries.
	Items []RegisterListItem

	Range
}

// operandNode marks RegisterList as an implementation of Operand.
func (*RegisterList) operandNode() {}

// SpecialOperand is an architecture-specific name such as ARM64's PLDL1KEEP or RISC-V's
// E32.
type SpecialOperand struct {
	// Name is the name as written.
	Name string

	// Canonical is the name the Go toolchain prints.
	Canonical string

	Range
}

// operandNode marks SpecialOperand as an implementation of Operand.
func (*SpecialOperand) operandNode() {}

// PredicateSelect is the ARM64 SVE predicate select operand [Pn, $imm](Pm.T).
type PredicateSelect struct {
	// Arrangement is the predicate arrangement.
	Arrangement string

	// Select is the selecting register.
	Select RegisterReference

	// Predicate is the predicate register.
	Predicate RegisterReference

	Range

	// Index is the immediate index.
	Index int64
}

// operandNode marks PredicateSelect as an implementation of Operand.
func (*PredicateSelect) operandNode() {}

// VectorLengthMultiple is the ARM64 SVE (VL*n) prefix applied to an operand.
type VectorLengthMultiple struct {
	// Operand is the operand the multiple applies to.
	Operand Operand

	Range

	// Multiplier is the signed multiple of the vector length.
	Multiplier int64
}

// operandNode marks VectorLengthMultiple as an implementation of Operand.
func (*VectorLengthMultiple) operandNode() {}

// FrameSize is the $frame-args operand of TEXT.
type FrameSize struct {
	Range

	// Frame is the frame size, which may be negative.
	Frame int64

	// Arguments is the argument size, or ArgumentSizeUnknown when absent.
	Arguments int64
}

// HasArguments reports whether an argument size was given.
//
// Returns bool which is true when Arguments is known.
func (f *FrameSize) HasArguments() bool {
	return f.Arguments != ArgumentSizeUnknown
}

// operandNode marks FrameSize as an implementation of Operand.
func (*FrameSize) operandNode() {}

// DataAddress pairs the symbol address and size in the first DATA operand.
type DataAddress struct {
	// Memory is the symbol and offset.
	Memory *Memory

	Range

	// Size is the size in bytes after the slash.
	Size int
}

// operandNode marks DataAddress as an implementation of Operand.
func (*DataAddress) operandNode() {}

// BadOperand is an operand that could not be parsed.
type BadOperand struct {
	Range
}

// operandNode marks BadOperand as an implementation of Operand.
func (*BadOperand) operandNode() {}

// IntegerLiteral is an integer literal.
type IntegerLiteral struct {
	// Text is the literal as written.
	Text string

	Range

	// Value is the parsed value.
	Value uint64
}

// expressionNode marks IntegerLiteral as an implementation of Expression.
func (*IntegerLiteral) expressionNode() {}

// CharLiteral is a character literal such as 'a'.
type CharLiteral struct {
	// Text is the literal as written.
	Text string

	Range

	// Value is the character's code point.
	Value uint64
}

// expressionNode marks CharLiteral as an implementation of Expression.
func (*CharLiteral) expressionNode() {}

// FloatLiteral is a floating-point literal.
type FloatLiteral struct {
	// Text is the literal as written.
	Text string

	Range

	// Value is the parsed value.
	Value float64
}

// expressionNode marks FloatLiteral as an implementation of Expression.
func (*FloatLiteral) expressionNode() {}

// UnaryExpression is +x, -x or ^x (written ~x).
type UnaryExpression struct {
	// Operand is the operand.
	Operand Expression

	Range

	// Operator is '+', '-' or '~'.
	Operator token.Kind
}

// expressionNode marks UnaryExpression as an implementation of Expression.
func (*UnaryExpression) expressionNode() {}

// BinaryExpression is x op y.
type BinaryExpression struct {
	// Left is the left operand.
	Left Expression

	// Right is the right operand.
	Right Expression

	Range

	// Operator is one of + - | ^ * / % & << >>.
	Operator token.Kind
}

// expressionNode marks BinaryExpression as an implementation of Expression.
func (*BinaryExpression) expressionNode() {}

// ParenExpression is (x).
type ParenExpression struct {
	// Inner is the parenthesised expression.
	Inner Expression

	Range
}

// expressionNode marks ParenExpression as an implementation of Expression.
func (*ParenExpression) expressionNode() {}

// BadExpression is an expression that could not be parsed.
type BadExpression struct {
	Range
}

// expressionNode marks BadExpression as an implementation of Expression.
func (*BadExpression) expressionNode() {}
