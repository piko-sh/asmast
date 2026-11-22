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

package asmast_arch_arm64_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_arm64"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_arm64.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "arm64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyARM64, BigEndian: false}, architecture.Info())
	assert.Equal(t, "arm64", rules.Name)
	assert.Equal(t, arch.ShiftARM64, rules.Shift)
	assert.Equal(t, arch.ListARM64, rules.List)
	assert.True(t, rules.Suffixes)
	assert.True(t, rules.Extensions)
	assert.True(t, rules.PairComma)
	assert.False(t, rules.PairPlus)
	assert.False(t, rules.ScaledIndex)
	assert.False(t, rules.ScaleOnly)
	assert.True(t, rules.SVE)
	assert.True(t, rules.SpecialOperands)
	assert.False(t, rules.RegisterGInLists)
	assert.NotNil(t, rules.Hooks.Suffix)
	assert.NotNil(t, rules.Hooks.Shift)
	assert.NotNil(t, rules.Hooks.Extension)
	assert.NotNil(t, rules.Hooks.ListArrangement)
	assert.NotNil(t, rules.Hooks.ListCount)
	assert.Equal(t, "PLDL1KEEP", rules.Tables.SpecialOperands["PLDL1KEEP"])
}

func TestNewShared(t *testing.T) {
	t.Parallel()

	shared := asmast_arch_arm64.New(arch.WithShared(true)).Rules()
	assert.Equal(t, "arm64", shared.Name)
	assert.Equal(t, asmast_arch_arm64.New().Rules().Tables.Registers, shared.Tables.Registers)
}

func TestSuffix(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		suffix  string
		message string
	}{
		{name: "empty", suffix: "", message: ""},
		{name: "post increment", suffix: ".P", message: ""},
		{name: "writeback", suffix: ".W", message: ""},
		{name: "both", suffix: ".P.W", message: ""},
		{name: "arm condition is not an arm64 suffix", suffix: ".EQ", message: `unrecognized suffix .".EQ"`},
		{name: "lower case", suffix: ".p", message: `unrecognized suffix .".p"`},
		{name: "known then unknown", suffix: ".P.S", message: `unrecognized suffix .".P.S"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := asmast_arch_arm64.New().Rules().Hooks.Suffix("MOVD", arch.Instruction{Canonical: "MOVD", Suffixes: nil, Jump: false}, testCase.suffix)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestShift(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_arm64.New().Rules()
	testCases := []struct {
		name     string
		register string
		message  string
	}{
		{name: "general register", register: "R1", message: ""},
		{name: "zero register", register: "ZR", message: ""},
		{name: "g", register: "g", message: ""},
		{name: "stack pointer", register: "RSP", message: "invalid register for shift operation"},
		{name: "vector register", register: "V0", message: "invalid register for shift operation"},
		{name: "floating point register", register: "F0", message: "invalid register for shift operation"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, present := rules.Tables.Registers[testCase.register]
			require.True(t, present)
			err := rules.Hooks.Shift(register)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestExtension(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_arm64.New().Rules()
	testCases := []struct {
		name      string
		register  string
		extension string
		message   string
		number    int
		isAmount  bool
		isIndex   bool
		memory    bool
	}{
		{name: "general UXTW", register: "R1", extension: "UXTW", number: 2, isAmount: true, message: ""},
		{name: "general UXTW in memory", register: "R1", extension: "UXTW", number: 2, isAmount: true, memory: true, message: ""},
		{name: "general SXTW in memory", register: "R1", extension: "SXTW", isAmount: true, memory: true, message: ""},
		{name: "general SXTX in memory", register: "R1", extension: "SXTX", isAmount: true, memory: true, message: ""},
		{name: "general LSL in memory", register: "R1", extension: "LSL", number: 7, isAmount: true, memory: true, message: ""},
		{name: "general UXTB", register: "R1", extension: "UXTB", isAmount: true, message: ""},
		{name: "general UXTB in memory", register: "R1", extension: "UXTB", isAmount: true, memory: true, message: "invalid shift for the register offset addressing mode"},
		{name: "general UXTH in memory", register: "R1", extension: "UXTH", isAmount: true, memory: true, message: "invalid shift for the register offset addressing mode"},
		{name: "general UXTX in memory", register: "R1", extension: "UXTX", isAmount: true, memory: true, message: "invalid shift for the register offset addressing mode"},
		{name: "general SXTB in memory", register: "R1", extension: "SXTB", isAmount: true, memory: true, message: "invalid shift for the register offset addressing mode"},
		{name: "general SXTH in memory", register: "R1", extension: "SXTH", isAmount: true, memory: true, message: "invalid shift for the register offset addressing mode"},
		{name: "general unknown", register: "R1", extension: "ROR", isAmount: true, message: "unsupported general register extension type: ROR"},
		{name: "general lane", register: "R1", extension: "UXTW", isIndex: true, message: "invalid register extension"},
		{name: "general arrangement", register: "R1", extension: "S4", message: "invalid register extension"},
		{name: "amount too large", register: "R1", extension: "UXTW", number: 8, isAmount: true, message: "index shift amount is out of range"},
		{name: "amount negative", register: "R1", extension: "UXTW", number: -1, isAmount: true, message: "index shift amount is out of range"},
		{name: "amount checked before register", register: "V0", extension: "S4", number: 9, isAmount: true, message: "index shift amount is out of range"},
		{name: "Z arrangement", register: "Z3", extension: "D", message: ""},
		{name: "Z quad arrangement", register: "Z3", extension: "Q", message: ""},
		{name: "Z indexed element", register: "Z3", extension: "S", number: 1, isIndex: true, message: ""},
		{name: "Z bare index", register: "Z3", extension: "", number: 1, isIndex: true, message: ""},
		{name: "Z bare without index", register: "Z3", extension: "", message: "invalid Z register arrangement: "},
		{name: "Z neon arrangement", register: "Z3", extension: "S4", message: "invalid Z register arrangement: S4"},
		{name: "P arrangement", register: "P1", extension: "B", message: ""},
		{name: "P zeroing", register: "P1", extension: "Z", message: ""},
		{name: "P merging", register: "P1", extension: "M", message: ""},
		{name: "PN arrangement", register: "PN15", extension: "H", message: ""},
		{name: "P bare index", register: "PN2", extension: "", number: 0, isIndex: true, message: ""},
		{name: "P bare without index", register: "P1", extension: "", message: "invalid P register arrangement: "},
		{name: "P unknown", register: "P1", extension: "X", message: "invalid P register arrangement: X"},
		{name: "V arrangement", register: "V0", extension: "S4", message: ""},
		{name: "V B16", register: "V31", extension: "B16", message: ""},
		{name: "V Q1", register: "V0", extension: "Q1", message: ""},
		{name: "V element", register: "V0", extension: "S", message: ""},
		{name: "V element lane", register: "V0", extension: "D", number: 1, isIndex: true, message: ""},
		{name: "V arrangement lane", register: "V0", extension: "S4", number: 1, isIndex: true, message: "invalid register extension"},
		{name: "V Q is not an element", register: "V0", extension: "Q", message: "unsupported simd register extension type: Q"},
		{name: "V unknown", register: "V0", extension: "B32", message: "unsupported simd register extension type: B32"},
		{name: "floating point register", register: "F0", extension: "S", message: "invalid register and extension combination"},
		{name: "stack pointer", register: "RSP", extension: "UXTW", isAmount: true, message: "invalid register and extension combination"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, present := rules.Tables.Registers[testCase.register]
			require.True(t, present)
			operand := arch.Operand{Name: testCase.register, Register: register, Memory: testCase.memory}
			err := rules.Hooks.Extension(operand, testCase.extension, testCase.number, testCase.isAmount, testCase.isIndex)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestListArrangement(t *testing.T) {
	t.Parallel()

	listArrangement := asmast_arch_arm64.New().Rules().Hooks.ListArrangement
	testCases := []struct {
		name        string
		register    string
		arrangement string
		message     string
		offset      int16
		expected    int64
	}{
		{name: "V B8", register: "V0", arrangement: "B8", expected: 0},
		{name: "V B16", register: "V1", arrangement: "B16", expected: 1 << 30},
		{name: "V H4", register: "V2", arrangement: "H4", expected: 1 << 10},
		{name: "V H8", register: "V3", arrangement: "H8", expected: 1<<30 | 1<<10},
		{name: "V S2", register: "V4", arrangement: "S2", expected: 2 << 10},
		{name: "V S4", register: "V5", arrangement: "S4", expected: 1<<30 | 2<<10},
		{name: "V D1", register: "V6", arrangement: "D1", expected: 3 << 10},
		{name: "V D2", register: "V7", arrangement: "D2", expected: 1<<30 | 3<<10},
		{name: "Z B", register: "Z0", arrangement: "B", expected: 1<<32 | 2<<30 | 1<<10},
		{name: "Z H", register: "Z1", arrangement: "H", expected: 1<<32 | 2<<30 | 2<<10},
		{name: "Z S", register: "Z2", arrangement: "S", expected: 1<<32 | 2<<30 | 3<<10},
		{name: "Z D", register: "Z3", arrangement: "D", expected: 1<<32 | 3<<30 | 1<<10},
		{name: "P Q", register: "P1", arrangement: "Q", expected: 2<<32 | 3<<30 | 2<<10},
		{name: "unknown arrangement", register: "V0", arrangement: "Q1", message: "invalid arrangement in ARM64 register list"},
		{name: "general register", register: "R0", arrangement: "S4", message: "expect V0-V31, Z0-Z31, or P0-P15; found: R0"},
		{name: "empty name", register: "", arrangement: "S4", message: "expect V0-V31, Z0-Z31, or P0-P15; found: "},
		{name: "negative number", register: "V0", offset: -1, arrangement: "S4", message: "invalid register number: V0"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, err := listArrangement(testCase.offset, testCase.register, testCase.arrangement)
			if testCase.message != "" {
				require.Error(t, err)
				assert.Equal(t, testCase.message, err.Error())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestListArrangementIgnoresNumber(t *testing.T) {
	t.Parallel()

	listArrangement := asmast_arch_arm64.New().Rules().Hooks.ListArrangement
	first, err := listArrangement(0, "V0", "S4")
	require.NoError(t, err)
	second, err := listArrangement(31, "V31", "S4")
	require.NoError(t, err)
	assert.Equal(t, first, second)
}

func TestListCount(t *testing.T) {
	t.Parallel()

	listCount := asmast_arch_arm64.New().Rules().Hooks.ListCount
	testCases := []struct {
		name    string
		count   int
		scale   int
		invalid bool
	}{
		{name: "empty", count: 0, scale: 0, invalid: true},
		{name: "one", count: 1, scale: 0, invalid: false},
		{name: "four", count: 4, scale: 0, invalid: false},
		{name: "five", count: 5, scale: 0, invalid: true},
		{name: "scaled range ignores count", count: 5, scale: 3, invalid: false},
		{name: "scaled pair", count: 2, scale: 1, invalid: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := listCount(testCase.count, testCase.scale)
			if !testCase.invalid {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, "invalid register numbers in ARM64 register list", err.Error())
		})
	}
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_arm64.New().Rules().Tables
	testCases := []struct {
		name     string
		prefix   string
		expected string
		number   int
		found    bool
	}{
		{name: "R(0)", prefix: "R", number: 0, expected: "R0", found: true},
		{name: "R(30)", prefix: "R", number: 30, expected: "R30", found: true},
		{name: "R(31) is not allowed", prefix: "R", number: 31, found: false},
		{name: "F(31)", prefix: "F", number: 31, expected: "F31", found: true},
		{name: "V(31)", prefix: "V", number: 31, expected: "V31", found: true},
		{name: "Z(3)", prefix: "Z", number: 3, expected: "Z3", found: true},
		{name: "Z(32) is out of range", prefix: "Z", number: 32, found: false},
		{name: "P(15)", prefix: "P", number: 15, expected: "P15", found: true},
		{name: "P(16) is out of range", prefix: "P", number: 16, found: false},
		{name: "PN(2)", prefix: "PN", number: 2, expected: "PN2", found: true},
		{name: "PN(16) is out of range", prefix: "PN", number: 16, found: false},
		{name: "unknown prefix", prefix: "X", number: 0, found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, found := tables.RegisterNumber(testCase.prefix, testCase.number)
			assert.Equal(t, testCase.found, found)
			if found {
				assert.Equal(t, tables.Registers[testCase.expected], register)
			}
		})
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"B": true, "BL": true, "BEQ": true, "BNE": true, "BCS": true, "BHS": true, "BCC": true,
		"BLO": true, "BMI": true, "BPL": true, "BVS": true, "BVC": true, "BHI": true, "BLS": true,
		"BGE": true, "BLT": true, "BGT": true, "BLE": true, "CALL": true, "CBZ": true, "CBZW": true,
		"CBNZ": true, "CBNZW": true, "JMP": true, "TBNZ": true, "TBZ": true, "ADR": true, "ADRP": true,
	}
	tables := asmast_arch_arm64.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
}
