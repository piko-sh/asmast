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

const (
	// ArgumentSizeUnknown is the argument size of a TEXT without "-argsize", matching the Go
	// toolchain's abi.ArgsSizeUnknown.
	ArgumentSizeUnknown int64 = -0x80000000
)

// Label is a label definition such as "loop:". The Go assembler attaches it to the next
// instruction.
type Label struct {
	// Name is the label as written.
	Name string

	Range
}

// statementNode marks Label as an implementation of Statement.
func (*Label) statementNode() {}

// Instruction is a machine instruction or a generic one such as RET, JMP or CALL.
type Instruction struct {
	// Mnemonic is the instruction word as written.
	Mnemonic string

	// Canonical holds the assembler's name, such as JEQ for JZ, or an empty string for an
	// unknown mnemonic.
	Canonical string

	// Suffixes holds the .IDENT suffixes without dots, such as ["P"] or ["RN_SAE", "Z"].
	Suffixes []string

	// Operands holds the operands in source order.
	Operands []Operand

	Range

	// Jump is true when the Go assembler treats the instruction as a jump.
	Jump bool
}

// statementNode marks Instruction as an implementation of Statement.
func (*Instruction) statementNode() {}

// Text is a TEXT pseudo-instruction starting a function.
type Text struct {
	// Symbol names the function declared by TEXT.
	Symbol *Memory

	// Flags is the flags operand, nil when absent.
	Flags Operand

	// Frame is the frame and argument size operand.
	Frame *FrameSize

	// Operands holds the operands in source order.
	Operands []Operand

	Range

	// FlagsValue is the value of the flags operand, zero when absent.
	FlagsValue int64
}

// statementNode marks Text as an implementation of Statement.
func (*Text) statementNode() {}

// Data is a DATA pseudo-instruction initialising part of a symbol.
type Data struct {
	// Target is the symbol and offset with its size, such as masks<>+8(SB)/8.
	Target *DataAddress

	// Value is the stored constant or address.
	Value Operand

	// Operands holds the operands in source order.
	Operands []Operand

	Range
}

// statementNode marks Data as an implementation of Statement.
func (*Data) statementNode() {}

// Globl is a GLOBL pseudo-instruction declaring a data symbol.
type Globl struct {
	// Symbol is the declared symbol.
	Symbol *Memory

	// Flags is the flags operand, nil when absent.
	Flags Operand

	// Size is the size operand.
	Size Operand

	// Operands holds the operands in source order.
	Operands []Operand

	Range

	// FlagsValue is the value of the flags operand.
	FlagsValue int64

	// SizeValue is the symbol size in bytes.
	SizeValue int64
}

// statementNode marks Globl as an implementation of Statement.
func (*Globl) statementNode() {}

// Pcdata is a PCDATA pseudo-instruction.
type Pcdata struct {
	// Key is the table index operand.
	Key Operand

	// Value is the value operand.
	Value Operand

	// Operands holds the operands in source order.
	Operands []Operand

	Range
}

// statementNode marks Pcdata as an implementation of Statement.
func (*Pcdata) statementNode() {}

// Funcdata is a FUNCDATA pseudo-instruction.
type Funcdata struct {
	// Index is the table index operand.
	Index Operand

	// Symbol is the symbol operand.
	Symbol Operand

	// Operands holds the operands in source order.
	Operands []Operand

	Range
}

// statementNode marks Funcdata as an implementation of Statement.
func (*Funcdata) statementNode() {}

// Pcalign is a PCALIGN pseudo-instruction.
type Pcalign struct {
	// Alignment is the alignment operand.
	Alignment Operand

	// Operands holds the operands in source order.
	Operands []Operand

	Range
}

// statementNode marks Pcalign as an implementation of Statement.
func (*Pcalign) statementNode() {}

// BadStatement represents a statement that could not be parsed.
type BadStatement struct {
	// Mnemonic holds the leading identifier or an empty string if none was present.
	Mnemonic string

	// Operands holds whatever operands were parsed.
	Operands []Operand

	Range
}

// statementNode marks BadStatement as an implementation of Statement.
func (*BadStatement) statementNode() {}

// Word finds the mnemonic of an instruction or pseudo-instruction.
//
// Takes statement (Statement) which may be nil.
//
// Returns string which holds the mnemonic or "" when none is available.
func Word(statement Statement) string {
	if IsNil(statement) {
		return ""
	}
	switch typed := statement.(type) {
	case *Instruction:
		return typed.Mnemonic
	case *Text:
		return "TEXT"
	case *Data:
		return "DATA"
	case *Globl:
		return "GLOBL"
	case *Pcdata:
		return "PCDATA"
	case *Funcdata:
		return "FUNCDATA"
	case *Pcalign:
		return "PCALIGN"
	case *BadStatement:
		return typed.Mnemonic
	default:
		return ""
	}
}

// OperandsOf returns the statement's operand slice without copying it.
//
// Takes statement (Statement) which supplies the operands.
//
// Returns []Operand which lists operands in source order or is nil for a label or nil
// statement.
func OperandsOf(statement Statement) []Operand {
	if IsNil(statement) {
		return nil
	}
	switch typed := statement.(type) {
	case *Instruction:
		return typed.Operands
	case *Text:
		return typed.Operands
	case *Data:
		return typed.Operands
	case *Globl:
		return typed.Operands
	case *Pcdata:
		return typed.Operands
	case *Funcdata:
		return typed.Operands
	case *Pcalign:
		return typed.Operands
	case *BadStatement:
		return typed.Operands
	default:
		return nil
	}
}
