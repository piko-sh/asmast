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

package asmast_arch_arm64

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
)

func TestValidatorReportsMissingConstantsFromEveryHook(t *testing.T) {
	t.Parallel()

	tables := tablesArm64.Clone()
	tables.Constants = map[string]int64{"REG_R0": tables.Constants["REG_R0"], "REG_R31": tables.Constants["REG_R31"]}
	checker := newValidator(tables)
	vector := tables.Registers["V0"]

	err := checker.extension(arch.Operand{Name: "V0", Register: vector, Memory: false}, "S4", 0, false, false)
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.Contains(t, err.Error(), "REG_Z0")
	err = checker.shift(tables.Registers["R1"])
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.Contains(t, err.Error(), "REG_Z0")

	empty := tablesArm64.Clone()
	empty.Constants = nil
	err = newValidator(empty).shift(tables.Registers["R1"])
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.Contains(t, err.Error(), "REG_R0")
}

func TestClassOrder(t *testing.T) {
	t.Parallel()

	checker := newValidator(tablesArm64)
	testCases := []struct {
		name     string
		register string
		expected registerClass
	}{
		{name: "general", register: "R5", expected: classGeneral},
		{name: "scalable", register: "Z5", expected: classScalable},
		{name: "predicate", register: "P5", expected: classPredicate},
		{name: "predicate as counter", register: "PN5", expected: classPredicate},
		{name: "vector", register: "V5", expected: classVector},
		{name: "floating point", register: "F5", expected: classOther},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, err := checker.class(tablesArm64.Registers[testCase.register])
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}
