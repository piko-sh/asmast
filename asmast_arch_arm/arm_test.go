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

package asmast_arch_arm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_arm"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_arm.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "arm", GoVersion: "go1.27.0", PointerSize: 4, Family: arch.FamilyARM, BigEndian: false}, architecture.Info())
	assert.Equal(t, "arm", rules.Name)
	assert.Equal(t, arch.ShiftARM, rules.Shift)
	assert.Equal(t, arch.ListARM, rules.List)
	assert.True(t, rules.Suffixes)
	assert.False(t, rules.Extensions)
	assert.True(t, rules.PairComma)
	assert.False(t, rules.PairPlus)
	assert.True(t, rules.ScaledIndex)
	assert.True(t, rules.ScaleOnly)
	assert.False(t, rules.SVE)
	assert.False(t, rules.SpecialOperands)
	assert.True(t, rules.RegisterGInLists)
	assert.NotNil(t, rules.Hooks.Suffix)
	assert.Nil(t, rules.Hooks.Shift)
	assert.Nil(t, rules.Hooks.Extension)
	assert.Nil(t, rules.Hooks.ListArrangement)
	assert.Nil(t, rules.Hooks.ListCount)
}

func TestNewShared(t *testing.T) {
	t.Parallel()

	normal := asmast_arch_arm.New().Rules().Tables
	shared := asmast_arch_arm.New(arch.WithShared(true)).Rules().Tables
	assert.Equal(t, normal.Registers, shared.Registers)
	assert.Equal(t, "arm", shared.GOARCH)
}

func TestSuffix(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		suffix  string
		message string
	}{
		{name: "empty", suffix: "", message: ""},
		{name: "condition", suffix: ".EQ", message: ""},
		{name: "alias condition", suffix: ".HS", message: ""},
		{name: "always", suffix: ".AL", message: ""},
		{name: "set flags", suffix: ".S", message: ""},
		{name: "condition and flags", suffix: ".NE.S", message: ""},
		{name: "increment after with writeback", suffix: ".IA.W", message: ""},
		{name: "pre and writeback", suffix: ".PW", message: ""},
		{name: "floating flag", suffix: ".F", message: ""},
		{name: "unsigned", suffix: ".U", message: ""},
		{name: "unknown", suffix: ".XX", message: `unrecognized condition code .".XX"`},
		{name: "lower case", suffix: ".eq", message: `unrecognized condition code .".eq"`},
		{name: "known then unknown", suffix: ".EQ.ZZ", message: `unrecognized condition code .".EQ.ZZ"`},
		{name: "empty component", suffix: ".EQ..S", message: `unrecognized condition code .".EQ..S"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := asmast_arch_arm.New().Rules().Hooks.Suffix("ADD", arch.Instruction{Canonical: "ADD", Suffixes: nil, Jump: false}, testCase.suffix)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestSuffixThroughRules(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_arm.New().Rules()
	instruction := rules.Tables.Instructions["MOVW"]
	require.NoError(t, rules.Hooks.Suffix("MOVW", instruction, ".P"))
	require.Error(t, rules.Hooks.Suffix("MOVW", instruction, ".Q"))
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_arm.New().Rules().Tables
	testCases := []struct {
		name     string
		prefix   string
		expected string
		number   int
		found    bool
	}{
		{name: "R(0)", prefix: "R", number: 0, expected: "R0", found: true},
		{name: "R(10) is g", prefix: "R", number: 10, expected: "g", found: true},
		{name: "R(15)", prefix: "R", number: 15, expected: "R15", found: true},
		{name: "R(16) is out of range", prefix: "R", number: 16, expected: "", found: false},
		{name: "R(-1) is out of range", prefix: "R", number: -1, expected: "", found: false},
		{name: "F(0)", prefix: "F", number: 0, expected: "F0", found: true},
		{name: "F(15)", prefix: "F", number: 15, expected: "F15", found: true},
		{name: "F(16) is out of range", prefix: "F", number: 16, expected: "", found: false},
		{name: "unknown prefix", prefix: "V", number: 0, expected: "", found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, found := tables.RegisterNumber(testCase.prefix, testCase.number)
			assert.Equal(t, testCase.found, found)
			if found {
				assert.Equal(t, testCase.expected, tables.RegisterName(register))
				assert.Equal(t, tables.Registers[testCase.expected], register)
			}
		})
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"B": true, "BL": true, "BX": true, "BEQ": true, "BNE": true, "BCS": true, "BHS": true,
		"BCC": true, "BLO": true, "BMI": true, "BPL": true, "BVS": true, "BVC": true, "BHI": true,
		"BLS": true, "BGE": true, "BLT": true, "BGT": true, "BLE": true, "CALL": true, "JMP": true,
	}
	tables := asmast_arch_arm.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
	assert.Equal(t, "JMP", tables.Instructions["B"].Canonical)
	assert.Equal(t, "CALL", tables.Instructions["BL"].Canonical)
}
