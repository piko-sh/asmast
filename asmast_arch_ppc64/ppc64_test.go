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

package asmast_arch_ppc64_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_ppc64"
)

func TestConstructors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		build    func(options ...arch.Option) *arch.Architecture
		name     string
		expected arch.Info
	}{
		{name: "ppc64", build: asmast_arch_ppc64.NewPPC64, expected: arch.Info{GOARCH: "ppc64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyPPC64, BigEndian: true}},
		{name: "ppc64le", build: asmast_arch_ppc64.NewPPC64LE, expected: arch.Info{GOARCH: "ppc64le", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyPPC64, BigEndian: false}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			architecture := testCase.build()
			rules := architecture.Rules()
			assert.Equal(t, testCase.expected, architecture.Info())
			assert.Equal(t, testCase.expected.GOARCH, rules.Name)
			assert.True(t, rules.PairPlus)
			assert.False(t, rules.PairComma)
			assert.False(t, rules.ScaledIndex)
			assert.True(t, rules.ScaleOnly)
			assert.False(t, rules.Suffixes)
			assert.False(t, rules.Extensions)
			assert.Nil(t, rules.Hooks.Suffix)

			shared := testCase.build(arch.WithShared(true))
			assert.Equal(t, testCase.expected, shared.Info())
			assert.True(t, shared.Rules().PairPlus)
		})
	}
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_ppc64.NewPPC64().Rules().Tables
	testCases := []struct {
		name     string
		prefix   string
		printed  string
		number   int
		expected int16
		found    bool
	}{
		{name: "R(0)", prefix: "R", number: 0, expected: 4096, printed: "R0", found: true},
		{name: "R(10)", prefix: "R", number: 10, expected: 4106, printed: "R10", found: true},
		{name: "R(32) is out of range", prefix: "R", number: 32, found: false},
		{name: "F(31)", prefix: "F", number: 31, expected: 4191, printed: "F31", found: true},
		{name: "CR(3)", prefix: "CR", number: 3, expected: 4291, printed: "CR3", found: true},
		{name: "CR(8) is out of range", prefix: "CR", number: 8, found: false},
		{name: "SPR(1) is XER", prefix: "SPR", number: 1, expected: 5121, printed: "XER", found: true},
		{name: "SPR(8) is LR", prefix: "SPR", number: 8, expected: 5128, printed: "LR", found: true},
		{name: "SPR(269)", prefix: "SPR", number: 269, expected: 5389, printed: "SPR(269)", found: true},
		{name: "SPR(1024)", prefix: "SPR", number: 1024, expected: 6144, found: true},
		{name: "SPR(1025) is out of range", prefix: "SPR", number: 1025, found: false},
		{name: "SPR(-1) is out of range", prefix: "SPR", number: -1, found: false},
		{name: "V is not a prefix", prefix: "V", number: 0, found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			register, found := tables.RegisterNumber(testCase.prefix, testCase.number)
			assert.Equal(t, testCase.found, found)
			assert.Equal(t, testCase.expected, register)
			if testCase.printed != "" {
				assert.Equal(t, testCase.printed, tables.RegisterName(register))
			}
		})
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"BC": true, "BCL": true, "BEQ": true, "BGE": true, "BGT": true, "BL": true, "BLE": true, "BLT": true,
		"BNE": true, "BR": true, "BVC": true, "BVS": true, "BDNZ": true, "BDZ": true, "CALL": true, "JMP": true,
	}
	for _, architecture := range []*arch.Architecture{asmast_arch_ppc64.NewPPC64(), asmast_arch_ppc64.NewPPC64LE()} {
		tables := architecture.Rules().Tables
		for _, word := range tables.SortedInstructions() {
			assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
		}
	}
}
