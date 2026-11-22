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

package asmast_arch_s390x_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_s390x"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_s390x.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "s390x", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyS390X, BigEndian: true}, architecture.Info())
	assert.Equal(t, "s390x", rules.Name)
	assert.False(t, rules.Suffixes)
	assert.False(t, rules.Extensions)
	assert.False(t, rules.SpecialOperands)
	assert.True(t, rules.ScaledIndex)
	assert.Equal(t, arch.ShiftNone, rules.Shift)
	assert.Equal(t, arch.ListNone, rules.List)
	assert.Nil(t, rules.Hooks.Suffix)
	assert.Equal(t, architecture.Info(), asmast_arch_s390x.New(arch.WithShared(true)).Info())
}

func TestRegisterNumber(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_s390x.New().Rules().Tables
	testCases := []struct {
		name     string
		prefix   string
		expected string
		number   int
		found    bool
	}{
		{name: "R(15)", prefix: "R", number: 15, expected: "R15", found: true},
		{name: "R(16) is out of range", prefix: "R", number: 16, found: false},
		{name: "F(15)", prefix: "F", number: 15, expected: "F15", found: true},
		{name: "F(16) is out of range", prefix: "F", number: 16, found: false},
		{name: "AR(3)", prefix: "AR", number: 3, expected: "AR3", found: true},
		{name: "AR(16) is out of range", prefix: "AR", number: 16, found: false},
		{name: "V is not a prefix", prefix: "V", number: 0, found: false},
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

func TestVectorAndAccessRegisters(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_s390x.New().Rules().Tables
	assert.Equal(t, int16(19519), tables.Registers["V31"])
	assert.Equal(t, int16(19523), tables.Registers["AR3"])
	assert.Equal(t, "V31", tables.RegisterName(19519))
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{
		"BRC": true, "BC": true, "BCL": true, "BEQ": true, "BGE": true, "BGT": true, "BL": true, "BLE": true,
		"BLEU": true, "BLT": true, "BLTU": true, "BNE": true, "BR": true, "BVC": true, "BVS": true, "BRCT": true,
		"BRCTG": true, "CMPBEQ": true, "CMPBGE": true, "CMPBGT": true, "CMPBLE": true, "CMPBLT": true,
		"CMPBNE": true, "CMPUBEQ": true, "CMPUBGE": true, "CMPUBGT": true, "CMPUBLE": true, "CMPUBLT": true,
		"CMPUBNE": true, "CRJ": true, "CGRJ": true, "CLRJ": true, "CLGRJ": true, "CIJ": true, "CGIJ": true,
		"CLIJ": true, "CLGIJ": true, "CALL": true, "JMP": true,
	}
	tables := asmast_arch_s390x.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
}
