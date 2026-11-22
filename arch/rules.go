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

package arch

import (
	"slices"
)

// ShiftRule says whether and how registers take ARM-style shifts such as R1<<3.
type ShiftRule uint8

const (
	// ShiftNone means registers take no shifts.
	ShiftNone ShiftRule = iota

	// ShiftARM allows a register or an integer below 32 as the count.
	ShiftARM

	// ShiftARM64 allows only an integer below 64 as the count.
	ShiftARM64
)

// ListRule says which register list syntax the architecture accepts inside [ ].
type ListRule uint8

const (
	// ListNone means the architecture has no register lists.
	ListNone ListRule = iota

	// ListX86 accepts only a simple range such as [Z0-Z3].
	ListX86

	// ListARM accepts R0 to R15 and g, singly or in ranges such as [R0,R2-R4].
	ListARM

	// ListARM64 accepts contiguous V, Z or P registers with one arrangement, and SVE Z
	// ranges.
	ListARM64
)

// Operand describes a register operand for the validation hooks.
type Operand struct {
	// Name is the register name as written, or the prefix of a form such as R(10).
	Name string

	// Register is the register number.
	Register int16

	// Memory is true when the register is the index of a memory operand.
	Memory bool
}

// Hooks holds the validation functions an architecture supplies. Each returns the Go
// toolchain's error text for an invalid operand, or nil.
type Hooks struct {
	// Suffix validates an instruction suffix such as ".P" or ".RN_SAE.Z", including its
	// leading dots. A nil hook rejects every suffix.
	Suffix func(word string, instruction Instruction, suffix string) error

	// Shift validates the base register of a shifted register. A nil hook accepts any base.
	Shift func(register int16) error

	// Extension checks a register extension, arrangement or lane.
	//
	// The number gives the shift amount or lane index. A nil hook disables extensions.
	Extension func(operand Operand, extension string, number int, isAmount, isIndex bool) error

	// ListArrangement validates one register of an ARM64 register list and returns an
	// encoded arrangement that must agree across the list.
	ListArrangement func(register int16, name, arrangement string) (int64, error)

	// ListCount validates the length of an ARM64 register list.
	ListCount func(count int, scale int) error
}

// JumpRule identifies the target operand of a jump instruction.
type JumpRule struct {
	// FirstOperandTwoArgs lists canonical two-operand jump mnemonics whose target is operand
	// 0 instead of operand 1 (ADR and ADRP on arm64).
	FirstOperandTwoArgs []string

	// ThreeOperands is true when three-operand jumps name their target in operand 2.
	ThreeOperands bool

	// ThreeOperandsConstantFirst is true when three-operand jumps name their target in
	// operand 2 only when operand 0 is a constant (TBZ/TBNZ on arm64).
	ThreeOperandsConstantFirst bool

	// FourOperands is true when four-operand jumps name their target in operand 3 (ppc64 and
	// s390x).
	FourOperands bool
}

// Rules defines the syntax and operand checks for an architecture.
type Rules struct {
	// Hooks holds the validation functions.
	Hooks Hooks

	// Tables points to shared read-only data. Use Tables.Clone before changing maps or
	// slices.
	Tables *Tables

	// Name is the architecture name used in messages, such as "arm64".
	Name string

	// Jump describes multi-operand jump target selection.
	Jump JumpRule

	// Shift says whether registers take shifts.
	Shift ShiftRule

	// List says which register list syntax is accepted.
	List ListRule

	// Suffixes is true when an instruction word may be followed by .IDENT suffixes.
	Suffixes bool

	// Extensions is true when a register may be followed by '.' or '[' to start an
	// extension, arrangement or lane, as on ARM64 and Loong64.
	Extensions bool

	// PairComma is true when (R1, R2) and R1, R2 register pairs are allowed, as on ARM.
	PairComma bool

	// PairPlus is true when (R1+R2) register pairs are allowed, as on PPC64.
	PairPlus bool

	// ScaledIndex is true when an index register may be scaled by 2, 4 or 8.
	ScaledIndex bool

	// ScaleOnly is false when the (R*scale) form without a base is rejected, as on ARM64.
	ScaleOnly bool

	// SVE is true when the ARM64 SVE operand forms are recognised.
	SVE bool

	// SpecialOperands is true when identifiers are looked up as special operands before
	// being taken as symbols.
	SpecialOperands bool

	// RegisterGInLists is true when "g" may appear in an ARM register list.
	RegisterGInLists bool
}

// Info describes an architecture and its source toolchain.
type Info struct {
	// GOARCH is the architecture name.
	GOARCH string

	// GoVersion is the toolchain version the tables came from.
	GoVersion string

	// PointerSize is the pointer size in bytes.
	PointerSize int

	// Family is the architecture family.
	Family Family

	// BigEndian is true for big-endian architectures.
	BigEndian bool
}

// Architecture stores the parsing rules for one assembly dialect.
type Architecture struct {
	// rules holds the parsing rules.
	rules *Rules
}

// New copies the rules and jump mnemonic list but shares the read-only tables.
//
// Takes rules (*Rules) which supplies the parsing rules, or nil for empty rules.
//
// Returns *Architecture which stores the copied rules.
func New(rules *Rules) *Architecture {
	if rules == nil {
		return &Architecture{rules: &Rules{
			Hooks:            Hooks{Suffix: nil, Shift: nil, Extension: nil, ListArrangement: nil, ListCount: nil},
			Tables:           nil,
			Name:             "",
			Jump:             JumpRule{FirstOperandTwoArgs: nil, ThreeOperands: false, ThreeOperandsConstantFirst: false, FourOperands: false},
			Shift:            ShiftNone,
			List:             ListNone,
			Suffixes:         false,
			Extensions:       false,
			PairComma:        false,
			PairPlus:         false,
			ScaledIndex:      false,
			ScaleOnly:        false,
			SVE:              false,
			SpecialOperands:  false,
			RegisterGInLists: false,
		}}
	}
	copied := *rules
	copied.Jump.FirstOperandTwoArgs = slices.Clone(rules.Jump.FirstOperandTwoArgs)
	return &Architecture{rules: &copied}
}

// Info summarises the architecture from its tables.
//
// Returns Info which is zero if the architecture, rules or tables are nil.
func (a *Architecture) Info() Info {
	if a == nil || a.rules == nil || a.rules.Tables == nil {
		return Info{GOARCH: "", GoVersion: "", PointerSize: 0, Family: 0, BigEndian: false}
	}
	tables := a.rules.Tables
	return Info{
		GOARCH:      tables.GOARCH,
		GoVersion:   tables.GoVersion,
		PointerSize: tables.PointerSize,
		Family:      tables.Family,
		BigEndian:   tables.BigEndian,
	}
}

// Rules copies the rules and jump mnemonic list. The copy shares the read-only tables.
//
// Returns *Rules which is nil if the architecture or its rules are nil.
func (a *Architecture) Rules() *Rules {
	if a == nil || a.rules == nil {
		return nil
	}
	copied := *a.rules
	copied.Jump.FirstOperandTwoArgs = slices.Clone(a.rules.Jump.FirstOperandTwoArgs)
	return &copied
}
