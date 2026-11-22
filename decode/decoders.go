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
	"encoding/binary"
	"fmt"
	"sync"

	"golang.org/x/arch/arm/armasm"
	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/loong64/loong64asm"
	"golang.org/x/arch/ppc64/ppc64asm"
	"golang.org/x/arch/riscv64/riscv64asm"
	"golang.org/x/arch/s390x/s390xasm"
	"golang.org/x/arch/x86/x86asm"

	"piko.sh/asmast/arch"
	"piko.sh/safeconv"
)

const (
	// fixedWidth gives the instruction size in bytes on fixed-width architectures.
	fixedWidth = 4

	// halfWidth gives the minimum instruction size in bytes on riscv64 and s390x.
	halfWidth = 2

	// x86Bits32 and x86Bits64 are x86asm's decoding modes.
	x86Bits32, x86Bits64 = 32, 64

	// armPipeline is how far ahead of an instruction arm's PC reads.
	armPipeline = 8

	// loong64Shift accounts for the two low bits omitted from the width of a word-aligned
	// branch displacement.
	loong64Shift = 2

	// s390xImmediate12, s390xImmediate16, s390xImmediate24 and s390xImmediate32 are the
	// widths of s390x's relative immediates.
	s390xImmediate12, s390xImmediate16, s390xImmediate24, s390xImmediate32 = 12, 16, 24, 32

	// valueBits is the width of the values signExtend works on.
	valueBits = 64
)

// decodedInstruction is an instruction a decoder found.
type decodedInstruction struct {
	// text is its Go syntax.
	text string

	// length is its length in bytes.
	length int

	// target is a branch's destination as a run offset when hasTarget is true.
	target int

	// hasTarget is true when the instruction carries a relative branch target.
	hasTarget bool
}

// decoder reads the first instruction in a byte slice.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset in the run.
//
// Returns decodedInstruction which holds the instruction or a skip length on failure.
// Returns error which wraps ErrInvalid on failure.
type decoder func(data []byte, offset uint64) (decodedInstruction, error)

// architectureDecoder defines how Expand decodes one architecture.
type architectureDecoder struct {
	// decode decodes one instruction.
	decode decoder

	// respell adapts decoder output to Go assembly syntax when non-nil.
	respell func(text string, known map[string]arch.Instruction) string

	// step is how far to move past bytes that do not decode.
	step int
}

var (
	// arm64DecodeMu serialises calls to arm64asm.Decode because the decoder modifies shared
	// state.
	arm64DecodeMu sync.Mutex

	// decoders maps supported architectures to their decoders.
	decoders = map[string]architectureDecoder{
		"amd64":   {decode: x86Decoder(x86Bits64), respell: x86Known, step: 1},
		"386":     {decode: x86Decoder(x86Bits32), respell: x86Known, step: 1},
		"arm64":   {decode: decodeARM64, respell: arm64Known, step: fixedWidth},
		"arm":     {decode: decodeARM, respell: nil, step: fixedWidth},
		"loong64": {decode: decodeLoong64, respell: nil, step: fixedWidth},
		"ppc64":   {decode: ppc64Decoder(binary.BigEndian), respell: nil, step: fixedWidth},
		"ppc64le": {decode: ppc64Decoder(binary.LittleEndian), respell: nil, step: fixedWidth},
		"riscv64": {decode: decodeRISCV64, respell: nil, step: halfWidth},
		"s390x":   {decode: decodeS390X, respell: nil, step: halfWidth},
	}
)

// offsetOf converts a run offset to an int.
//
// Takes offset (uint64) which counts bytes from the start of the run.
//
// Returns int which holds the offset clamped to MaxInt64 before conversion to int.
func offsetOf(offset uint64) int {
	return int(safeconv.Uint64ToInt64(offset))
}

// invalid wraps a decoder's error.
//
// Takes err (error) which is the decoder's error.
//
// Returns error which wraps both ErrInvalid and err.
func invalid(err error) error {
	return fmt.Errorf("%w: %w", ErrInvalid, err)
}

// x86Decoder decodes 386 or amd64.
//
// Takes mode (int) which is 32 or 64.
//
// Returns decoder which decodes in that mode.
func x86Decoder(mode int) decoder {
	return func(data []byte, offset uint64) (decodedInstruction, error) {
		instruction, err := x86asm.Decode(data, mode)
		if err != nil {
			return decodedInstruction{text: "", length: 0, target: 0, hasTarget: false}, invalid(err)
		}
		target := 0
		hasTarget := false
		for _, argument := range instruction.Args {
			if relative, ok := argument.(x86asm.Rel); ok {
				target = offsetOf(offset) + instruction.Len + int(relative)
				hasTarget = true
			}
		}
		return decodedInstruction{text: x86Spelling(instruction, x86asm.GoSyntax(instruction, offset, nil)), length: instruction.Len, target: target, hasTarget: hasTarget}, nil
	}
}

// decodeARM64 reads the first ARM64 instruction in data.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset within the run.
//
// Returns decodedInstruction which holds the decoded instruction or a skip length of 4
// bytes on failure.
// Returns error which wraps ErrInvalid on failure.
func decodeARM64(data []byte, offset uint64) (decodedInstruction, error) {
	instruction, err := lockedARM64(arm64asm.Decode, data)
	if err != nil {
		return decodedInstruction{text: "", length: fixedWidth, target: 0, hasTarget: false}, invalid(err)
	}
	target := 0
	hasTarget := false
	for _, argument := range instruction.Args {
		if relative, ok := argument.(arm64asm.PCRel); ok {
			target = offsetOf(offset) + int(relative)
			hasTarget = true
		}
	}
	return decodedInstruction{text: arm64asm.GoSyntax(instruction, offset, nil, nil), length: fixedWidth, target: target, hasTarget: hasTarget}, nil
}

// lockedARM64 serialises arm64 decoding.
//
// If decode panics, lockedARM64 releases the lock before propagating the panic.
//
// Takes decode (func([]byte) (arm64asm.Inst, error)) which runs under the lock.
// Takes data ([]byte) which holds the bytes.
//
// Returns arm64asm.Inst which is the instruction.
// Returns error which reports any failure from decode.
//
// Concurrency: Safe for concurrent use. Calls share arm64DecodeMu.
func lockedARM64(decode func([]byte) (arm64asm.Inst, error), data []byte) (arm64asm.Inst, error) {
	arm64DecodeMu.Lock()
	defer arm64DecodeMu.Unlock()
	return decode(data)
}

// decodeARM reads the first ARM instruction in data.
//
// ARM relative addresses use the instruction address plus eight bytes.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset within the run.
//
// Returns decodedInstruction which holds the decoded instruction or a skip length of 4
// bytes on failure.
// Returns error which wraps ErrInvalid on failure.
func decodeARM(data []byte, offset uint64) (decodedInstruction, error) {
	instruction, err := armasm.Decode(data, armasm.ModeARM)
	if err != nil {
		return decodedInstruction{text: "", length: fixedWidth, target: 0, hasTarget: false}, invalid(err)
	}
	target := 0
	hasTarget := false
	for _, argument := range instruction.Args {
		if relative, ok := argument.(armasm.PCRel); ok {
			target = offsetOf(offset) + armPipeline + int(relative)
			hasTarget = true
		}
	}
	return decodedInstruction{text: armasm.GoSyntax(instruction, offset, nil, nil), length: instruction.Len, target: target, hasTarget: hasTarget}, nil
}

// decodeLoong64 reads the first LoongArch instruction in data.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset within the run.
//
// Returns decodedInstruction which holds the decoded instruction or a skip length of 4
// bytes on failure.
// Returns error which wraps ErrInvalid on failure.
func decodeLoong64(data []byte, offset uint64) (decodedInstruction, error) {
	instruction, err := loong64asm.Decode(data)
	if err != nil {
		return decodedInstruction{text: "", length: fixedWidth, target: 0, hasTarget: false}, invalid(err)
	}
	target := 0
	hasTarget := false
	for _, argument := range instruction.Args {
		if displacement, ok := argument.(loong64asm.OffsetSimm); ok {
			target = offsetOf(offset) + int(signExtend(int64(displacement.Imm), uint(displacement.Width)+loong64Shift))
			hasTarget = true
		}
	}
	return decodedInstruction{text: loong64asm.GoSyntax(instruction, offset, nil), length: fixedWidth, target: target, hasTarget: hasTarget}, nil
}

// riscvBranch identifies riscv64 opcodes with relative branch offsets.
//
// Takes opcode (riscv64asm.Op) which is the instruction.
//
// Returns bool which is true for JAL and the conditional branches.
func riscvBranch(opcode riscv64asm.Op) bool {
	switch opcode {
	case riscv64asm.JAL, riscv64asm.BEQ, riscv64asm.BNE, riscv64asm.BLT, riscv64asm.BGE, riscv64asm.BLTU, riscv64asm.BGEU:
		return true
	default:
		return false
	}
}

// signExtend sign-extends the low bits of a value.
//
// Takes value (int64) which holds the bits.
// Takes bits (uint) which is how many are significant.
//
// Returns int64 which holds the signed result or the original value for zero bits or
// widths of at least 64.
func signExtend(value int64, bits uint) int64 {
	if bits == 0 || bits >= valueBits {
		return value
	}
	shift := valueBits - bits
	return value << shift >> shift
}

// ppc64Decoder creates a decoder for ppc64 or ppc64le.
//
// Takes order (binary.ByteOrder) which is the byte order.
//
// Returns decoder which reads instructions in the requested byte order.
func ppc64Decoder(order binary.ByteOrder) decoder {
	return func(data []byte, offset uint64) (decodedInstruction, error) {
		instruction, err := ppc64asm.Decode(data, order)
		if err != nil {
			return decodedInstruction{text: "", length: fixedWidth, target: 0, hasTarget: false}, invalid(err)
		}
		target := 0
		hasTarget := false
		for _, argument := range instruction.Args {
			if relative, ok := argument.(ppc64asm.PCRel); ok {
				target = offsetOf(offset) + int(relative)
				hasTarget = true
			}
		}
		return decodedInstruction{text: ppc64asm.GoSyntax(instruction, offset, nil), length: instruction.Len, target: target, hasTarget: hasTarget}, nil
	}
}

// decodeRISCV64 reads the first RISC-V instruction in data.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset within the run.
//
// Returns decodedInstruction which holds the decoded instruction or a skip length of 2
// bytes on failure.
// Returns error which wraps ErrInvalid on failure.
func decodeRISCV64(data []byte, offset uint64) (decodedInstruction, error) {
	instruction, err := riscv64asm.Decode(data)
	if err != nil {
		return decodedInstruction{text: "", length: halfWidth, target: 0, hasTarget: false}, invalid(err)
	}
	target := 0
	hasTarget := false
	if riscvBranch(instruction.Op) {
		for _, argument := range instruction.Args {
			if immediate, ok := argument.(riscv64asm.Simm); ok {
				target = offsetOf(offset) + int(immediate.Imm)
				hasTarget = true
			}
		}
	}
	return decodedInstruction{text: riscv64asm.GoSyntax(instruction, offset, nil, nil), length: instruction.Len, target: target, hasTarget: hasTarget}, nil
}

// decodeS390X reads the first s390x instruction in data.
//
// Takes data ([]byte) which starts at the instruction.
// Takes offset (uint64) which gives the byte offset within the run.
//
// Returns decodedInstruction which holds the decoded instruction or a skip length of 2
// bytes on failure.
// Returns error which wraps ErrInvalid on failure.
func decodeS390X(data []byte, offset uint64) (decodedInstruction, error) {
	instruction, err := s390xasm.Decode(data)
	if err != nil {
		return decodedInstruction{text: "", length: halfWidth, target: 0, hasTarget: false}, invalid(err)
	}
	target, hasTarget := s390xTarget(instruction, offset)
	return decodedInstruction{text: s390xasm.GoSyntax(instruction, offset, nil), length: instruction.Len, target: target, hasTarget: hasTarget}, nil
}

// s390xTarget converts a signed displacement in halfwords to a target byte offset.
//
// Takes instruction (s390xasm.Inst) which may contain a relative immediate.
// Takes offset (uint64) which is its offset in the run.
//
// Returns int which gives the run-relative target or zero without a relative immediate.
// Returns bool which is false when the instruction has no relative immediate.
func s390xTarget(instruction s390xasm.Inst, offset uint64) (int, bool) {
	for _, argument := range instruction.Args {
		var halfwords int64
		switch typed := argument.(type) {
		case s390xasm.RegIm12:
			halfwords = signExtend(int64(typed), s390xImmediate12)
		case s390xasm.RegIm16:
			halfwords = signExtend(int64(typed), s390xImmediate16)
		case s390xasm.RegIm24:
			halfwords = signExtend(int64(typed), s390xImmediate24)
		case s390xasm.RegIm32:
			halfwords = signExtend(int64(typed), s390xImmediate32)
		default:
			continue
		}
		return offsetOf(offset) + int(halfwords*halfWidth), true
	}
	return 0, false
}
