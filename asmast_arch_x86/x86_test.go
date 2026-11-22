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

package asmast_arch_x86_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_x86"
)

func TestSuffix(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		suffix  string
		message string
	}{
		{suffix: ".Z", message: ""},
		{suffix: ".RN_SAE.Z", message: ""},
		{suffix: ".BCST", message: ""},
		{suffix: ".Z.SAE", message: "Z suffix should be the last"},
		{suffix: ".BCST.RN_SAE", message: "can't combine rounding/SAE and broadcast"},
		{suffix: ".Q", message: "unknown suffix \"Q\""},
		{suffix: ".Z.Z", message: "duplicate suffix \"Z\""},
		{suffix: ".SAE.RN_SAE", message: "bad suffix combination"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.suffix, func(t *testing.T) {
			t.Parallel()

			err := asmast_arch_x86.NewAMD64().Rules().Hooks.Suffix("VADDPD", arch.Instruction{Canonical: "VADDPD", Suffixes: nil, Jump: false}, testCase.suffix)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), testCase.message)
		})
	}
}

func TestRegistersDiffer(t *testing.T) {
	t.Parallel()

	assert.Contains(t, asmast_arch_x86.NewAMD64().Rules().Tables.Registers, "R15")
	assert.Equal(t, 4, asmast_arch_x86.New386().Info().PointerSize)
	assert.Equal(t, 8, asmast_arch_x86.NewAMD64().Info().PointerSize)
}

func TestSuffixExactMessages(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		suffix  string
		message string
	}{
		{name: "empty", suffix: "", message: ""},
		{name: "every valid combination", suffix: ".RU_SAE.Z", message: ""},
		{name: "broadcast with zeroing", suffix: ".BCST.Z", message: ""},
		{name: "SAE with zeroing", suffix: ".SAE.Z", message: ""},
		{name: "unknown repeated once in message", suffix: ".Q.Q", message: `unknown suffix "Q"; duplicate suffix "Q"`},
		{name: "several problems in order", suffix: ".Z.BCST.SAE", message: `Z suffix should be the last; can't combine rounding/SAE and broadcast`},
		{name: "duplicate zeroing", suffix: ".Z.Z", message: `Z suffix should be the last; duplicate suffix "Z"`},
		{name: "duplicate broadcast", suffix: ".BCST.BCST", message: `duplicate suffix "BCST"`},
		{name: "two rounding modes", suffix: ".RN_SAE.RZ_SAE", message: "bad suffix combination"},
		{name: "lower case", suffix: ".z", message: `unknown suffix "z"`},
		{name: "empty component", suffix: ".Z..", message: `Z suffix should be the last; unknown suffix ""; duplicate suffix ""`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := asmast_arch_x86.NewAMD64().Rules().Hooks.Suffix("VADDPD", arch.Instruction{Canonical: "VADDPD", Suffixes: nil, Jump: false}, testCase.suffix)
			if testCase.message == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, testCase.message, err.Error())
		})
	}
}

func TestConstructors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		build    func(options ...arch.Option) *arch.Architecture
		name     string
		expected arch.Info
	}{
		{name: "amd64", build: asmast_arch_x86.NewAMD64, expected: arch.Info{GOARCH: "amd64", GoVersion: "go1.27.0", PointerSize: 8, Family: arch.FamilyAMD64, BigEndian: false}},
		{name: "386", build: asmast_arch_x86.New386, expected: arch.Info{GOARCH: "386", GoVersion: "go1.27.0", PointerSize: 4, Family: arch.FamilyI386, BigEndian: false}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			architecture := testCase.build()
			rules := architecture.Rules()
			assert.Equal(t, testCase.expected, architecture.Info())
			assert.Equal(t, testCase.expected.GOARCH, rules.Name)
			assert.Equal(t, arch.ListX86, rules.List)
			assert.Equal(t, arch.ShiftNone, rules.Shift)
			assert.True(t, rules.Suffixes)
			assert.False(t, rules.Extensions)
			assert.True(t, rules.ScaledIndex)
			assert.True(t, rules.ScaleOnly)
			assert.NotNil(t, rules.Hooks.Suffix)
			assert.Nil(t, rules.Hooks.Extension)
			require.NoError(t, rules.Hooks.Suffix("VADDPD", rules.Tables.Instructions["VADDPD"], ".Z"))

			shared := testCase.build(arch.WithShared(true))
			assert.Equal(t, testCase.expected, shared.Info())
		})
	}
}

func TestIsJump(t *testing.T) {
	t.Parallel()

	for _, architecture := range []*arch.Architecture{asmast_arch_x86.NewAMD64(), asmast_arch_x86.New386()} {
		tables := architecture.Rules().Tables
		for _, word := range tables.SortedInstructions() {
			expected := word[0] == 'J' || word == "CALL" || strings.HasPrefix(word, "LOOP") || word == "XBEGIN"
			assert.Equal(t, expected, tables.Instructions[word].Jump, word)
		}
		assert.Equal(t, "JEQ", tables.Instructions["JZ"].Canonical)
	}
}
