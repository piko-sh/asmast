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
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"piko.sh/safeconv"
)

// Family is an architecture family, matching the Go toolchain's sys.ArchFamily.
type Family uint8

const (
	// FamilyAMD64 is x86-64.
	FamilyAMD64 Family = iota + 1

	// FamilyI386 is 32-bit x86.
	FamilyI386

	// FamilyARM is 32-bit ARM.
	FamilyARM

	// FamilyARM64 is 64-bit ARM, including SVE.
	FamilyARM64

	// FamilyLoong64 is LoongArch64, including LSX and LASX.
	FamilyLoong64

	// FamilyMIPS is 32-bit MIPS, big- and little-endian.
	FamilyMIPS

	// FamilyMIPS64 is 64-bit MIPS, big- and little-endian.
	FamilyMIPS64

	// FamilyPPC64 is 64-bit POWER, big- and little-endian.
	FamilyPPC64

	// FamilyRISCV64 is 64-bit RISC-V, including the vector extension.
	FamilyRISCV64

	// FamilyS390X is IBM Z.
	FamilyS390X

	// FamilyWasm is WebAssembly.
	FamilyWasm
)

var (
	// ErrMissingConstant signals that the tables lack a requested constant.
	ErrMissingConstant = errors.New("arch: architecture tables lack a constant")

	// ErrConstantOutOfRange is returned when a named constant does not fit in int16.
	ErrConstantOutOfRange = errors.New("arch: architecture constant out of int16 range")

	// familyNames names each family as the Go toolchain does, indexed by Family.
	familyNames = [...]string{
		FamilyAMD64: "AMD64", FamilyI386: "I386", FamilyARM: "ARM", FamilyARM64: "ARM64", FamilyLoong64: "Loong64",
		FamilyMIPS: "MIPS", FamilyMIPS64: "MIPS64", FamilyPPC64: "PPC64", FamilyRISCV64: "RISCV64",
		FamilyS390X: "S390X", FamilyWasm: "Wasm",
	}
)

// String names the family as the Go toolchain does.
//
// Returns string which names the family or formats an unknown code as family(n).
func (f Family) String() string {
	if int(f) < len(familyNames) && familyNames[f] != "" {
		return familyNames[f]
	}
	return fmt.Sprintf("family(%d)", uint8(f))
}

// Instruction describes one instruction word the assembler accepts.
type Instruction struct {
	// Canonical names the instruction as the Go assembler prints it, such as JEQ for JZ.
	Canonical string

	// Suffixes lists the suffixes the instruction accepts, for architectures whose suffixes
	// depend on the instruction (RISC-V).
	Suffixes []string

	// Jump is true when the Go assembler treats the word as a jump, so a bare symbol operand
	// is a label.
	Jump bool
}

// NumberRange maps the numbers First..Last of a register prefix, as in R(10), to the
// registers Register..Register+(Last-First).
type NumberRange struct {
	// First is the first number of the range.
	First int

	// Last is the last number of the range.
	Last int

	// Register is the register number for First.
	Register int16
}

// Tables holds an architecture's data, generated from the Go toolchain.
type Tables struct {
	// Instructions maps every accepted instruction word to its description.
	Instructions map[string]Instruction

	// Registers maps every register name to the Go toolchain's register number.
	Registers map[string]int16

	// RegisterNames maps register numbers to the name the Go toolchain prints.
	RegisterNames map[int16]string

	// Prefixes maps each register prefix, such as "R" or "SPR", to its number ranges.
	Prefixes map[string][]NumberRange

	// SpecialOperands maps each special operand name, such as ARM64's PLDL1KEEP or RISC-V's
	// E32, to the name the Go toolchain prints.
	SpecialOperands map[string]string

	// Constants stores register numbers, register roles and stack settings.
	Constants map[string]int64

	// GOARCH is the architecture name.
	GOARCH string

	// GoVersion is the toolchain version the tables were generated from.
	GoVersion string

	// PointerSize is the pointer size in bytes.
	PointerSize int

	// Family is the architecture family.
	Family Family

	// BigEndian is true for big-endian architectures.
	BigEndian bool
}

// RegisterNumber resolves a prefix register such as R(10) to a register number.
//
// Takes prefix (string) which is the register prefix.
// Takes number (int) which is the number in parentheses.
//
// Returns int16 which is the register number.
// Returns bool which is false when the number is out of range for the prefix.
func (t *Tables) RegisterNumber(prefix string, number int) (int16, bool) {
	if t == nil {
		return 0, false
	}
	for _, candidate := range t.Prefixes[prefix] {
		if number >= candidate.First && number <= candidate.Last {
			return candidate.Register + safeconv.IntToInt16(number-candidate.First), true
		}
	}
	return 0, false
}

// RegisterName returns the printed name of a register number.
//
// Takes register (int16) which is the register number.
//
// Returns string which gives the printed name or "R???" followed by the number.
func (t *Tables) RegisterName(register int16) string {
	if t != nil {
		if name, ok := t.RegisterNames[register]; ok {
			return name
		}
	}
	return fmt.Sprintf("R???%d", register)
}

// SortedInstructions returns the instruction words in sorted order.
//
// Returns []string which holds the words.
func (t *Tables) SortedInstructions() []string {
	if t == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(t.Instructions))
}

// Constant returns a named register constant.
//
// Takes name (string) which is the constant name, such as "REG_Z0".
//
// Returns int16 which is the constant's value.
// Returns error which wraps ErrMissingConstant when the tables lack it, or
// ErrConstantOutOfRange when it does not fit in int16.
func (t *Tables) Constant(name string) (int16, error) {
	if t == nil {
		return 0, fmt.Errorf("%w: nil tables lack %s", ErrMissingConstant, name)
	}
	value, ok := t.Constants[name]
	if !ok {
		return 0, fmt.Errorf("%w: %s lacks %s", ErrMissingConstant, t.GOARCH, name)
	}
	if value < math.MinInt16 || value > math.MaxInt16 {
		return 0, fmt.Errorf("%w: %s.%s=%d", ErrConstantOutOfRange, t.GOARCH, name, value)
	}
	return int16(value), nil
}

// Within reports whether a register number lies between two named constants, inclusive.
//
// Takes register (int16) which is the register number.
// Takes low (string) which names the first register of the range.
// Takes high (string) which names the last register of the range.
//
// Returns bool which is true inside the range.
// Returns error which wraps ErrMissingConstant for a missing bound or
// ErrConstantOutOfRange for a bound outside int16.
func (t *Tables) Within(register int16, low, high string) (bool, error) {
	first, last, err := t.Range(low, high)
	if err != nil {
		return false, err
	}
	return register >= first && register <= last, nil
}

// Range resolves the inclusive bounds in order, checking low first.
//
// Takes low (string) which names the first register of the range.
// Takes high (string) which names the last register of the range.
//
// Returns first (int16) which is the first register number, or zero on error.
// Returns last (int16) which is the last register number, or zero on error.
// Returns err (error) which wraps ErrMissingConstant when a constant is missing, or
// ErrConstantOutOfRange when one does not fit in int16.
func (t *Tables) Range(low, high string) (first, last int16, err error) {
	first, err = t.Constant(low)
	if err != nil {
		return 0, 0, err
	}
	last, err = t.Constant(high)
	if err != nil {
		return 0, 0, err
	}
	return first, last, nil
}

// Clone copies all maps and nested slices so callers can edit the copy independently.
//
// Returns *Tables which is the copy, or nil for a nil receiver.
func (t *Tables) Clone() *Tables {
	if t == nil {
		return nil
	}
	clone := *t
	if t.Instructions != nil {
		clone.Instructions = make(map[string]Instruction, len(t.Instructions))
		for word, instruction := range t.Instructions {
			instruction.Suffixes = slices.Clone(instruction.Suffixes)
			clone.Instructions[word] = instruction
		}
	}
	clone.Registers = maps.Clone(t.Registers)
	clone.RegisterNames = maps.Clone(t.RegisterNames)
	if t.Prefixes != nil {
		clone.Prefixes = make(map[string][]NumberRange, len(t.Prefixes))
		for prefix, ranges := range t.Prefixes {
			clone.Prefixes[prefix] = slices.Clone(ranges)
		}
	}
	clone.SpecialOperands = maps.Clone(t.SpecialOperands)
	clone.Constants = maps.Clone(t.Constants)
	return &clone
}
