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

package printer_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/printer"
)

var noRange = ast.Range{Start: 0, End: 0}

func tablesFor(t *testing.T, goarch string) *arch.Tables {
	t.Helper()
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	return architecture.Rules().Tables
}

func registerOf(t *testing.T, tables *arch.Tables, name string) ast.RegisterReference {
	t.Helper()
	number, ok := tables.Registers[name]
	require.True(t, ok, "no register %s", name)
	return ast.RegisterReference{Name: name, Range: noRange, Number: -1, Register: number}
}

func registerPointer(t *testing.T, tables *arch.Tables, name string) *ast.RegisterReference {
	t.Helper()
	reference := registerOf(t, tables, name)
	return &reference
}

func emptyMemory() *ast.Memory {
	return &ast.Memory{
		Symbol:           nil,
		Offset:           nil,
		Base:             nil,
		Index:            nil,
		Pseudo:           "",
		BaseArrangement:  "",
		IndexExtension:   "",
		IndexArrangement: "",
		IndexModifier:    "",
		Range:            noRange,
		OffsetValue:      0,
		Scale:            0,
		IndexShift:       0,
		Prefix:           0,
		Scalable:         false,
	}
}

func extendedRegister(reference ast.RegisterReference, extension string) *ast.ExtendedRegister {
	return &ast.ExtendedRegister{
		Extension: extension,
		Register:  reference,
		Range:     noRange,
		Shift:     0,
		Index:     0,
		HasShift:  false,
		HasIndex:  false,
	}
}

func listItem(low ast.RegisterReference, high *ast.RegisterReference, arrangement string) ast.RegisterListItem {
	return ast.RegisterListItem{Arrangement: arrangement, HighArrangement: "", High: high, Low: low}
}

func registerList(items ...ast.RegisterListItem) *ast.RegisterList {
	return &ast.RegisterList{Items: items, Range: noRange}
}

func TestGoDebugParsedOperands(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		goarch   string
		source   string
		expected []string
	}{
		{name: "negative immediate", goarch: "amd64", source: "MOVQ $-5, AX\n", expected: []string{"$-5", "AX"}},
		{name: "character immediate", goarch: "amd64", source: "MOVQ $'a', AX\n", expected: []string{"$97", "AX"}},
		{name: "immediate wraps to signed", goarch: "amd64", source: "MOVQ $0xffffffffffffffff, AX\n", expected: []string{"$-1", "AX"}},
		{name: "bare constant", goarch: "amd64", source: "MOVQ 16, AX\n", expected: []string{"16", "AX"}},
		{name: "indirect register", goarch: "amd64", source: "CALL *AX\n", expected: []string{"AX"}},
		{name: "indirect symbol", goarch: "amd64", source: "JMP *x(SB)\n", expected: []string{"*x(SB)"}},
		{name: "register indirect", goarch: "amd64", source: "MOVQ (AX), BX\n", expected: []string{"(AX)", "BX"}},
		{name: "zero offset is dropped", goarch: "amd64", source: "MOVQ 0(AX), BX\n", expected: []string{"(AX)", "BX"}},
		{name: "offset expression", goarch: "amd64", source: "MOVQ (8*4)(BX), AX\n", expected: []string{"32(BX)", "AX"}},
		{name: "global symbol", goarch: "amd64", source: "MOVQ x(SB), AX\n", expected: []string{"x(SB)", "AX"}},
		{name: "static symbol", goarch: "amd64", source: "MOVQ x<>(SB), AX\n", expected: []string{"x<>(SB)", "AX"}},
		{name: "symbol address", goarch: "amd64", source: "MOVQ $x(SB), AX\n", expected: []string{"$x(SB)", "AX"}},
		{name: "package symbol with offset", goarch: "amd64", source: "MOVQ ·x+8(SB), AX\n", expected: []string{"example.com/p.x+8(SB)", "AX"}},
		{name: "local variable", goarch: "amd64", source: "MOVQ x-8(SP), AX\n", expected: []string{"x-8(SP)", "AX"}},
		{name: "local variable address", goarch: "amd64", source: "MOVQ $x-8(SP), AX\n", expected: []string{"$x-8(SP)", "AX"}},
		{name: "hardware stack pointer", goarch: "amd64", source: "MOVQ 8(SP), AX\n", expected: []string{"8(SP)", "AX"}},
		{name: "argument with zero offset", goarch: "amd64", source: "MOVQ x+0(FP), AX\n", expected: []string{"x(FP)", "AX"}},
		{name: "scaled index on stack pointer", goarch: "amd64", source: "MOVQ -8(SP)(AX*1), BX\n", expected: []string{"-8(SP)(AX*1)", "BX"}},
		{name: "scaled index on symbol", goarch: "amd64", source: "MOVQ x+8(SB)(AX*8), BX\n", expected: []string{"x+8(SB)(AX*8)", "BX"}},
		{name: "pc relative symbol", goarch: "amd64", source: "CALL foo(PC)\n", expected: []string{"foo(SB)"}},
		{name: "negative float", goarch: "amd64", source: "MOVQ $-1.5, X0\n", expected: []string{"$(-1.5)", "X0"}},
		{name: "large float", goarch: "amd64", source: "MOVQ $1e300, X0\n", expected: []string{"$(1.0000000000000001e+300)", "X0"}},
		{name: "text with arguments", goarch: "amd64", source: "TEXT f(SB), 0, $16-8\n", expected: []string{"f(SB)", "0", "$16-8"}},
		{name: "text without arguments", goarch: "amd64", source: "TEXT h(SB), 0, $16\n", expected: []string{"h(SB)", "0", "$16"}},
		{name: "globl", goarch: "amd64", source: "GLOBL x<>(SB), 8, $16\n", expected: []string{"x<>(SB)", "8", "$16"}},
		{name: "386 scaled index", goarch: "386", source: "MOVL (AX)(BX*2), CX\n", expected: []string{"(AX)(BX*2)", "CX"}},
		{name: "arm left shift", goarch: "arm", source: "MOVW R1<<3, R2\n", expected: []string{"R1<<3", "R2"}},
		{name: "arm right shift by register", goarch: "arm", source: "MOVW R1>>R2, R3\n", expected: []string{"R1>>R2", "R3"}},
		{name: "arm rotate", goarch: "arm", source: "MOVW R1@>4, R2\n", expected: []string{"R1@>4", "R2"}},
		{name: "arm arithmetic shift", goarch: "arm", source: "MOVW R1->4, R2\n", expected: []string{"R1->4", "R2"}},
		{name: "arm shift with base", goarch: "arm", source: "MOVW R2<<2(R3), R4\n", expected: []string{"R2<<2(R3)", "R4"}},
		{name: "arm descending list", goarch: "arm", source: "MOVM.IA [R3-R0], (R1)\n", expected: []string{"[R0,R1,R2,R3]", "(R1)"}},
		{name: "arm g list", goarch: "arm", source: "MOVM.IA [g], (R1)\n", expected: []string{"[g]", "(R1)"}},
		{name: "arm full list", goarch: "arm", source: "MOVM.IA [R0-R15], (R1)\n", expected: []string{"[R0,R1,R2,R3,R4,R5,R6,R7,R8,R9,g,R11,R12,R13,R14,R15]", "(R1)"}},
		{name: "arm unscaled index", goarch: "arm", source: "MOVW (R1)(R2), R3\n", expected: []string{"(R1)(R2)", "R3"}},
		{name: "arm g register", goarch: "arm", source: "MOVW g, R1\n", expected: []string{"g", "R1"}},
		{name: "arm64 sign extension", goarch: "arm64", source: "ADD R1.SXTX, R2, R3\n", expected: []string{"R1.SXTX", "R2", "R3"}},
		{name: "arm64 g extension", goarch: "arm64", source: "ADD g.UXTW, R2, R3\n", expected: []string{"R28.UXTW", "R2", "R3"}},
		{name: "arm64 extension with shift", goarch: "arm64", source: "ADD R1.UXTB<<1, R2\n", expected: []string{"R1.UXTB<<1", "R2"}},
		{name: "arm64 extended index with shift", goarch: "arm64", source: "MOVD (R1)(R2.UXTW<<3), R3\n", expected: []string{"(R1)(R2.UXTW<<3)", "R3"}},
		{name: "arm64 shifted index", goarch: "arm64", source: "MOVD (R1)(R2<<3), R3\n", expected: []string{"(R1)(R2<<3)", "R3"}},
		{name: "arm64 extended index", goarch: "arm64", source: "MOVD (R1)(R2.SXTW), R3\n", expected: []string{"(R1)(R2.SXTW)", "R3"}},
		{name: "arm64 g base", goarch: "arm64", source: "MOVD (g)(R2.SXTW), R3\n", expected: []string{"(g)(R2.SXTW)", "R3"}},
		{name: "arm64 unscaled index", goarch: "arm64", source: "MOVD (R1)(R2), R3\n", expected: []string{"(R1)(R2)", "R3"}},
		{name: "arm64 three register list", goarch: "arm64", source: "VLD1 (R0), [V1.B16, V2.B16, V3.B16]\n", expected: []string{"(R0)", "[V1.B16,V2.B16,V3.B16]"}},
		{name: "arm64 list wraps at V31", goarch: "arm64", source: "VLD1 (R0), [V31.B16, V0.B16]\n", expected: []string{"(R0)", "[V31.B16,V0.B16]"}},
		{name: "arm64 lane source", goarch: "arm64", source: "VMOV V1.B[3], R1\n", expected: []string{"V1.B[3]", "R1"}},
		{name: "arm64 lane destination", goarch: "arm64", source: "VMOV R1, V2.D[1]\n", expected: []string{"R1", "V2.D[1]"}},
		{name: "arm64 element without lane", goarch: "arm64", source: "VMOV V1.B, R1\n", expected: []string{"NONE", "R1"}},
		{name: "arm64 sve indexed element", goarch: "arm64", source: "ZFMLA Z5.D[0], Z15.D, Z6.D\n", expected: []string{"Z5.D[0]", "Z15.D", "Z6.D"}},
		{name: "arm64 sve bare index", goarch: "arm64", source: "ZPMOV Z27[1], P13.S\n", expected: []string{"Z27[1]", "P13.S"}},
		{name: "arm64 predicate as counter", goarch: "arm64", source: "PPEXT PN11[1], P13.S\n", expected: []string{"PN11[1]", "P13.S"}},
		{name: "arm64 predicate counter arrangement", goarch: "arm64", source: "PPTRUE PN14.S\n", expected: []string{"PN14.S"}},
		{name: "arm64 predicate list", goarch: "arm64", source: "PPEXT PN11[1], [P13.S, P14.S]\n", expected: []string{"PN11[1]", "[P13.S,P14.S]"}},
		{name: "arm64 sve vector index with modifier", goarch: "arm64", source: "ZADR (Z7.D.UXTW<<2)(Z6.D), Z23.D\n", expected: []string{"(Z7.D.UXTW<<2)(Z6.D)", "Z23.D"}},
		{name: "arm64 sve vector index", goarch: "arm64", source: "ZADR (Z16.S)(Z12.S), Z13.S\n", expected: []string{"(Z16.S)(Z12.S)", "Z13.S"}},
		{name: "arm64 sve scalar base", goarch: "arm64", source: "ZLD1B (Z10.D)(R19), P3.Z, [Z15.D]\n", expected: []string{"(Z10.D)(R19)", "P3.Z", "[Z15.D]"}},
		{name: "arm64 sve vector index on scalar", goarch: "arm64", source: "ZLD1Q (R6)(Z7.D), P4.Z, [Z13.Q]\n", expected: []string{"(R6)(Z7.D)", "P4.Z", "[Z13.Q]"}},
		{name: "arm64 sve modifier without shift", goarch: "arm64", source: "ZLD1W (Z4.S.UXTW)(R3), P3.Z, [Z4.S]\n", expected: []string{"(Z4.S.UXTW)(R3)", "P3.Z", "[Z4.S]"}},
		{name: "arm64 sve shifted scalar index", goarch: "arm64", source: "ZST1D [Z8.D], P3, (R6<<3)(RSP)\n", expected: []string{"[Z8.D]", "P3", "(R6<<3)(RSP)"}},
		{name: "arm64 sve vector base only", goarch: "arm64", source: "ZLD1D (Z2.D), P1.Z, [Z3.D]\n", expected: []string{"(Z2.D)", "P1.Z", "[Z3.D]"}},
		{name: "arm64 z base in plain memory", goarch: "arm64", source: "MOVD (Z1.D)(R2), R3\n", expected: []string{"(Z1.D)(R2)", "R3"}},
		{name: "arm64 vector length", goarch: "arm64", source: "ZSTR Z0, (VL*0)(R27)\n", expected: []string{"Z0", "(VL*0)(R27)"}},
		{name: "arm64 negative vector length", goarch: "arm64", source: "PLDR (-VL*2)(RSP), P5\n", expected: []string{"(-VL*2)(RSP)", "P5"}},
		{name: "arm64 vector length with special", goarch: "arm64", source: "PPRFB (VL*1)(RSP), P3, PSTL3KEEP\n", expected: []string{"(VL*1)(RSP)", "P3", "PSTL3KEEP"}},
		{name: "arm64 lookup list", goarch: "arm64", source: "ZLUTI4 Z6[3], [Z23.H, Z24.H], Z13.H\n", expected: []string{"Z6[3]", "[Z23.H,Z24.H]", "Z13.H"}},
		{name: "arm64 zero register", goarch: "arm64", source: "MOVD ZR, R1\n", expected: []string{"ZR", "R1"}},
		{name: "arm64 pair with g", goarch: "arm64", source: "LDP (RSP), (g, ZR)\n", expected: []string{"(RSP)", "(g, ZR)"}},
		{name: "loong64 lane", goarch: "loong64", source: "VMOVQ V1.B[3], R4\n", expected: []string{"V1.B[3]", "R4"}},
		{name: "loong64 lsx arrangement", goarch: "loong64", source: "VADDB V1.B16, V2.B16, V3.B16\n", expected: []string{"V1.B16", "V2.B16", "V3.B16"}},
		{name: "loong64 lasx lane", goarch: "loong64", source: "XVMOVQ X1.W[2], R4\n", expected: []string{"X1.W[2]", "R4"}},
		{name: "ppc64 symbol", goarch: "ppc64", source: "MOVD x+8(SB), R3\n", expected: []string{"x+8(SB)", "R3"}},
		{name: "s390x storage to storage", goarch: "s390x", source: "MVC $8, (R1), (R2)\n", expected: []string{"$8", "(R1)", "(R2)"}},
		{name: "mips registers", goarch: "mips", source: "MOVW R1, R2\n", expected: []string{"R1", "R2"}},
		{name: "riscv64 registers", goarch: "riscv64", source: "MOV X5, X6\n", expected: []string{"X5", "X6"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			file, err := asmast.ParseFile(t.Context(), "operand.s", []byte(testCase.source), asmast.WithGOARCH(testCase.goarch), asmast.WithPackagePath("example.com/p"))
			require.NoError(t, err)
			require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
			tables := tablesFor(t, testCase.goarch)
			var rendered []string
			for _, statement := range file.Statements {
				for _, operand := range ast.OperandsOf(statement) {
					text, renderError := printer.GoDebug(tables, operand)
					require.NoError(t, renderError)
					rendered = append(rendered, text)
				}
			}
			assert.Equal(t, testCase.expected, rendered)
		})
	}
}

func TestGoDebugConstructedOperands(t *testing.T) {
	t.Parallel()

	amd64 := tablesFor(t, "amd64")
	arm := tablesFor(t, "arm")
	arm64 := tablesFor(t, "arm64")
	ppc64 := tablesFor(t, "ppc64")
	empty := ast.Range{Start: 0, End: 0}

	symbolMemory := emptyMemory()
	symbolMemory.Pseudo = "SB"
	symbolMemory.OffsetValue = 8
	symbolOnStatic := emptyMemory()
	symbolOnStatic.Pseudo = "SB"
	symbolOnStatic.Symbol = &ast.Symbol{Name: "table", Qualified: "table", ABI: "", Range: empty, Static: true}
	symbolOnStatic.OffsetValue = 8
	staticOnFrame := emptyMemory()
	staticOnFrame.Pseudo = "FP"
	staticOnFrame.Symbol = &ast.Symbol{Name: "x", Qualified: "x", ABI: "", Range: empty, Static: true}
	staticOnFrame.OffsetValue = 8
	symbolOnRegister := emptyMemory()
	symbolOnRegister.Pseudo = "SB"
	symbolOnRegister.Symbol = &ast.Symbol{Name: "x", Qualified: "x", ABI: "", Range: empty, Static: false}
	symbolOnRegister.Base = registerPointer(t, amd64, "AX")
	symbolOnRegister.OffsetValue = -4
	indirectWithBase := emptyMemory()
	indirectWithBase.Prefix = '*'
	indirectWithBase.Base = registerPointer(t, amd64, "AX")
	indexWithoutBase := emptyMemory()
	indexWithoutBase.Index = registerPointer(t, amd64, "BX")
	indexWithoutBase.Scale = 4
	indexWithoutBase.OffsetValue = 16
	gShiftedIndex := emptyMemory()
	gShiftedIndex.Base = registerPointer(t, arm64, "R1")
	gShiftedIndex.Index = registerPointer(t, arm64, "g")
	gShiftedIndex.IndexExtension = "LSL"
	gShiftedIndex.IndexShift = 3
	zeroShiftedIndex := emptyMemory()
	zeroShiftedIndex.Base = registerPointer(t, arm64, "R1")
	zeroShiftedIndex.Index = registerPointer(t, arm64, "ZR")
	zeroShiftedIndex.IndexExtension = "LSL"
	zeroShiftedIndex.IndexShift = 2
	sveBaseAddress := emptyMemory()
	sveBaseAddress.Prefix = '$'
	sveBaseAddress.Base = registerPointer(t, arm64, "R1")
	sveBaseAddress.Index = registerPointer(t, arm64, "Z2")
	arrangedBase := emptyMemory()
	arrangedBase.Base = registerPointer(t, arm64, "Z3")
	arrangedBase.BaseArrangement = "D"
	arrangedBase.OffsetValue = 16

	predicateWithoutArrangement := extendedRegister(registerOf(t, arm64, "P3"), "")
	predicateWithoutArrangement.Index = 2
	zeroArrangement := extendedRegister(registerOf(t, arm64, "Z4"), "B")
	zeroArrangement.Index = 7
	zeroArrangement.HasIndex = true

	testCases := []struct {
		name     string
		tables   *arch.Tables
		operand  ast.Operand
		expected string
	}{
		{name: "nil operand", tables: amd64, operand: nil, expected: "?"},
		{name: "bad operand", tables: amd64, operand: &ast.BadOperand{Range: empty}, expected: "?"},
		{name: "data address", tables: amd64, operand: &ast.DataAddress{Memory: symbolOnStatic, Range: empty, Size: 8}, expected: "table<>+8(SB)/8"},
		{name: "data address without memory", tables: amd64, operand: &ast.DataAddress{Memory: nil, Range: empty, Size: 8}, expected: "?"},
		{name: "register zero", tables: amd64, operand: &ast.Register{RegisterReference: numberedRegister(0), Prefix: 0}, expected: "NONE"},
		{name: "unknown register number", tables: amd64, operand: &ast.Register{RegisterReference: numberedRegister(32000), Prefix: 0}, expected: "R???32000"},
		{name: "indirect immediate", tables: amd64, operand: &ast.Immediate{Expression: nil, Range: empty, Value: 5, Prefix: '*'}, expected: "*5"},
		{name: "bare immediate", tables: amd64, operand: &ast.Immediate{Expression: nil, Range: empty, Value: 7, Prefix: 0}, expected: "7"},
		{name: "integral float", tables: amd64, operand: &ast.FloatImmediate{Expression: nil, Range: empty, Value: 2}, expected: "$(2.0)"},
		{name: "string with quote", tables: amd64, operand: &ast.StringImmediate{Literal: "", Value: "a\"b", Range: empty}, expected: "$\"a\\\"b\""},
		{name: "label offset", tables: amd64, operand: &ast.LabelReference{Offset: nil, Name: "loop", Range: empty, OffsetValue: 12}, expected: "12"},
		{name: "backward branch", tables: amd64, operand: &ast.BranchOffset{Offset: nil, Range: empty, OffsetValue: -3}, expected: "-3(PC)"},
		{name: "special operand", tables: arm64, operand: &ast.SpecialOperand{Name: "pldl1keep", Canonical: "PLDL1KEEP", Range: empty}, expected: "PLDL1KEEP"},
		{name: "frame with zero arguments", tables: amd64, operand: &ast.FrameSize{Range: empty, Frame: 8, Arguments: 0}, expected: "$8-0"},
		{name: "frame with unknown arguments", tables: amd64, operand: &ast.FrameSize{Range: empty, Frame: 8, Arguments: ast.ArgumentSizeUnknown}, expected: "$8"},
		{name: "offset from static base keeps its sign", tables: amd64, operand: symbolMemory, expected: "+8(SB)"},
		{name: "static marker only on SB", tables: amd64, operand: staticOnFrame, expected: "x+8(FP)"},
		{name: "symbol on a register", tables: amd64, operand: symbolOnRegister, expected: "x-4(AX)"},
		{name: "star dropped with a base", tables: amd64, operand: indirectWithBase, expected: "(AX)"},
		{name: "index without base", tables: amd64, operand: indexWithoutBase, expected: "16(BX*4)"},
		{name: "arm64 g as shifted index", tables: arm64, operand: gShiftedIndex, expected: "(R1)(R28<<3)"},
		{name: "arm64 zero register as shifted index", tables: arm64, operand: zeroShiftedIndex, expected: "(R1)(R31<<2)"},
		{name: "arm64 address with z index stays plain", tables: arm64, operand: sveBaseAddress, expected: "$(R1)(Z2)"},
		{name: "arm64 arranged base with offset", tables: arm64, operand: arrangedBase, expected: "16(Z3.D)"},
		{name: "arm64 predicate with index", tables: arm64, operand: predicateWithoutArrangement, expected: "P3[2]"},
		{name: "arm64 z arrangement with index", tables: arm64, operand: zeroArrangement, expected: "Z4.B[7]"},
		{
			name:   "arm64 predicate select",
			tables: arm64,
			operand: &ast.PredicateSelect{
				Arrangement: "S",
				Select:      registerOf(t, arm64, "R12"),
				Predicate:   registerOf(t, arm64, "P3"),
				Range:       empty,
				Index:       1,
			},
			expected: "[R12,$1](P3.S)",
		},
		{
			name:     "arm64 vector length on a register",
			tables:   arm64,
			operand:  &ast.VectorLengthMultiple{Operand: &ast.Register{RegisterReference: registerOf(t, arm64, "R27"), Prefix: 0}, Range: empty, Multiplier: 3},
			expected: "(VL*3)(R27)",
		},
		{name: "arm64 register range", tables: arm64, operand: registerList(listItem(registerOf(t, arm64, "V1"), registerPointer(t, arm64, "V4"), "B16")), expected: "[V1.B16-V4.B16]"},
		{name: "arm64 empty list", tables: arm64, operand: registerList(), expected: "[]"},
		{name: "arm empty list", tables: arm, operand: registerList(), expected: "]"},
		{name: "amd64 list of two", tables: amd64, operand: registerList(listItem(registerOf(t, amd64, "X1"), nil, ""), listItem(registerOf(t, amd64, "X2"), nil, "")), expected: "?"},
		{name: "amd64 single register list", tables: amd64, operand: registerList(listItem(registerOf(t, amd64, "X1"), nil, "")), expected: "?"},
		{name: "ppc64 list", tables: ppc64, operand: registerList(listItem(registerOf(t, ppc64, "R1"), nil, "")), expected: "?"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			rendered, err := printer.GoDebug(testCase.tables, testCase.operand)
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, rendered)
		})
	}
}

func TestGoDebugMissingConstants(t *testing.T) {
	t.Parallel()

	arm64 := tablesFor(t, "arm64")
	vector := extendedRegister(registerOf(t, arm64, "V1"), "S4")

	rendered, err := printer.GoDebug(tablesFor(t, "amd64"), vector)
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.Contains(t, err.Error(), "REG_V0", "the first failed lookup is reported")
	assert.NotEmpty(t, rendered)

	withoutZ := arm64.Clone()
	delete(withoutZ.Constants, "REG_Z0")
	memory := emptyMemory()
	memory.Base = registerPointer(t, arm64, "R1")
	memory.Index = registerPointer(t, arm64, "R2")
	_, err = printer.GoDebug(withoutZ, memory)
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.Contains(t, err.Error(), "REG_Z0")

	rendered, err = printer.GoDebug(arm64, memory)
	require.NoError(t, err)
	assert.Equal(t, "(R1)(R2)", rendered)
}

func TestFormatFloat(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		value    float64
	}{
		{name: "integer", value: 1, expected: "1.0"},
		{name: "fraction", value: 1.5, expected: "1.5"},
		{name: "negative integer", value: -3, expected: "-3.0"},
		{name: "zero", value: 0, expected: "0.0"},
		{name: "exponent", value: 1e300, expected: "1.0000000000000001e+300"},
		{name: "small", value: 1e-10, expected: "1e-10"},
		{name: "tenth", value: 0.1, expected: "0.10000000000000001"},
		{name: "nan", value: math.NaN(), expected: "NaN"},
		{name: "pos inf", value: math.Inf(1), expected: "+Inf"},
		{name: "neg inf", value: math.Inf(-1), expected: "-Inf"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, printer.FormatFloat(testCase.value))
		})
	}
}

func TestGoDebugSafetyAndEdgeCases(t *testing.T) {
	t.Parallel()

	_, err := printer.GoDebug(nil, nil)
	require.ErrorIs(t, err, printer.ErrNilTables)

	arm64 := tablesFor(t, "arm64")
	p15 := registerOf(t, arm64, "P15")
	p0 := registerOf(t, arm64, "P0")
	rendered, err := printer.GoDebug(arm64, &ast.RegisterList{
		Items: []ast.RegisterListItem{
			{Arrangement: "B", HighArrangement: "", High: nil, Low: p15},
			{Arrangement: "B", HighArrangement: "", High: nil, Low: p0},
		},
		Range: noRange,
	})
	require.NoError(t, err)
	assert.Equal(t, "[P15.B,P0.B]", rendered)

	rendered, err = printer.GoDebug(arm64, &ast.VectorLengthMultiple{
		Operand:    &ast.Register{RegisterReference: registerOf(t, arm64, "R0"), Prefix: 0},
		Range:      noRange,
		Multiplier: math.MinInt64,
	})
	require.NoError(t, err)
	assert.Equal(t, "(-VL*9223372036854775808)(R0)", rendered)

	rendered, err = printer.GoDebug(arm64, &ast.RegisterList{
		Items: []ast.RegisterListItem{{Arrangement: "B", HighArrangement: "", High: nil, Low: numberedRegister(0)}},
		Range: noRange,
	})
	require.NoError(t, err)
	assert.Equal(t, "?", rendered)

	scalableNilBase := emptyMemory()
	scalableNilBase.Scalable = true
	rendered, err = printer.GoDebug(arm64, scalableNilBase)
	require.NoError(t, err)
	assert.Equal(t, "(NONE)", rendered)
}

func TestGoDebugRendersTypedNilOperandsLikeNil(t *testing.T) {
	t.Parallel()

	amd64 := tablesFor(t, "amd64")
	for _, operand := range []ast.Operand{(*ast.Register)(nil), (*ast.Memory)(nil)} {
		rendered, err := printer.GoDebug(amd64, operand)
		require.NoError(t, err)
		assert.Equal(t, "?", rendered, "a typed nil renders like a nil operand")
	}
}

func numberedRegister(number int16) ast.RegisterReference {
	return ast.RegisterReference{Name: "", Range: noRange, Number: -1, Register: number}
}

func tables(t *testing.T) *arch.Tables {
	t.Helper()
	architecture, err := architectures.New("amd64")
	require.NoError(t, err)
	return architecture.Rules().Tables
}
