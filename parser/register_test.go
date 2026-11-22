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

package parser_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/ast"
)

func TestRegisterOperandKinds(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name   string
		goarch string
		input  string
		kind   string
		text   string
	}{
		{name: "arm register shift", goarch: "arm", input: "MOVW R1<<3, R2", kind: "*ast.ShiftedRegister", text: "R1<<3"},
		{name: "arm numbered register shift", goarch: "arm", input: "MOVW R(1)<<1, R2", kind: "*ast.ShiftedRegister", text: "R(1)<<1"},
		{name: "arm numbered float register", goarch: "arm", input: "MOVW F(1), R2", kind: "*ast.Register", text: "F(1)"},
		{name: "arm register list range", goarch: "arm", input: "MOVM.IA [R0-R3], (R1)", kind: "*ast.RegisterList", text: "[R0-R3]"},
		{name: "arm reversed register list range", goarch: "arm", input: "MOVM.IA [R3-R0], (R1)", kind: "*ast.RegisterList", text: "[R3-R0]"},
		{name: "arm register list with g", goarch: "arm", input: "MOVM.IA [R0,g], (R1)", kind: "*ast.RegisterList", text: "[R0,g]"},
		{name: "arm scaled index", goarch: "arm", input: "MOVW (R1)(R2*2), R3", kind: "*ast.Memory", text: "(R1)(R2*2)"},
		{name: "arm64 parenthesised shift count", goarch: "arm64", input: "ADD R1<<(2+1), R2, R3", kind: "*ast.ShiftedRegister", text: "R1<<(2+1)"},
		{name: "arm64 extended index", goarch: "arm64", input: "MOVD (R1)(R2.SXTW<<3), R3", kind: "*ast.Memory", text: "(R1)(R2.SXTW<<3)"},
		{name: "arm64 shifted index", goarch: "arm64", input: "MOVD (R1)(R2<<3), R3", kind: "*ast.Memory", text: "(R1)(R2<<3)"},
		{name: "arm64 register list wraps", goarch: "arm64", input: "VLD1 (R0), [V31.B16, V0.B16]", kind: "*ast.Memory", text: "(R0)"},
		{name: "arm64 sve shifted index", goarch: "arm64", input: "ZLD1D (R6<<3)(R14), [Z0.D], P0.Z", kind: "*ast.Memory", text: "(R6<<3)(R14)"},
		{name: "arm64 sve vector length", goarch: "arm64", input: "ZLD1D (VL*2)(R0), [Z0.D], P0.Z", kind: "*ast.VectorLengthMultiple", text: "(VL*2)(R0)"},
		{name: "arm64 sve positive vector length", goarch: "arm64", input: "ZLD1D (+VL*3)(R0), [Z0.D], P0.Z", kind: "*ast.VectorLengthMultiple", text: "(+VL*3)(R0)"},
		{name: "ppc64 plus pair", goarch: "ppc64", input: "MOVD (R3+R4), R5", kind: "*ast.Memory", text: "(R3+R4)"},
		{name: "s390x scaled index", goarch: "s390x", input: "MOVD (R1)(R2*1), R3", kind: "*ast.Memory", text: "(R1)(R2*1)"},
		{name: "riscv64 special operand", goarch: "riscv64", input: "VSETVLI X10, E32, M1, TA, MA, X12", kind: "*ast.Register", text: "X10"},
		{name: "loong64 arrangement", goarch: "loong64", input: "XVADDW X1.W8, X2.W8, X3.W8", kind: "*ast.ExtendedRegister", text: "X1.W8"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome, operands := cleanOperands(t, testCase.goarch, testCase.input+"\n")
			assert.Equal(t, testCase.kind, fmt.Sprintf("%T", operands[0]))
			assert.Equal(t, testCase.text, outcome.text(operands[0]))
		})
	}
}

func TestARMRegisterList(t *testing.T) {
	t.Parallel()

	_, operands := cleanOperands(t, "arm", "MOVM.IA [R0,R2-R3,g], (R1)\n")
	list, ok := operands[0].(*ast.RegisterList)
	require.True(t, ok)
	require.Len(t, list.Items, 3)
	assert.Equal(t, "R0", list.Items[0].Low.Name)
	assert.Nil(t, list.Items[0].High)
	assert.Equal(t, "R2", list.Items[1].Low.Name)
	require.NotNil(t, list.Items[1].High)
	assert.Equal(t, "R3", list.Items[1].High.Name)
	assert.Equal(t, "g", list.Items[2].Low.Name)
	assert.Equal(t, ast.Range{Start: 10, End: 11}, list.Items[2].Low.Range)
}

func TestSVEMemoryOperands(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		base     string
		index    string
		baseArr  string
		indexArr string
		modifier string
		shift    int
		scalable bool
	}{
		{name: "vector index with modifier and shift", input: "(Z1.D.UXTW<<3)(R14)", base: "R14", index: "Z1", indexArr: "D", modifier: "UXTW", shift: 3, scalable: true},
		{name: "modifier only", input: "(Z1.UXTW)(R14)", base: "R14", index: "Z1", modifier: "UXTW", scalable: true},
		{name: "vector base", input: "(Z1.D)", base: "Z1", baseArr: "D"},
		{name: "vector base and index", input: "(Z1.D)(Z2.D)", base: "Z2", index: "Z1", baseArr: "D", indexArr: "D", scalable: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, operands := cleanOperands(t, "arm64", "ZLD1D "+testCase.input+", [Z0.D], P0.Z\n")
			memory := requireMemory(t, operands[0])
			require.NotNil(t, memory.Base)
			assert.Equal(t, testCase.base, memory.Base.Name)
			if testCase.index == "" {
				assert.Nil(t, memory.Index)
			} else {
				require.NotNil(t, memory.Index)
				assert.Equal(t, testCase.index, memory.Index.Name)
			}
			assert.Equal(t, testCase.baseArr, memory.BaseArrangement)
			assert.Equal(t, testCase.indexArr, memory.IndexArrangement)
			assert.Equal(t, testCase.modifier, memory.IndexModifier)
			assert.Equal(t, testCase.shift, memory.IndexShift)
			assert.Equal(t, testCase.scalable, memory.Scalable)
		})
	}
}

func TestRegisterErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		input   string
		message string
	}{
		{name: "arm shift count too large", goarch: "arm", input: "MOVW R1->32, R2", message: "register shift count too large: 32"},
		{name: "arm shift by non register", goarch: "arm", input: "MOVW R1>>x, R2", message: "expected register; found x"},
		{name: "arm shift by immediate", goarch: "arm", input: "MOVW R1>>$1, R2", message: "unexpected $ in register shift"},
		{name: "arm shifted register with prefix", goarch: "arm", input: "MOVW $R1<<1, R2", message: "prefix $ not allowed for shifted register: $R1"},
		{name: "arm shift base not a register", goarch: "arm", input: "MOVW R1<<1(x), R2", message: "expected register; found x"},
		{name: "arm duplicate list register", goarch: "arm", input: "MOVM.IA [R0,R0], (R1)", message: "register R0 already in list"},
		{name: "arm float register in list", goarch: "arm", input: "MOVM.IA [F0], (R1)", message: "expected g or R0 through R15; found F0"},
		{name: "arm unclosed list", goarch: "arm", input: "MOVM.IA [R0, (R1)", message: "expected g or R0 through R15; found ("},
		{name: "arm pair with prefix", goarch: "arm", input: "MOVW $(R1, R2), R3", message: "illegal address mode for register pair"},
		{name: "arm pseudo register in pair", goarch: "arm", input: "MOVW (SB, R1), R2", message: "cannot use pseudo-register in pair"},
		{name: "arm extension", goarch: "arm", input: "MOVW R1.X, R2", message: "expected end of operand, found ."},
		{name: "arm extended index", goarch: "arm", input: "MOVW R1, (R2)(R3<<2)", message: "register extension not supported on this architecture"},
		{name: "arm register number out of range", goarch: "arm", input: "MOVW R(16), R2", message: "illegal register R(0)"},
		{name: "arm register number overflow", goarch: "arm", input: "MOVW R(99999), R2", message: `parsing register list: strconv.ParseInt: parsing "99999": value out of range`},
		{name: "arm unclosed register number", goarch: "arm", input: "MOVW R(1, R2", message: "expected ')', found ,"},
		{name: "arm64 shift count too large", goarch: "arm64", input: "ADD R1<<64, R2, R3", message: "register shift count too large: 64"},
		{name: "arm64 shift by register", goarch: "arm64", input: "ADD R1<<x, R2, R3", message: "rhs of shift must be integer: x"},
		{name: "arm64 shift of stack pointer", goarch: "arm64", input: "ADD RSP<<1, R2, R3", message: "invalid register for shift operation"},
		{name: "arm64 extension amount overflow", goarch: "arm64", input: "ADD R1.UXTW<<99999, R2, R3", message: `parsing left shift amount: strconv.ParseInt: parsing "99999": value out of range`},
		{name: "arm64 lane overflow", goarch: "arm64", input: "VMOV V1.S[99999], R3", message: `parsing element index: strconv.ParseInt: parsing "99999": value out of range`},
		{name: "arm64 unknown extension", goarch: "arm64", input: "ADD R1.FOO, R2, R3", message: "unsupported general register extension type: FOO"},
		{name: "arm64 extension with prefix", goarch: "arm64", input: "ADD $R1.UXTW, R2, R3", message: "prefix $ not allowed for shifted register: $R1"},
		{name: "arm64 scaled index", goarch: "arm64", input: "MOVD (R1)(R2*4), R3", message: "arm64 doesn't support scaled register format"},
		{name: "arm64 bare scaled register", goarch: "arm64", input: "MOVD (R1*4), R3", message: "arm64 doesn't support scaled register format"},
		{name: "arm64 incontiguous list", goarch: "arm64", input: "VLD1 (R0), [V1.B16, V3.B16]", message: "incontiguous register in ARM64 register list: V3"},
		{name: "arm64 inconsistent list", goarch: "arm64", input: "VLD1 (R0), [V1.B16, V2.H8]", message: "inconsistent arrangement in ARM64 register list"},
		{name: "arm64 long list", goarch: "arm64", input: "VLD1 (R0), [V1.B16, V2.B16, V3.B16, V4.B16, V5.B16]", message: "invalid register numbers in ARM64 register list"},
		{name: "arm64 general register in list", goarch: "arm64", input: "VLD1 (R0), [R1.B16]", message: "invalid register in register list: R1"},
		{name: "arm64 list missing comma", goarch: "arm64", input: "VLD1 (R0), [V1.B16", message: "expected ',', found EOF"},
		{name: "arm64 list missing bracket", goarch: "arm64", input: "VLD1 (R0), [V1.B16,", message: "missing ']' in register list"},
		{name: "arm64 list bad arrangement", goarch: "arm64", input: "VLD1 (R0), [V1.Q9]", message: "invalid arrangement in ARM64 register list"},
		{name: "arm64 pair with prefix", goarch: "arm64", input: "LDP (R0), $(R1, R2)", message: "illegal address mode for register pair"},
		{name: "arm64 sve bad base", goarch: "arm64", input: "ZLD1D (Z1.D)(x), [Z0.D], P0.Z", message: "expected register; found x"},
		{name: "arm64 sve general base arrangement", goarch: "arm64", input: "ZLD1D (Z1.D.SXTW)(R14.D), [Z0.D], P0.Z", message: "arrangement not allowed for this register"},
		{name: "arm64 sve unknown modifier", goarch: "arm64", input: "ZLD1D (Z1.D.FOO)(R14), [Z0.D], P0.Z", message: "unknown modifier FOO"},
		{name: "arm64 sve unknown arrangement", goarch: "arm64", input: "ZLD1D (Z1.X)(R14), [Z0.D], P0.Z", message: "unknown arrangement X"},
		{name: "arm64 sve general register arrangement", goarch: "arm64", input: "ZLD1D (R1.D)(R14), [Z0.D], P0.Z", message: "arrangement not allowed for this register"},
		{name: "arm64 sve vector length alone", goarch: "arm64", input: "ZLD1D (VL*3), [Z0.D], P0.Z", message: "empty operand: cannot happen"},
		{name: "arm64 sve range high register", goarch: "arm64", input: "ZLD1D (R0), [Z0.D-V3.D], P0.Z", message: "invalid register in register range: V3"},
		{name: "arm64 sve range arrangement", goarch: "arm64", input: "ZLD1D (R0), [Z0.D-Z3.S], P0.Z", message: "inconsistent arrangement in ARM64 register list range"},
		{name: "arm64 predicate arrangement", goarch: "arm64", input: "ZLD1D (R0), [Z0.D], [P1, $2](P2.X)", message: "invalid P register arrangement: X"},
		{name: "arm64 predicate registers", goarch: "arm64", input: "ZLD1D (R0), [Z0.D], [P1, $2](X2.B)", message: "invalid registers in pregsel operand"},
		{name: "arm64 predicate without arrangement", goarch: "arm64", input: "ZLD1D (R0), [Z0.D], [P1, $2](P2)", message: "invalid P register arrangement: "},
		{name: "arm64 predicate trailing text", goarch: "arm64", input: "ZLD1D (R0), [Z0.D], [P1, $2](P2.B)x", message: "expected end of operand, found x"},
		{name: "ppc64 pair with prefix", goarch: "ppc64", input: "MOVD $(R3+R4), R5", message: "illegal address mode for register+register"},
		{name: "ppc64 scaled index", goarch: "ppc64", input: "MOVD (R3)(R4*2), R5", message: "ppc64 doesn't support scaled register format"},
		{name: "ppc64 pair with symbol", goarch: "ppc64", input: "MOVD (R3+x), R5", message: "expected register; found x"},
		{name: "amd64 list end", goarch: "amd64", input: "VADDPD Z0, [", message: "register list: expected ']', found EOF"},
		{name: "amd64 list low register", goarch: "amd64", input: "VADDPD [Q1-Z3], Z0", message: "register list: bad low register in `[Q1`"},
		{name: "amd64 list separator", goarch: "amd64", input: "VADDPD [Z1+Z3], Z0", message: "register list: expected '-' after `[Z1`, found '+'"},
		{name: "amd64 list high register", goarch: "amd64", input: "VADDPD [Z1-Q3], Z0", message: "register list: bad high register in `[Z1-Q3`"},
		{name: "amd64 list close", goarch: "amd64", input: "VADDPD [Z1-Z3, Z0", message: "register list: expected ']' after `[Z1-Z3`, found ','"},
		{name: "amd64 list extra register", goarch: "amd64", input: "VADDPD [Z1-Z3 Z4], Z0", message: "register list: expected ']' after `[Z1-Z3`, found identifier"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, testCase.goarch, testCase.input+"\n")
			assert.Equal(t, []string{testCase.message}, outcome.messages())
		})
	}
}
