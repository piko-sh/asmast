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

package asmast_arch_riscv64_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_riscv64"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_riscv64.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "riscv64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyRISCV64, BigEndian: false}, architecture.Info())
	assert.Equal(t, "riscv64", rules.Name)
	assert.True(t, rules.Suffixes)
	assert.True(t, rules.SpecialOperands)
	assert.False(t, rules.Extensions)
	assert.True(t, rules.ScaledIndex)
	assert.NotNil(t, rules.Hooks.Suffix)
	assert.Nil(t, rules.Hooks.Extension)
	assert.Equal(t, "E32", rules.Tables.SpecialOperands["E32"])
	assert.Empty(t, rules.Tables.Prefixes)
}

func TestSharedReservesX3(t *testing.T) {
	t.Parallel()

	normal := asmast_arch_riscv64.New().Rules().Tables
	shared := asmast_arch_riscv64.New(arch.WithShared(true)).Rules().Tables

	assert.Contains(t, normal.Registers, "X3")
	assert.NotContains(t, shared.Registers, "X3")
	assert.Equal(t, normal.Registers["GP"], shared.Registers["GP"])
	assert.Equal(t, normal.Registers["X3"], shared.Registers["GP"])
	assert.Len(t, shared.Registers, len(normal.Registers)-1)
	assert.Equal(t, "riscv64", shared.GOARCH)
}

func TestSuffix(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_riscv64.New().Rules()
	tables := rules.Tables
	testCases := []struct {
		name    string
		word    string
		suffix  string
		message string
	}{
		{name: "empty", word: "ADD", suffix: "", message: ""},
		{name: "rounding mode", word: "FCVTWS", suffix: ".RTZ", message: ""},
		{name: "every rounding mode", word: "FCVTLUD", suffix: ".RMM", message: ""},
		{name: "fence total store order", word: "FENCE", suffix: ".TSO", message: ""},
		{name: "unknown rounding mode", word: "FCVTWS", suffix: ".XYZ", message: `unrecognized suffix .".XYZ"`},
		{name: "two rounding modes", word: "FCVTWS", suffix: ".RTZ.RNE", message: `unrecognized suffix .".RTZ.RNE"`},
		{name: "rounding mode on fence", word: "FENCE", suffix: ".RTZ", message: `unrecognized suffix .".RTZ"`},
		{name: "total store order on a conversion", word: "FCVTWS", suffix: ".TSO", message: `unrecognized suffix .".TSO"`},
		{name: "conversion without rounding modes", word: "FCVTSW", suffix: ".RTZ", message: `unrecognized suffix .".RTZ"`},
		{name: "plain instruction", word: "ADD", suffix: ".TSO", message: `unrecognized suffix .".TSO"`},
		{name: "lower case", word: "FCVTWS", suffix: ".rtz", message: `unrecognized suffix .".rtz"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			instruction, present := tables.Instructions[testCase.word]
			require.True(t, present)
			err := rules.Hooks.Suffix(testCase.word, instruction, testCase.suffix)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestSuffixedInstructions(t *testing.T) {
	t.Parallel()

	rounding := []string{"RNE", "RTZ", "RDN", "RUP", "RMM"}
	expected := map[string][]string{
		"FCVTWS": rounding, "FCVTLS": rounding, "FCVTWUS": rounding, "FCVTLUS": rounding,
		"FCVTWD": rounding, "FCVTLD": rounding, "FCVTWUD": rounding, "FCVTLUD": rounding,
		"FENCE": {"TSO"},
	}
	tables := asmast_arch_riscv64.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, expected[word], tables.Instructions[word].Suffixes, word)
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"BEQ": true, "BEQZ": true, "BGE": true, "BGEU": true, "BGEZ": true, "BGT": true, "BGTU": true,
		"BGTZ": true, "BLE": true, "BLEU": true, "BLEZ": true, "BLT": true, "BLTU": true, "BLTZ": true,
		"BNE": true, "BNEZ": true, "CALL": true, "CBEQZ": true, "CBNEZ": true, "CJ": true, "CJALR": true,
		"CJR": true, "JAL": true, "JALR": true, "JMP": true,
	}
	tables := asmast_arch_riscv64.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
}
