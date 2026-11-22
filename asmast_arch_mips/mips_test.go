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

package asmast_arch_mips_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_mips"
)

func TestConstructors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		build    func(options ...arch.Option) *arch.Architecture
		name     string
		expected arch.Info
	}{
		{name: "mips", build: asmast_arch_mips.NewMIPS, expected: arch.Info{GOARCH: "mips", GoVersion: "go1.27.0", PointerSize: 4, Family: arch.FamilyMIPS, BigEndian: true}},
		{name: "mipsle", build: asmast_arch_mips.NewMIPSLE, expected: arch.Info{GOARCH: "mipsle", GoVersion: "go1.27.0", PointerSize: 4, Family: arch.FamilyMIPS, BigEndian: false}},
		{name: "mips64", build: asmast_arch_mips.NewMIPS64, expected: arch.Info{GOARCH: "mips64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyMIPS64, BigEndian: true}},
		{name: "mips64le", build: asmast_arch_mips.NewMIPS64LE, expected: arch.Info{GOARCH: "mips64le", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyMIPS64, BigEndian: false}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			architecture := testCase.build()
			rules := architecture.Rules()
			assert.Equal(t, testCase.expected, architecture.Info())
			assert.Equal(t, testCase.expected.GOARCH, rules.Name)
			assert.False(t, rules.Suffixes)
			assert.False(t, rules.Extensions)
			assert.False(t, rules.PairPlus)
			assert.True(t, rules.ScaledIndex)
			assert.Equal(t, arch.ShiftNone, rules.Shift)
			assert.Equal(t, arch.ListNone, rules.List)
			assert.Nil(t, rules.Hooks.Suffix)

			shared := testCase.build(arch.WithShared(true))
			assert.Equal(t, testCase.expected, shared.Info())
			assert.Equal(t, rules.Tables.Registers, shared.Rules().Tables.Registers)
		})
	}
}

func TestByteOrderVariantsShareRegisters(t *testing.T) {
	t.Parallel()

	assert.Equal(t, asmast_arch_mips.NewMIPS().Rules().Tables.Registers, asmast_arch_mips.NewMIPSLE().Rules().Tables.Registers)
	assert.Equal(t, asmast_arch_mips.NewMIPS64().Rules().Tables.Instructions, asmast_arch_mips.NewMIPS64LE().Rules().Tables.Instructions)
	assert.NotSame(t, asmast_arch_mips.NewMIPS().Rules().Tables, asmast_arch_mips.NewMIPSLE().Rules().Tables)
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		build    func(options ...arch.Option) *arch.Architecture
		name     string
		prefix   string
		expected string
		number   int
		found    bool
	}{
		{name: "mips R(10)", build: asmast_arch_mips.NewMIPS, prefix: "R", number: 10, expected: "R10", found: true},
		{name: "mips R(32) is out of range", build: asmast_arch_mips.NewMIPS, prefix: "R", number: 32, found: false},
		{name: "mips F(31)", build: asmast_arch_mips.NewMIPS, prefix: "F", number: 31, expected: "F31", found: true},
		{name: "mips FCR(31)", build: asmast_arch_mips.NewMIPSLE, prefix: "FCR", number: 31, expected: "FCR31", found: true},
		{name: "mips M(0)", build: asmast_arch_mips.NewMIPS, prefix: "M", number: 0, expected: "M0", found: true},
		{name: "mips has no W prefix", build: asmast_arch_mips.NewMIPS, prefix: "W", number: 3, found: false},
		{name: "mips64 W(3)", build: asmast_arch_mips.NewMIPS64, prefix: "W", number: 3, expected: "W3", found: true},
		{name: "mips64le W(31)", build: asmast_arch_mips.NewMIPS64LE, prefix: "W", number: 31, expected: "W31", found: true},
		{name: "mips64 W(32) is out of range", build: asmast_arch_mips.NewMIPS64, prefix: "W", number: 32, found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tables := testCase.build().Rules().Tables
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
		"BEQ": true, "BFPF": true, "BFPT": true, "BGEZ": true, "BGEZAL": true, "BGTZ": true, "BLEZ": true,
		"BLTZ": true, "BLTZAL": true, "BNE": true, "JMP": true, "JAL": true, "CALL": true,
	}
	for _, architecture := range []*arch.Architecture{asmast_arch_mips.NewMIPS(), asmast_arch_mips.NewMIPS64LE()} {
		tables := architecture.Rules().Tables
		for _, word := range tables.SortedInstructions() {
			assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
		}
	}
}
