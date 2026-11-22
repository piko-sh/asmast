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

package asmast_arch_loong64_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_loong64"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_loong64.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "loong64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyLoong64, BigEndian: false}, architecture.Info())
	assert.Equal(t, "loong64", rules.Name)
	assert.True(t, rules.Suffixes)
	assert.True(t, rules.Extensions)
	assert.Nil(t, rules.Hooks.Suffix)
	assert.NotNil(t, rules.Hooks.Extension)
	assert.Nil(t, rules.Hooks.Shift)
	assert.Equal(t, arch.ShiftNone, rules.Shift)
	assert.Equal(t, arch.ListNone, rules.List)
	assert.True(t, rules.ScaledIndex)
	assert.False(t, rules.SpecialOperands)
}

func TestNewShared(t *testing.T) {
	t.Parallel()

	shared := asmast_arch_loong64.New(arch.WithShared(true)).Rules()
	assert.Equal(t, "loong64", shared.Name)
	assert.NotNil(t, shared.Hooks.Extension)
}

func TestExtension(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_loong64.New().Rules()
	testCases := []struct {
		name      string
		register  string
		extension string
		message   string
		number    int
		isIndex   bool
	}{
		{name: "LSX B16", register: "V1", extension: "B16", message: ""},
		{name: "LSX H8", register: "V31", extension: "H8", message: ""},
		{name: "LSX W4", register: "V1", extension: "W4", message: ""},
		{name: "LSX V2", register: "V1", extension: "V2", message: ""},
		{name: "LSX LASX arrangement", register: "V1", extension: "W8", message: "Loong64 extension: invalid LSX arrangement type: W8"},
		{name: "LSX Q2", register: "V1", extension: "Q2", message: "Loong64 extension: invalid LSX arrangement type: Q2"},
		{name: "LSX element without index", register: "V1", extension: "W", message: "Loong64 extension: invalid LSX arrangement type: W"},
		{name: "LASX B32", register: "X2", extension: "B32", message: ""},
		{name: "LASX H16", register: "X2", extension: "H16", message: ""},
		{name: "LASX W8", register: "X31", extension: "W8", message: ""},
		{name: "LASX V4", register: "X2", extension: "V4", message: ""},
		{name: "LASX Q2", register: "X2", extension: "Q2", message: ""},
		{name: "LASX LSX arrangement", register: "X2", extension: "B16", message: "Loong64 extension: invalid LASX arrangement type: B16"},
		{name: "LSX lane", register: "V1", extension: "W", number: 2, isIndex: true, message: ""},
		{name: "LSX unsigned lane", register: "V1", extension: "BU", number: 15, isIndex: true, message: ""},
		{name: "LASX lane", register: "X2", extension: "VU", number: 3, isIndex: true, message: ""},
		{name: "LASX halfword lane", register: "X2", extension: "H", number: 3, isIndex: true, message: ""},
		{name: "lane with arrangement", register: "V1", extension: "B16", number: 0, isIndex: true, message: "Loong64 extension: invalid LSX/LASX arrangement type: B16"},
		{name: "lane with Q", register: "X2", extension: "Q", number: 0, isIndex: true, message: "Loong64 extension: invalid LSX/LASX arrangement type: Q"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, present := rules.Tables.Registers[testCase.register]
			require.True(t, present)
			operand := arch.Operand{Name: testCase.register, Register: register, Memory: false}
			err := rules.Hooks.Extension(operand, testCase.extension, testCase.number, false, testCase.isIndex)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestExtensionNonVectorRegister(t *testing.T) {
	t.Parallel()

	rules := asmast_arch_loong64.New().Rules()
	testCases := []struct {
		name     string
		register string
		isIndex  bool
	}{
		{name: "general register", register: "R1", isIndex: false},
		{name: "floating point register", register: "F0", isIndex: false},
		{name: "general register lane", register: "R1", isIndex: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, present := rules.Tables.Registers[testCase.register]
			require.True(t, present)
			operand := arch.Operand{Name: testCase.register, Register: register, Memory: false}
			err := rules.Hooks.Extension(operand, "W", 0, false, testCase.isIndex)
			require.Error(t, err)
			assert.Equal(t, "Loong64 extension: invalid LSX/LASX register: "+strconv.Itoa(int(register)), err.Error())
		})
	}
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_loong64.New().Rules().Tables
	testCases := []struct {
		name     string
		prefix   string
		expected string
		number   int
		found    bool
	}{
		{name: "R(1)", prefix: "R", number: 1, expected: "R1", found: true},
		{name: "R(32) is out of range", prefix: "R", number: 32, found: false},
		{name: "F(0)", prefix: "F", number: 0, expected: "F0", found: true},
		{name: "FCSR(3)", prefix: "FCSR", number: 3, expected: "FCSR3", found: true},
		{name: "FCC(7)", prefix: "FCC", number: 7, expected: "FCC7", found: true},
		{name: "V(31)", prefix: "V", number: 31, expected: "V31", found: true},
		{name: "X(2)", prefix: "X", number: 2, expected: "X2", found: true},
		{name: "X(-1) is out of range", prefix: "X", number: -1, found: false},
		{name: "unknown prefix", prefix: "W", number: 0, found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, found := tables.RegisterNumber(testCase.prefix, testCase.number)
			assert.Equal(t, testCase.found, found)
			if found {
				expected, present := tables.Registers[testCase.expected]
				require.True(t, present)
				assert.Equal(t, expected, register)
			}
		})
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"BEQ": true, "BFPF": true, "BFPT": true, "BLTZ": true, "BGEZ": true, "BLEZ": true, "BGTZ": true, "BLT": true,
		"BLTU": true, "JIRL": true, "BNE": true, "BGE": true, "BGEU": true, "JMP": true, "JAL": true, "CALL": true,
	}
	tables := asmast_arch_loong64.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
}
