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

package asmast_arch_arm64

import (
	"errors"
	"fmt"

	"piko.sh/asmast/arch"
)

const (
	// shiftAmountLimit is the largest index shift amount.
	shiftAmountLimit = 7

	// listMaximum is the largest register count of a NEON register list.
	listMaximum = 4

	// listPrefixShift places the register kind (V, Z or P) of a list arrangement encoding
	// above the fields the Go assembler compares.
	listPrefixShift = 32

	// listQualifierShift places the Q or SVE qualifier field of a list arrangement encoding.
	listQualifierShift = 30

	// listSizeShift places the size field of a list arrangement encoding.
	listSizeShift = 10
)

// registerClass groups the ARM64 registers an extension can apply to.
type registerClass uint8

const (
	// classOther identifies registers that take no extension.
	classOther registerClass = iota

	// classGeneral is R0 to R31.
	classGeneral

	// classScalable covers SVE registers Z0 to Z31.
	classScalable

	// classPredicate covers SVE registers P0 to PN15.
	classPredicate

	// classVector covers NEON registers V0 to V31.
	classVector
)

var (
	// suffixes maps the ARM64 P and W flags to their bits.
	suffixes = arch.ConditionTable{Flags: map[string]uint8{"P": 1, "W": 2}, Conditions: nil, ConditionMask: 0}

	// classRanges lists the classes in the order EncodeRegisterExtension tests them.
	classRanges = []classRange{
		{low: "REG_R0", high: "REG_R31", class: classGeneral},
		{low: "REG_Z0", high: "REG_Z31", class: classScalable},
		{low: "REG_P0", high: "REG_PN15", class: classPredicate},
		{low: "REG_V0", high: "REG_V31", class: classVector},
	}

	// listArrangements maps each register list arrangement to its encoding fields.
	listArrangements = map[string]arrangementBits{
		"B8": {size: 0, qualifier: 0}, "B16": {size: 0, qualifier: 1},
		"H4": {size: 1, qualifier: 0}, "H8": {size: 1, qualifier: 1},
		"S2": {size: 2, qualifier: 0}, "S4": {size: 2, qualifier: 1},
		"D1": {size: 3, qualifier: 0}, "D2": {size: 3, qualifier: 1},
		"B": {size: 1, qualifier: 2}, "H": {size: 2, qualifier: 2}, "S": {size: 3, qualifier: 2},
		"D": {size: 1, qualifier: 3}, "Q": {size: 2, qualifier: 3},
	}
)

// classRange names the first and last register constants of a class.
type classRange struct {
	// low names the first register.
	low string

	// high names the last register.
	high string

	// class identifies the registers in this range.
	class registerClass
}

// arrangementBits holds the encoding fields of a register list arrangement.
type arrangementBits struct {
	// size encodes the element size.
	size int64

	// qualifier is the Q or SVE qualifier field.
	qualifier int64
}

// registerBounds holds pre-resolved inclusive bounds for one ARM64 register class.
type registerBounds struct {
	// first is the lowest register number in the class.
	first int16

	// last is the highest register number in the class.
	last int16

	// class identifies the registers in this range.
	class registerClass
}

// validator stores ARM64 register bounds or the first error encountered resolving them.
type validator struct {
	// err is the error from resolving the bounds, which class lookups report.
	err error

	// bounds lists the class bounds in the order EncodeRegisterExtension tests them.
	bounds []registerBounds
}

// newValidator resolves the ARM64 register class bounds from tables.
//
// Takes tables (*arch.Tables) which supplies the register constants.
//
// Returns *validator which retains the first range error for all class lookups.
func newValidator(tables *arch.Tables) *validator {
	bounds := make([]registerBounds, 0, len(classRanges))
	for _, candidate := range classRanges {
		first, last, err := tables.Range(candidate.low, candidate.high)
		if err != nil {
			return &validator{err: err, bounds: nil}
		}
		bounds = append(bounds, registerBounds{first: first, last: last, class: candidate.class})
	}
	return &validator{err: nil, bounds: bounds}
}

// shift checks that a shift uses a general register.
//
// Takes register (int16) which is the shifted register.
//
// Returns error when bounds are unavailable or the register lies outside R0 to R31.
func (v *validator) shift(register int16) error {
	class, err := v.class(register)
	if err != nil {
		return err
	}
	if class != classGeneral {
		return errors.New("invalid register for shift operation")
	}
	return nil
}

// extension checks the shift amount before validating the extension for the register
// class.
//
// Takes operand (arch.Operand) which is the register.
// Takes extension (string) which is the extension name.
// Takes number (int) which is the shift amount or lane index.
// Takes isAmount (bool) which is true when number is a shift amount.
// Takes isIndex (bool) which is true when number is a lane index.
//
// Returns error when the shift is invalid, bounds are unavailable or the extension is
// invalid.
func (v *validator) extension(operand arch.Operand, extension string, number int, isAmount, isIndex bool) error {
	if isAmount && (number < 0 || number > shiftAmountLimit) {
		return errors.New("index shift amount is out of range")
	}
	class, err := v.class(operand.Register)
	if err != nil {
		return err
	}
	switch class {
	case classGeneral:
		return generalExtension(extension, isAmount, operand.Memory)
	case classScalable:
		return scalableExtension(extension, isIndex)
	case classPredicate:
		return predicateExtension(extension, isIndex)
	case classVector:
		return vectorExtension(extension, isIndex)
	default:
		return errors.New("invalid register and extension combination")
	}
}

// class returns the class of a register.
//
// Takes register (int16) which is the register number.
//
// Returns registerClass which is the class, classOther when none applies.
// Returns error when a register constant is missing or outside int16.
func (v *validator) class(register int16) (registerClass, error) {
	if v.err != nil {
		return classOther, v.err
	}
	for _, bounds := range v.bounds {
		if register >= bounds.first && register <= bounds.last {
			return bounds.class, nil
		}
	}
	return classOther, nil
}

// New returns the arm64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes arm64.
func New(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesArm64, tablesArm64Shared)
	validator := newValidator(rules.Tables)
	rules.Hooks.Suffix = suffix
	rules.Hooks.Shift = validator.shift
	rules.Hooks.Extension = validator.extension
	rules.Hooks.ListArrangement = listArrangement
	rules.Hooks.ListCount = listCount
	rules.Jump = arch.JumpRule{
		FirstOperandTwoArgs:        []string{"ADR", "ADRP"},
		ThreeOperands:              false,
		ThreeOperandsConstantFirst: true,
		FourOperands:               false,
	}
	rules.Shift = arch.ShiftARM64
	rules.List = arch.ListARM64
	rules.Suffixes = true
	rules.Extensions = true
	rules.PairComma = true
	rules.ScaledIndex = false
	rules.ScaleOnly = false
	rules.SVE = true
	rules.SpecialOperands = true
	return arch.New(rules)
}

// suffix checks ARM64 flag suffixes.
//
// Takes text (string) which is the suffix with its leading dots.
//
// Returns error which carries the Go toolchain's message for an invalid suffix.
func suffix(_ string, _ arch.Instruction, text string) error {
	if _, ok := arch.ParseCondition(text, suffixes); !ok {
		return fmt.Errorf("unrecognized suffix .%q", text)
	}
	return nil
}

// generalExtension validates an extension on R0 to R31.
//
// Takes extension (string) which is the extension name.
// Takes isAmount (bool) which is false for a lane index.
// Takes memory (bool) which is true for a memory index.
//
// Returns error when the extension is invalid.
func generalExtension(extension string, isAmount, memory bool) error {
	if !isAmount {
		return errors.New("invalid register extension")
	}
	switch extension {
	case "UXTB", "UXTH", "UXTX", "SXTB", "SXTH":
		if memory {
			return errors.New("invalid shift for the register offset addressing mode")
		}
	case "UXTW", "SXTW", "SXTX", "LSL":
	default:
		return errors.New("unsupported general register extension type: " + extension)
	}
	return nil
}

// scalableExtension validates an arrangement on Z0 to Z31.
//
// Takes extension (string) which is the arrangement.
// Takes isIndex (bool) which is true for a lane index.
//
// Returns error when the arrangement is invalid.
func scalableExtension(extension string, isIndex bool) error {
	switch extension {
	case "B", "H", "S", "D", "Q":
		return nil
	}
	if isIndex && extension == "" {
		return nil
	}
	return errors.New("invalid Z register arrangement: " + extension)
}

// predicateExtension validates an arrangement or qualifier on P0 to PN15.
//
// Takes extension (string) which is the arrangement or qualifier.
// Takes isIndex (bool) which is true for a lane index.
//
// Returns error when the arrangement is invalid.
func predicateExtension(extension string, isIndex bool) error {
	switch extension {
	case "B", "H", "S", "D", "Q", "Z", "M":
		return nil
	}
	if isIndex && extension == "" {
		return nil
	}
	return errors.New("invalid P register arrangement: " + extension)
}

// vectorExtension checks NEON arrangements and rejects lane indexes on full vector
// arrangements.
//
// Takes extension (string) which is the arrangement.
// Takes isIndex (bool) which is true for a lane index.
//
// Returns error when the arrangement is invalid.
func vectorExtension(extension string, isIndex bool) error {
	switch extension {
	case "B", "H", "S", "D":
		return nil
	case "B8", "B16", "H4", "H8", "S2", "S4", "D1", "D2", "Q1":
		if isIndex {
			return errors.New("invalid register extension")
		}
		return nil
	default:
		return errors.New("unsupported simd register extension type: " + extension)
	}
}

// listArrangement encodes a register kind and arrangement for comparison across a list.
//
// Takes register (int16) which is the register's offset from its class base.
// Takes name (string) which is the register name.
// Takes arrangement (string) which gives the lane arrangement to encode.
//
// Returns int64 which encodes the arrangement for comparison.
// Returns error when the register or arrangement is invalid.
func listArrangement(register int16, name, arrangement string) (int64, error) {
	if name == "" {
		return 0, errors.New("expect V0-V31, Z0-Z31, or P0-P15; found: " + name)
	}
	var prefix int64
	switch name[0] {
	case 'V':
		prefix = 0
	case 'Z':
		prefix = 1
	case 'P':
		prefix = 2
	default:
		return 0, errors.New("expect V0-V31, Z0-Z31, or P0-P15; found: " + name)
	}
	if register < 0 {
		return 0, errors.New("invalid register number: " + name)
	}
	bits, ok := listArrangements[arrangement]
	if !ok {
		return 0, errors.New("invalid arrangement in ARM64 register list")
	}
	return prefix<<listPrefixShift | bits.qualifier<<listQualifierShift | bits.size<<listSizeShift, nil
}

// listCount requires one to four registers unless the list has a nonzero SVE range scale.
//
// Takes count (int) which is the number of registers.
// Takes scale (int) which is an SVE range size minus one, or zero.
//
// Returns error when the length is invalid.
func listCount(count, scale int) error {
	if scale == 0 && (count < 1 || count > listMaximum) {
		return errors.New("invalid register numbers in ARM64 register list")
	}
	return nil
}
