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

package fuzz

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/fuzzkit/numpool"
	"piko.sh/fuzzkit/tape"
	"piko.sh/safeconv"
)

const (
	// spanStatement is the span kind recorded on the tape to bracket one statement.
	spanStatement tape.SpanKind = iota + 1

	// spanOperand is the span kind recorded on the tape to bracket one operand.
	spanOperand
)

// Generator produces assembly for one architecture.
type Generator struct {
	// tables supplies the architecture's names.
	tables *arch.Tables

	// rules supplies the architecture's capabilities.
	rules *arch.Rules

	// goarch is the architecture.
	goarch string

	// mnemonics holds the instruction words in sorted order.
	mnemonics []string

	// jumps holds the jump words in sorted order.
	jumps []string

	// registers holds the register names in sorted order, without pseudo-registers.
	registers []string

	// specials holds the special operand names in sorted order.
	specials []string

	// prefixes holds the register prefixes, such as "R" in R(10), in sorted order.
	prefixes []string
}

// newGenerator returns a generator for a GOARCH.
//
// Takes goarch (string) which is the architecture.
//
// Returns *Generator which generates its assembly.
// Returns error when the architecture is unknown.
func newGenerator(goarch string) (*Generator, error) {
	architecture, err := architectures.New(goarch)
	if err != nil {
		return nil, err
	}
	rules := architecture.Rules()
	generator := &Generator{prefixes: nil, tables: rules.Tables, rules: rules, mnemonics: nil, jumps: nil, registers: nil, specials: nil, goarch: goarch}
	for _, word := range rules.Tables.SortedInstructions() {
		generator.mnemonics = append(generator.mnemonics, word)
		if rules.Tables.Instructions[word].Jump {
			generator.jumps = append(generator.jumps, word)
		}
	}
	for name, number := range rules.Tables.Registers {
		if number > 0 {
			generator.registers = append(generator.registers, name)
		}
	}
	slices.Sort(generator.registers)
	generator.specials = slices.Sorted(maps.Keys(rules.Tables.SpecialOperands))
	generator.prefixes = slices.Sorted(maps.Keys(rules.Tables.Prefixes))
	return generator, nil
}

// GOARCH returns the generator's architecture.
//
// Returns string which is the architecture.
func (g *Generator) GOARCH() string {
	return g.goarch
}

// File generates one or two functions with an optional preamble and data.
//
// Takes source (tape.Source) which supplies every choice.
//
// Returns []string which holds the file's lines, without newlines.
func (g *Generator) File(source tape.Source) []string {
	var lines []string
	if source.Bool(1, 2) {
		lines = append(lines, `#include "textflag.h"`)
	}
	if source.Bool(1, 4) {
		lines = append(lines, g.macros(source)...)
	}
	for function := range 1 + safeconv.Uint64ToInt(source.Uint(2)) {
		lines = append(lines, fmt.Sprintf("TEXT ·f%d(SB), %s, %s", function, g.flags(source), g.frame(source)))
		depth := 0
		for source.More(15, 16) {
			source.Enter(spanStatement, 0)
			line, change := g.statement(source, depth)
			depth += change
			if depth < 0 {
				depth = 0
			}
			lines = append(lines, line)
			source.Leave()
		}
		for ; depth > 0 && g.goarch == "wasm"; depth-- {
			lines = append(lines, "\tEnd")
		}
		lines = append(lines, "\tRET")
	}
	if source.Bool(1, 4) {
		lines = append(lines, "DATA ·table+0(SB)/8, $"+g.number(source), "GLOBL ·table(SB), RODATA, $8")
	}
	return lines
}

// macros generates a few #define lines and the conditional blocks that use them.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns []string which holds the lines.
func (g *Generator) macros(source tape.Source) []string {
	lines := []string{
		"#define ZERO(r) XOR r, r",
		"#define TWICE(x) x; x",
		"#define OFFSET 8",
	}
	switch source.Uint(4) {
	case 0:
		lines = append(lines, "#ifdef GOARCH_"+g.goarch, "#define SELECTED 1", "#else", "#define SELECTED 2", "#endif")
	case 1:
		lines = append(lines, "#define LONG(a, b) MOV a, b \\", "\tNOP")
	case 2:
		lines = append(lines, "#ifndef OFFSET", "#define OFFSET 16", "#endif")
	default:
		lines = append(lines, "#define EMPTY")
	}
	return lines
}

// flags generates a TEXT flags operand.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (*Generator) flags(source tape.Source) string {
	switch source.Uint(5) {
	case 0:
		return "0"
	case 1:
		return "NOSPLIT|NOFRAME"
	case 2:
		return "4"
	case 3:
		return "$4"
	default:
		return "NOSPLIT"
	}
}

// frame generates a TEXT frame operand, sometimes malformed.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (*Generator) frame(source tape.Source) string {
	switch source.Uint(6) {
	case 0:
		return "$0"
	case 1:
		return "$-8"
	case 2:
		return "$16-24"
	case 3:
		return "$8-"
	case 4:
		return "16"
	default:
		return "$0-8"
	}
}

// statement generates one statement line.
//
// Takes source (tape.Source) which supplies the choices.
// Takes depth (int) which is the open wasm block depth.
//
// Returns string which is the line.
// Returns int which is the change in wasm block depth.
func (g *Generator) statement(source tape.Source, depth int) (string, int) {
	prefix := "\t"
	if source.Bool(1, 8) {
		prefix = "label" + strconv.FormatUint(source.Uint(4), 10) + ":\n\t"
	}
	if g.goarch == "wasm" && source.Bool(1, 3) {
		return g.wasmStructure(source, prefix, depth)
	}
	switch source.Weighted([]uint32{60, 8, 6, 4, 3, 3}) {
	case 0:
		return prefix + g.instruction(source), 0
	case 1:
		return prefix + g.jump(source), 0
	case 2:
		return prefix + g.pseudo(source), 0
	case 3:
		return prefix + g.word(source) + " " + g.junk(source), 0
	case 4:
		return prefix + "ZERO(" + g.register(source) + ")", 0
	default:
		return prefix + "TWICE(NOP)", 0
	}
}

// wasmStructure generates a wasm structural instruction.
//
// Takes source (tape.Source) which supplies the choices.
// Takes prefix (string) which starts the line.
// Takes depth (int) which is the open block depth.
//
// Returns string which is the line.
// Returns int which is the change in block depth.
func (*Generator) wasmStructure(source tape.Source, prefix string, depth int) (string, int) {
	switch source.Uint(6) {
	case 0:
		return prefix + "Block", 1
	case 1:
		return prefix + "Loop", 1
	case 2:
		return prefix + "If", 1
	case 3:
		if depth > 0 {
			return prefix + "End", -1
		}
		return prefix + "Nop", 0
	case 4:
		return prefix + "BrIf $" + strconv.FormatUint(source.Uint(safeconv.IntToUint64(depth)+2), 10), 0
	default:
		return prefix + "Br label" + strconv.FormatUint(source.Uint(4), 10), 0
	}
}

// instruction generates an instruction with operands.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the statement.
func (g *Generator) instruction(source tape.Source) string {
	word := g.mnemonics[source.Uint(uint64(len(g.mnemonics)))]
	if source.Bool(1, 10) {
		word += g.suffix(source)
	}
	count := safeconv.Uint64ToInt(source.Uint(5))
	operands := make([]string, 0, count)
	for range count {
		source.Enter(spanOperand, 0)
		operands = append(operands, g.operand(source))
		source.Leave()
	}
	if len(operands) == 0 {
		return word
	}
	separator := ", "
	if source.Bool(1, 40) {
		separator = ":"
	}
	return word + " " + strings.Join(operands, separator)
}

// jump generates a jump with a label, symbol, offset or register target.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the statement.
func (g *Generator) jump(source tape.Source) string {
	if len(g.jumps) == 0 {
		return "RET"
	}
	word := g.jumps[source.Uint(uint64(len(g.jumps)))]
	switch source.Uint(5) {
	case 0:
		return word + " label" + strconv.FormatUint(source.Uint(4), 10)
	case 1:
		return word + " ·target(SB)"
	case 2:
		return word + " " + strconv.FormatUint(source.Uint(4), 10) + "(PC)"
	case 3:
		return word + " " + g.register(source)
	default:
		return word + " undefined" + strconv.FormatUint(source.Uint(3), 10)
	}
}

// pseudo generates a PCDATA, FUNCDATA or PCALIGN statement.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the statement.
func (g *Generator) pseudo(source tape.Source) string {
	switch source.Uint(4) {
	case 0:
		return "PCDATA $" + g.number(source) + ", $" + g.number(source)
	case 1:
		return "FUNCDATA $0, ·args(SB)"
	case 2:
		return "PCALIGN $" + strconv.Itoa(1<<source.Uint(7))
	default:
		return "PCALIGN " + g.number(source)
	}
}

// suffix generates an instruction suffix, valid or not.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the suffix with its dot.
func (*Generator) suffix(source tape.Source) string {
	candidates := []string{".P", ".W", ".Z", ".BCST", ".RN_SAE.Z", ".Z.SAE", ".EQ", ".S", ".IA.W", ".RTZ", ".TSO", ".Q", ".B16"}
	return candidates[source.Uint(uint64(len(candidates)))]
}

// operand generates one operand in a form the architecture supports, or a near miss.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) operand(source tape.Source) string {
	switch source.Weighted([]uint32{30, 15, 12, 10, 6, 4, 4, 4, 4, 3, 3, 3, 2}) {
	case 0:
		return g.register(source)
	case 1:
		return "$" + g.expression(source, 0)
	case 2:
		return g.memory(source)
	case 3:
		return g.symbol(source)
	case 4:
		return g.vector(source)
	case 5:
		return g.list(source)
	case 6:
		return g.shift(source)
	case 7:
		return g.special(source)
	case 8:
		return "$(" + strconv.FormatFloat(numpool.Boundaries[source.Pool(len(numpool.Boundaries))], 'g', -1, 64) + ")"
	case 9:
		return "$\"str" + strconv.FormatUint(source.Uint(9), 10) + "\""
	case 10:
		return g.pair(source)
	case 11:
		return "$" + g.register(source)
	default:
		return g.junk(source)
	}
}

// register returns a register name, or a prefix form such as R(10).
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the register.
func (g *Generator) register(source tape.Source) string {
	if len(g.prefixes) > 0 && source.Bool(1, 12) {
		return g.prefixes[source.Uint(uint64(len(g.prefixes)))] + "(" + strconv.FormatUint(source.Uint(40), 10) + ")"
	}
	if len(g.registers) == 0 {
		return "R0"
	}
	return g.registers[source.Uint(uint64(len(g.registers)))]
}

// memory generates a register-based memory operand.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) memory(source tape.Source) string {
	base := "(" + g.register(source) + ")"
	offset := ""
	if source.Bool(1, 2) {
		offset = g.expression(source, 0)
	}
	switch source.Uint(5) {
	case 0:
		scales := []string{"1", "2", "4", "8", "3"}
		return offset + base + "(" + g.register(source) + "*" + scales[source.Uint(uint64(len(scales)))] + ")"
	case 1:
		return offset + base + "(" + g.register(source) + "<<" + strconv.FormatUint(source.Uint(9), 10) + ")"
	case 2:
		return offset + base + "(" + g.register(source) + ".UXTW<<" + strconv.FormatUint(source.Uint(9), 10) + ")"
	case 3:
		return "(" + g.register(source) + "+" + g.register(source) + ")"
	default:
		return offset + base
	}
}

// symbol generates a symbol operand.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) symbol(source tape.Source) string {
	names := []string{"·x", "x<>", "runtime·y", "·f<ABIInternal>", "z<>", "·v∕w"}
	name := names[source.Uint(uint64(len(names)))]
	offset := ""
	if source.Bool(1, 2) {
		offset = "+" + g.expression(source, 1)
	}
	pseudos := []string{"(SB)", "(FP)", "(SP)", "(PC)", "(R1)", ""}
	prefixes := []string{"", "$", "*"}
	return prefixes[source.Uint(3)] + name + offset + pseudos[source.Uint(uint64(len(pseudos)))]
}

// vector generates an ARM64 or Loong64 arrangement or lane, or a near miss.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (*Generator) vector(source tape.Source) string {
	names := []string{"V1", "V31", "Z3", "P1", "X2", "R1", "F0"}
	arrangements := []string{"B16", "S4", "D2", "S", "D", "B", "W8", "Q2", "UXTW", "SXTX", "Z", "M", "H8", "X"}
	operand := names[source.Uint(uint64(len(names)))] + "." + arrangements[source.Uint(uint64(len(arrangements)))]
	switch source.Uint(4) {
	case 0:
		return operand + "[" + strconv.FormatUint(source.Uint(20), 10) + "]"
	case 1:
		return operand + "<<" + strconv.FormatUint(source.Uint(10), 10)
	case 2:
		return operand + "[1+1]"
	default:
		return operand
	}
}

// list generates a register list.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) list(source tape.Source) string {
	switch source.Uint(5) {
	case 0:
		return "[R0,R2-R4,g]"
	case 1:
		return "[V1.S4, V2.S4]"
	case 2:
		return "[Z0.S-Z3.S]"
	case 3:
		return "[Z10-Z13]"
	default:
		return "[" + g.register(source) + ", " + g.register(source) + "]"
	}
}

// shift generates a shifted register.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) shift(source tape.Source) string {
	operators := []string{"<<", ">>", "->", "@>"}
	count := strconv.FormatUint(source.Uint(70), 10)
	if source.Bool(1, 4) {
		count = g.register(source)
	}
	return g.register(source) + operators[source.Uint(4)] + count
}

// special generates a special operand name.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) special(source tape.Source) string {
	if len(g.specials) == 0 {
		return "PLDL1KEEP"
	}
	return g.specials[source.Uint(uint64(len(g.specials)))]
}

// pair generates a register pair.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the operand.
func (g *Generator) pair(source tape.Source) string {
	return "(" + g.register(source) + ", " + g.register(source) + ")"
}

// word returns a word that is usually not an instruction.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the word.
func (*Generator) word(source tape.Source) string {
	words := []string{"FROB", "movq", "TEXTX", "DATA", "GLOBL", "PCALIGN", "123", "(", "·"}
	return words[source.Uint(uint64(len(words)))]
}

// junk returns a run of tokens that rarely forms a valid operand.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the junk.
func (*Generator) junk(source tape.Source) string {
	pieces := []string{"(", ")", "[", "]", "$", "*", ".", "+", "-", "<<", "->", "@>", "1", "AX", "'x'", "\"s\"", "1.5", "#", "/", "%"}
	var builder strings.Builder
	for range 1 + safeconv.Uint64ToInt(source.Uint(4)) {
		builder.WriteString(pieces[source.Uint(uint64(len(pieces)))])
	}
	return builder.String()
}

// expression generates a constant expression from numpool edge values.
//
// Takes source (tape.Source) which supplies the choices.
// Takes depth (int) which limits nesting.
//
// Returns string which is the expression.
func (g *Generator) expression(source tape.Source, depth int) string {
	if depth > 2 || source.Bool(2, 3) {
		return g.number(source)
	}
	operators := []string{"+", "-", "*", "/", "%", "<<", ">>", "&", "|", "^"}
	left := g.expression(source, depth+1)
	right := g.expression(source, depth+1)
	switch source.Uint(3) {
	case 0:
		return "(" + left + operators[source.Uint(uint64(len(operators)))] + right + ")"
	case 1:
		return "-" + left
	default:
		return "~" + left
	}
}

// number returns an integer literal, often at a boundary.
//
// Takes source (tape.Source) which supplies the choices.
//
// Returns string which is the literal.
func (*Generator) number(source tape.Source) string {
	switch source.Uint(6) {
	case 0:
		return strconv.FormatInt(numpool.TieIntegers[source.Pool(len(numpool.TieIntegers))], 10)
	case 1:
		return "0x" + strconv.FormatUint(numpool.TieUnsigned[source.Pool(len(numpool.TieUnsigned))], 16)
	case 2:
		edges := []string{"0", "1", "31", "32", "63", "64", "0x7fffffffffffffff", "0x8000000000000000", "18446744073709551616", "'a'", "0b101", "0o17", "1_000"}
		return edges[source.Uint(uint64(len(edges)))]
	default:
		return strconv.FormatUint(source.Uint(100), 10)
	}
}
