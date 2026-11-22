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
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/arch/x86/x86asm"

	"piko.sh/asmast/arch"
)

const (
	// bits8, bits16 and bits32 specify x86 operand widths in bits.
	bits8, bits16, bits32 = 8, 16, 32

	// space separates a mnemonic from its operands.
	space = " "
)

var (
	// vectorArrangement matches an arm64 vector register with an arrangement, V1.S4.
	vectorArrangement = regexp.MustCompile(`\bV[0-9]+\.[BHSD][0-9]+`)

	// scalarRegister matches a scalar arm64 register that rules out a vector mnemonic even
	// alongside a vector arrangement.
	scalarRegister = regexp.MustCompile(`\b[FRW][0-9]+\b|\bZR\b`)

	// negativeDisplacement matches a memory operand's displacement x86asm prints as an
	// unsigned 32-bit number, such as 0xfffffe88(DX) for -376(DX).
	negativeDisplacement = regexp.MustCompile(`0x[89a-f][0-9a-f]{7}\(`)

	// x86Conditions maps Intel condition suffixes to the Go assembler's.
	x86Conditions = map[string]string{
		"E": "EQ", "Z": "EQ", "NE": "NE", "NZ": "NE", "B": "CS", "C": "CS", "NAE": "CS", "AE": "CC", "NB": "CC", "NC": "CC",
		"A": "HI", "NBE": "HI", "BE": "LS", "NA": "LS", "L": "LT", "NGE": "LT", "GE": "GE", "NL": "GE", "LE": "LE", "NG": "LE",
		"G": "GT", "NLE": "GT", "S": "MI", "NS": "PL", "O": "OS", "NO": "OC", "P": "PS", "PE": "PS", "NP": "PC", "PO": "PC",
	}

	// x86Renames maps Intel mnemonics to their Go assembly equivalents.
	x86Renames = map[string]string{"MOVDQU": "MOVOU", "MOVDQA": "MOVO", "MOVSXD": "MOVLQSX"}

	// x86Sized identifies mnemonics that need an operand-size suffix in Go assembly.
	x86Sized = map[string]bool{"TZCNT": true, "LZCNT": true, "POPCNT": true}
)

// x86Spelling rewrites x86 mnemonics and signed displacements for the Go assembler.
//
// Takes instruction (x86asm.Inst) which is the decoded instruction.
// Takes text (string) which is its Go syntax.
//
// Returns string which is the Go assembler's spelling.
func x86Spelling(instruction x86asm.Inst, text string) string {
	text = negativeDisplacement.ReplaceAllStringFunc(text, signedDisplacement)
	prefix, rest := "", text
	if index := strings.LastIndex(rest, "; "); index >= 0 {
		prefix, rest = rest[:index+2], rest[index+2:]
	}
	mnemonic, operands, _ := strings.Cut(rest, space)
	renamed := x86Op(instruction, mnemonic)
	if renamed == mnemonic {
		return text
	}
	if operands == "" {
		return prefix + renamed
	}
	return prefix + renamed + space + operands
}

// signedDisplacement rewrites a 32-bit displacement as the signed number it encodes.
//
// Takes match (string) which is the displacement and its opening parenthesis.
//
// Returns string which contains the signed displacement and opening parenthesis or the
// original match on failure.
func signedDisplacement(match string) string {
	value, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(match, "0x"), "("), 16, 32)
	if err != nil {
		return match
	}
	signed := int64(value)
	if value >= 1<<(bits32-1) {
		signed -= 1 << bits32
	}
	return strconv.FormatInt(signed, 10) + "("
}

// x86Op renames one mnemonic.
//
// Takes instruction (x86asm.Inst) which is the decoded instruction.
// Takes mnemonic (string) which is x86asm's mnemonic.
//
// Returns string which holds the Go mnemonic or the original if no rule applies.
func x86Op(instruction x86asm.Inst, mnemonic string) string {
	if renamed, found := x86Renames[mnemonic]; found {
		return renamed
	}
	switch {
	case mnemonic == "MOVZX" || mnemonic == "MOVSX":
		return "MOV" + sizeSuffix(sourceBits(instruction)) + sizeSuffix(instruction.DataSize) + mnemonic[len(mnemonic)-2:]
	case x86Sized[mnemonic]:
		return mnemonic + sizeSuffix(instruction.DataSize)
	case strings.HasPrefix(mnemonic, "CMOV"):
		if condition, found := x86Conditions[strings.TrimPrefix(mnemonic, "CMOV")]; found {
			return "CMOV" + sizeSuffix(instruction.DataSize) + condition
		}
	case strings.HasPrefix(mnemonic, "SET"):
		if condition, found := x86Conditions[strings.TrimPrefix(mnemonic, "SET")]; found {
			return "SET" + condition
		}
	}
	return mnemonic
}

// sourceBits finds the width of an extension's memory or register source.
//
// Takes instruction (x86asm.Inst) which supplies the source operand.
//
// Returns int which gives the width in bits or 8 for an unrecognised register.
func sourceBits(instruction x86asm.Inst) int {
	if instruction.MemBytes != 0 {
		return instruction.MemBytes * bits8
	}
	register, ok := instruction.Args[1].(x86asm.Reg)
	switch {
	case !ok:
		return bits8
	case register >= x86asm.AX && register <= x86asm.R15W:
		return bits16
	case register >= x86asm.EAX && register <= x86asm.R15L:
		return bits32
	default:
		return bits8
	}
}

// sizeSuffix selects a Go assembly suffix for an operand width.
//
// Takes bits (int) which is the width.
//
// Returns string which is B, W or L for 8, 16 or 32 bits and Q otherwise.
func sizeSuffix(bits int) string {
	switch bits {
	case bits8:
		return "B"
	case bits16:
		return "W"
	case bits32:
		return "L"
	default:
		return "Q"
	}
}

// x86Known tries alternative Go spellings for an unknown x86 mnemonic.
//
// Takes text (string) which is the instruction in Go syntax.
// Takes known (map[string]arch.Instruction) which are the Go assembler's mnemonics.
//
// Returns string which holds the recognised spelling or the original text.
func x86Known(text string, known map[string]arch.Instruction) string {
	mnemonic, operands, _ := strings.Cut(text, space)
	if _, ok := known[mnemonic]; ok {
		return text
	}
	for _, candidate := range x86Candidates(mnemonic) {
		if _, ok := known[candidate]; ok {
			if operands == "" {
				return candidate
			}
			return candidate + space + operands
		}
	}
	return text
}

// x86Candidates lists the spellings to try for a mnemonic.
//
// Takes mnemonic (string) which gives the original x86 spelling.
//
// Returns []string which holds the candidates, most specific first.
func x86Candidates(mnemonic string) []string {
	trimmed := strings.TrimSuffix(mnemonic, "_XMM")
	out := []string{trimmed}
	doubleword := strings.NewReplacer("DQ", "LQ", "WD", "WL", "DW", "LW", "BD", "BL", "QD", "QL").Replace(trimmed)
	out = append(out, doubleword)
	if stem, found := strings.CutSuffix(doubleword, "D"); found {
		out = append(out, stem+"L")
	}
	if stem, found := strings.CutSuffix(trimmed, "D"); found {
		out = append(out, stem+"L")
	}
	return out
}

// arm64Known adds a V prefix to an unknown mnemonic when the assembler recognises the
// vector form and the operands include a vector arrangement but no scalar register.
//
// Takes text (string) which is the instruction in Go syntax.
// Takes known (map[string]arch.Instruction) which are the Go assembler's mnemonics.
//
// Returns string which holds the recognised spelling or the original text.
func arm64Known(text string, known map[string]arch.Instruction) string {
	mnemonic, operands, _ := strings.Cut(text, space)
	if _, ok := known[mnemonic]; ok || !vectorArrangement.MatchString(operands) || scalarRegister.MatchString(operands) {
		return text
	}
	if _, ok := known["V"+mnemonic]; ok {
		return "V" + mnemonic + space + operands
	}
	return text
}
