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

package asmast_arch_wasm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_wasm"
)

func TestNew(t *testing.T) {
	t.Parallel()

	architecture := asmast_arch_wasm.New()
	rules := architecture.Rules()

	assert.Equal(t, arch.Info{GOARCH: "wasm", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyWasm, BigEndian: false}, architecture.Info())
	assert.Equal(t, "wasm", rules.Name)
	assert.False(t, rules.Suffixes)
	assert.False(t, rules.Extensions)
	assert.False(t, rules.SpecialOperands)
	assert.Nil(t, rules.Hooks.Suffix)
	assert.Empty(t, rules.Tables.Prefixes)
	assert.Equal(t, architecture.Info(), asmast_arch_wasm.New(arch.WithShared(true)).Info())
}

func TestRegisters(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_wasm.New().Rules().Tables
	testCases := []struct {
		name     string
		expected int16
	}{
		{name: "SP", expected: 21504},
		{name: "CTXT", expected: 21505},
		{name: "RET0", expected: 21507},
		{name: "R15", expected: 21527},
		{name: "F31", expected: 21559},
		{name: "V15", expected: 21575},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, tables.Registers[testCase.name])
			assert.Equal(t, testCase.name, tables.RegisterName(testCase.expected))
		})
	}
	_, found := tables.RegisterNumber("R", 0)
	assert.False(t, found)
}

func TestStructuredControlFlow(t *testing.T) {
	t.Parallel()

	tables := asmast_arch_wasm.New().Rules().Tables
	for _, word := range []string{"Block", "Loop", "If", "Else", "End"} {
		instruction, present := tables.Instructions[word]
		assert.True(t, present, word)
		assert.False(t, instruction.Jump, word)
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	jumps := map[string]bool{"JMP": true, "CALL": true, "Call": true, "Br": true, "BrIf": true}
	tables := asmast_arch_wasm.New().Rules().Tables
	for _, word := range tables.SortedInstructions() {
		assert.Equal(t, jumps[word], tables.Instructions[word].Jump, word)
	}
}
