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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/parser"
)

func reference(t *testing.T, goarch, name string, at int) *ast.RegisterReference {
	t.Helper()
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	register, ok := architecture.Rules().Tables.Registers[name]
	require.True(t, ok, "unknown register %s", name)
	return &ast.RegisterReference{Name: name, Start: at, End: at + 1, Number: -1, Register: register}
}

func TestAMD64MemoryOperands(t *testing.T) {
	t.Parallel()

	outcome, operands := cleanOperands(t, "amd64", "MOVQ 8(SI)(BX*8), AX\n")
	expected := &ast.Memory{
		Symbol:           nil,
		Offset:           literal("8", 1, 8),
		Base:             reference(t, "amd64", "SI", 3),
		Index:            reference(t, "amd64", "BX", 6),
		Pseudo:           "",
		BaseArrangement:  "",
		IndexExtension:   "",
		IndexArrangement: "",
		IndexModifier:    "",
		Start:            1, End: 10,
		OffsetValue: 8,
		Scale:       8,
		IndexShift:  0,
		Prefix:      0,
		Scalable:    false,
	}
	assert.Equal(t, expected, operands[0])
	assert.Equal(t, "8(SI)(BX*8)", outcome.text(operands[0]))
	register, ok := operands[1].(*ast.Register)
	require.True(t, ok)
	assert.Equal(t, *reference(t, "amd64", "AX", 11), register.RegisterReference)
}

func TestAMD64OperandShapes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		check  func(t *testing.T, operand ast.Operand)
		name   string
		input  string
		number int
	}{
		{
			name:  "bare scaled index moves the base to the index",
			input: "MOVQ (AX*2), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Nil(t, memory.Base)
				require.NotNil(t, memory.Index)
				assert.Equal(t, "AX", memory.Index.Name)
				assert.Equal(t, 2, memory.Scale)
			},
		},
		{
			name:  "unscaled index",
			input: "MOVQ (AX)(BX), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, "AX", memory.Base.Name)
				assert.Equal(t, "BX", memory.Index.Name)
				assert.Equal(t, 0, memory.Scale)
			},
		},
		{
			name:  "parameter with index",
			input: "MOVQ x+0(FP)(AX*1), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, "FP", memory.Pseudo)
				assert.Equal(t, "x", memory.Symbol.Name)
				assert.Equal(t, "AX", memory.Index.Name)
				assert.Equal(t, 1, memory.Scale)
			},
		},
		{
			name:  "static symbol with offset",
			input: "MOVQ x<>+4(SB), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				expected := &ast.Symbol{Name: "x", Qualified: "x", ABI: "", Start: 1, End: 4, Static: true}
				assert.Equal(t, expected, memory.Symbol)
				assert.Equal(t, int64(4), memory.OffsetValue)
				assert.Equal(t, "SB", memory.Pseudo)
			},
		},
		{
			name:  "address of a symbol",
			input: "LEAQ $x<>(SB), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, '$', memory.Prefix)
				assert.True(t, memory.Symbol.Static)
			},
		},
		{
			name:  "indirect symbol",
			input: "CALL *x(SB)\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, '*', memory.Prefix)
			},
		},
		{
			name:  "indirect register",
			input: "CALL *AX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				register, ok := operand.(*ast.Register)
				require.True(t, ok, "found %T", operand)
				assert.Equal(t, '*', register.Prefix)
				assert.Equal(t, "AX", register.Name)
			},
		},
		{
			name:  "automatic variable",
			input: "MOVQ x-8(SP), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, "SP", memory.Pseudo)
				assert.Equal(t, int64(-8), memory.OffsetValue)
			},
		},
		{
			name:  "package qualified symbol",
			input: "CALL ·f(SB)\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, ".f", memory.Symbol.Name)
				assert.Equal(t, "example.com/p.f", memory.Symbol.Qualified)
			},
		},
		{
			name:  "absolute address",
			input: "MOVQ 16, CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				immediate, ok := operand.(*ast.Immediate)
				require.True(t, ok, "found %T", operand)
				assert.Equal(t, uint64(16), immediate.Value)
				assert.Equal(t, rune(0), immediate.Prefix)
			},
		},
		{
			name:  "indirect constant",
			input: "CALL *16\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				immediate, ok := operand.(*ast.Immediate)
				require.True(t, ok, "found %T", operand)
				assert.Equal(t, '*', immediate.Prefix)
			},
		},
		{
			name:  "string immediate",
			input: "MOVQ $\"ab\", CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				expected := &ast.StringImmediate{Literal: `"ab"`, Value: "ab", Start: 1, End: 3}
				assert.Equal(t, expected, operand)
			},
		},
		{
			name:  "parenthesised constant offset",
			input: "MOVQ (8)(AX), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				memory := requireMemory(t, operand)
				assert.Equal(t, int64(8), memory.OffsetValue)
				assert.Equal(t, "AX", memory.Base.Name)
			},
		},
		{
			name:  "program counter base is a branch offset",
			input: "MOVQ (PC), CX\n",
			check: func(t *testing.T, operand ast.Operand) {
				t.Helper()
				expected := &ast.BranchOffset{Offset: nil, Start: 1, End: 4, OffsetValue: 0}
				assert.Equal(t, expected, operand)
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, operands := cleanOperands(t, "amd64", testCase.input)
			testCase.check(t, operands[testCase.number])
		})
	}
}

func requireMemory(t *testing.T, operand ast.Operand) *ast.Memory {
	t.Helper()
	memory, ok := operand.(*ast.Memory)
	require.True(t, ok, "expected memory, found %T", operand)
	return memory
}

func TestOperandErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		goarch  string
		input   string
		message string
	}{
		{name: "register with immediate prefix", goarch: "amd64", input: "MOVQ $AX, BX", message: "prefix $ not allowed for register: $AX"},
		{name: "bad scale", goarch: "amd64", input: "MOVQ (AX)(BX*3), CX", message: "bad scale: 3"},
		{name: "comma pair unsupported", goarch: "amd64", input: "MOVQ (AX, BX), CX", message: "(register,register) not supported on this architecture"},
		{name: "plus pair unsupported", goarch: "amd64", input: "MOVQ (AX+BX), CX", message: "(register+register) not supported on this architecture"},
		{name: "colon pair indirect", goarch: "amd64", input: "MOVQ (AX:BX), CX", message: "indirect through register pair"},
		{name: "two register index", goarch: "amd64", input: "MOVQ (AX)(BX:CX), CX", message: "unimplemented two-register form"},
		{name: "constant index", goarch: "amd64", input: "MOVQ (AX)(1), CX", message: "expected register; found 1"},
		{name: "second index", goarch: "amd64", input: "MOVQ (AX)(BX*2)(CX), CX", message: "expected end of operand, found ("},
		{name: "pseudo register without symbol", goarch: "amd64", input: "MOVQ 0(FP), AX", message: "cannot reference FP without a symbol"},
		{name: "static base without symbol", goarch: "amd64", input: "MOVQ (SB), AX", message: "cannot reference SB without a symbol"},
		{name: "pseudo register as register", goarch: "amd64", input: "MOVQ SB, AX", message: "illegal use of pseudo-register in MOVQ"},
		{name: "symbol without base", goarch: "amd64", input: "MOVQ x, AX", message: "illegal or missing addressing mode for symbol x"},
		{name: "symbol with machine register", goarch: "amd64", input: "MOVQ x(BX), AX", message: "expected pseudo-register; found BX"},
		{name: "unclosed symbol base", goarch: "amd64", input: "MOVQ x(SB, AX", message: "expected ')', found ,"},
		{name: "trailing text after symbol", goarch: "amd64", input: "MOVQ x(SB)y, AX", message: "expected '(', found y"},
		{name: "malformed static marker", goarch: "amd64", input: "MOVQ x<1>(SB), AX", message: "expected '>', found 1"},
		{name: "address of program counter", goarch: "amd64", input: "MOVQ $x(PC), AX", message: "illegal addressing mode for PC"},
		{name: "address of program counter base", goarch: "amd64", input: "MOVQ $(PC), AX", message: "illegal addressing mode for PC"},
		{name: "string without prefix", goarch: "amd64", input: "MOVQ \"ab\", X0", message: "string constant must be an immediate"},
		{name: "register list with prefix", goarch: "amd64", input: "MOVQ $[X0-X3], X0", message: "illegal use of register list"},
		{name: "lone parenthesis", goarch: "amd64", input: "MOVQ AX, (", message: "missing right parenthesis"},
		{name: "unclosed base", goarch: "amd64", input: "MOVQ AX, (AX", message: "expected ')', found EOF"},
		{name: "parenthesised separator", goarch: "amd64", input: "MOVQ (, AX", message: "unexpected , evaluating expression"},
		{name: "scaled plain register", goarch: "amd64", input: "MOVQ AX*2, BX", message: "expected simple register reference"},
		{name: "two registers", goarch: "amd64", input: "MOVQ AX BX, CX", message: "expected end of operand, found BX"},
		{name: "register plus register outside memory", goarch: "ppc64", input: "MOVD R3+R4, R5", message: "cannot happen (Addr.Reg2)"},
		{name: "special operand with base", goarch: "arm64", input: "MOVD PLDL1KEEP(SB), R1", message: "cannot reference SB without a symbol"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseSource(t, testCase.goarch, testCase.input+"\n")
			assert.Equal(t, []string{testCase.message}, outcome.messages())
			assert.Equal(t, parser.CodeParse, outcome.result.Diagnostics[0].Code)
		})
	}
}

func TestABISelectors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		abi      string
		messages []string
		allow    bool
	}{
		{name: "allowed internal", input: "CALL f<ABIInternal>(SB)\n", allow: true, abi: "ABIInternal", messages: []string{}},
		{name: "allowed zero", input: "CALL f<ABI0>(SB)\n", allow: true, abi: "ABI0", messages: []string{}},
		{name: "malformed", input: "CALL f<ABI1>(SB)\n", allow: true, abi: "", messages: []string{`malformed ABI selector "ABI1" in reference to "f"`}},
		{name: "not permitted", input: "CALL f<ABIInternal>(SB)\n", allow: false, abi: "", messages: []string{`ABI selector only permitted when compiling runtime, reference was to "f"`}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseConfigured(t, "amd64", testCase.input, func(options *parser.Options) {
				options.AllowABISelectors = testCase.allow
			})
			assert.Equal(t, testCase.messages, outcome.messages())
			if len(testCase.messages) > 0 {
				return
			}
			instruction, ok := outcome.result.Statements[0].(*ast.Instruction)
			require.True(t, ok)
			memory := requireMemory(t, instruction.Operands[0])
			assert.Equal(t, testCase.abi, memory.Symbol.ABI)
			assert.Equal(t, ast.Range{Start: 1, End: 5}, memory.Symbol.Range)
		})
	}
}

func TestPackagePathQualifiesSymbols(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		packagePath string
		expected    string
	}{
		{name: "plain path", packagePath: "example.com/p", expected: "example.com/p.f"},
		{name: "default path", packagePath: "", expected: parser.UnlinkablePackage + ".f"},
		{name: "dot in last element", packagePath: "example.com/a.b", expected: "example.com/a%2eb.f"},
		{name: "special characters", packagePath: "a b%\"\x7f", expected: "a%20b%25%22%7f.f"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := parseConfigured(t, "amd64", "CALL ·f(SB)\n", func(options *parser.Options) {
				options.PackagePath = testCase.packagePath
			})
			require.Empty(t, outcome.messages())
			instruction, ok := outcome.result.Statements[0].(*ast.Instruction)
			require.True(t, ok)
			assert.Equal(t, testCase.expected, requireMemory(t, instruction.Operands[0]).Symbol.Qualified)
		})
	}
}

func TestWasmOperands(t *testing.T) {
	t.Parallel()

	outcome := parseSource(t, "wasm", "I64Load a+8(FP)\nI32Const $4\nGet SP\n")
	require.Empty(t, outcome.messages())
	require.Len(t, outcome.result.Statements, 3)
	load, ok := outcome.result.Statements[0].(*ast.Instruction)
	require.True(t, ok)
	memory := requireMemory(t, load.Operands[0])
	assert.Equal(t, "FP", memory.Pseudo)
	assert.Equal(t, int64(8), memory.OffsetValue)
	constant, ok := outcome.result.Statements[1].(*ast.Instruction)
	require.True(t, ok)
	assert.Equal(t, uint64(4), constant.Operands[0].(*ast.Immediate).Value)
	get, ok := outcome.result.Statements[2].(*ast.Instruction)
	require.True(t, ok)
	assert.Equal(t, "SP", get.Operands[0].(*ast.Register).Name)
}
