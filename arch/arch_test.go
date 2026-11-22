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

package arch_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
)

func TestTables(t *testing.T) {
	t.Parallel()

	tables := &arch.Tables{
		Instructions:    map[string]arch.Instruction{"B": {Canonical: "B", Suffixes: nil, Jump: true}, "A": {Canonical: "A", Suffixes: nil, Jump: false}},
		Registers:       map[string]int16{"R0": 10},
		RegisterNames:   map[int16]string{10: "R0"},
		Prefixes:        map[string][]arch.NumberRange{"R": {{First: 0, Last: 15, Register: 10}}},
		SpecialOperands: nil,
		Constants:       map[string]int64{"REG_R0": 10},
		GOARCH:          "test",
		GoVersion:       "go0",
		PointerSize:     8,
		Family:          arch.FamilyARM,
		BigEndian:       false,
	}
	register, ok := tables.RegisterNumber("R", 3)
	assert.True(t, ok)
	assert.Equal(t, int16(13), register)
	_, ok = tables.RegisterNumber("R", 16)
	assert.False(t, ok)
	assert.Equal(t, "R0", tables.RegisterName(10))
	assert.Equal(t, []string{"A", "B"}, tables.SortedInstructions())
	constant, err := tables.Constant("REG_R0")
	require.NoError(t, err)
	assert.Equal(t, int16(10), constant)
	_, err = tables.Constant("REG_MISSING")
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	inside, err := tables.Within(12, "REG_R0", "REG_R0")
	require.NoError(t, err)
	assert.False(t, inside)
	_, err = tables.Within(12, "REG_R0", "REG_MISSING")
	require.ErrorIs(t, err, arch.ErrMissingConstant)

	clone := tables.Clone()
	clone.Registers["R1"] = 11
	assert.NotContains(t, tables.Registers, "R1")
	assert.Equal(t, "ARM", arch.FamilyARM.String())
}

func TestFamilyString(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		family   arch.Family
	}{
		{name: "amd64", family: arch.FamilyAMD64, expected: "AMD64"},
		{name: "386", family: arch.FamilyI386, expected: "I386"},
		{name: "arm", family: arch.FamilyARM, expected: "ARM"},
		{name: "arm64", family: arch.FamilyARM64, expected: "ARM64"},
		{name: "loong64", family: arch.FamilyLoong64, expected: "Loong64"},
		{name: "mips", family: arch.FamilyMIPS, expected: "MIPS"},
		{name: "mips64", family: arch.FamilyMIPS64, expected: "MIPS64"},
		{name: "ppc64", family: arch.FamilyPPC64, expected: "PPC64"},
		{name: "riscv64", family: arch.FamilyRISCV64, expected: "RISCV64"},
		{name: "s390x", family: arch.FamilyS390X, expected: "S390X"},
		{name: "wasm", family: arch.FamilyWasm, expected: "Wasm"},
		{name: "zero value", family: arch.Family(0), expected: "family(0)"},
		{name: "past the end", family: arch.FamilyWasm + 1, expected: "family(12)"},
		{name: "largest value", family: arch.Family(255), expected: "family(255)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.family.String())
		})
	}
}

func TestRegisterNumberRanges(t *testing.T) {
	t.Parallel()

	tables := newTestTables("ranges")
	tables.Prefixes = map[string][]arch.NumberRange{
		"R": {{First: 0, Last: 3, Register: 100}, {First: 8, Last: 9, Register: 200}},
	}
	testCases := []struct {
		name     string
		prefix   string
		number   int
		expected int16
		found    bool
	}{
		{name: "first of first range", prefix: "R", number: 0, expected: 100, found: true},
		{name: "last of first range", prefix: "R", number: 3, expected: 103, found: true},
		{name: "gap between ranges", prefix: "R", number: 5, expected: 0, found: false},
		{name: "first of second range", prefix: "R", number: 8, expected: 200, found: true},
		{name: "last of second range", prefix: "R", number: 9, expected: 201, found: true},
		{name: "negative", prefix: "R", number: -1, expected: 0, found: false},
		{name: "past the end", prefix: "R", number: 10, expected: 0, found: false},
		{name: "unknown prefix", prefix: "F", number: 0, expected: 0, found: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, found := tables.RegisterNumber(testCase.prefix, testCase.number)
			assert.Equal(t, testCase.found, found)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestRegisterNameUnknown(t *testing.T) {
	t.Parallel()

	tables := newTestTables("names")
	assert.Equal(t, "R0", tables.RegisterName(10))
	assert.Equal(t, "R???11", tables.RegisterName(11))
	assert.Equal(t, "R???-1", tables.RegisterName(-1))
}

func TestWithin(t *testing.T) {
	t.Parallel()

	tables := newTestTables("within")
	tables.Constants = map[string]int64{"REG_LOW": 10, "REG_HIGH": 20}
	testCases := []struct {
		name     string
		register int16
		expected bool
	}{
		{name: "below", register: 9, expected: false},
		{name: "low bound", register: 10, expected: true},
		{name: "inside", register: 15, expected: true},
		{name: "high bound", register: 20, expected: true},
		{name: "above", register: 21, expected: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual, err := tables.Within(testCase.register, "REG_LOW", "REG_HIGH")
			require.NoError(t, err)
			assert.Equal(t, testCase.expected, actual)
		})
	}
}

func TestRangeResolvesBothBounds(t *testing.T) {
	t.Parallel()

	tables := newTestTables("range")
	tables.Constants = map[string]int64{"REG_LOW": 10, "REG_HIGH": 20, "REG_HUGE": 40000}
	testCases := []struct {
		sentinel      error
		name          string
		low           string
		high          string
		expectedFirst int16
		expectedLast  int16
	}{
		{name: "both present", low: "REG_LOW", high: "REG_HIGH", expectedFirst: 10, expectedLast: 20, sentinel: nil},
		{name: "missing low", low: "REG_MISSING", high: "REG_HIGH", expectedFirst: 0, expectedLast: 0, sentinel: arch.ErrMissingConstant},
		{name: "missing high", low: "REG_LOW", high: "REG_MISSING", expectedFirst: 0, expectedLast: 0, sentinel: arch.ErrMissingConstant},
		{name: "high out of range", low: "REG_LOW", high: "REG_HUGE", expectedFirst: 0, expectedLast: 0, sentinel: arch.ErrConstantOutOfRange},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			first, last, err := tables.Range(testCase.low, testCase.high)
			if testCase.sentinel != nil {
				require.ErrorIs(t, err, testCase.sentinel)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, testCase.expectedFirst, first)
			assert.Equal(t, testCase.expectedLast, last)
		})
	}
}

func TestWithinMissingLow(t *testing.T) {
	t.Parallel()

	tables := newTestTables("within")
	inside, err := tables.Within(10, "REG_MISSING", "REG_R0")
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	assert.False(t, inside)
	assert.Equal(t, "arch: architecture tables lack a constant: within lacks REG_MISSING", err.Error())
}

func TestConstantNarrows(t *testing.T) {
	t.Parallel()

	tables := newTestTables("constant")
	tables.Constants = map[string]int64{"REG_NEGATIVE": -5, "REG_LARGE": 32767}
	negative, err := tables.Constant("REG_NEGATIVE")
	require.NoError(t, err)
	assert.Equal(t, int16(-5), negative)
	large, err := tables.Constant("REG_LARGE")
	require.NoError(t, err)
	assert.Equal(t, int16(32767), large)
}

func TestConstantOutOfRange(t *testing.T) {
	t.Parallel()

	tables := newTestTables("range")
	tables.Constants = map[string]int64{"TOO_HIGH": 40000, "TOO_LOW": -40000}
	_, err := tables.Constant("TOO_HIGH")
	require.ErrorIs(t, err, arch.ErrConstantOutOfRange)
	_, err = tables.Constant("TOO_LOW")
	require.ErrorIs(t, err, arch.ErrConstantOutOfRange)
}

func TestTablesNilSafe(t *testing.T) {
	t.Parallel()

	var tables *arch.Tables
	_, ok := tables.RegisterNumber("R", 0)
	assert.False(t, ok)
	assert.Equal(t, "R???5", tables.RegisterName(5))
	assert.Nil(t, tables.SortedInstructions())
	assert.Nil(t, tables.Clone())
	_, err := tables.Constant("ANY")
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	_, err = tables.Within(0, "LOW", "HIGH")
	require.ErrorIs(t, err, arch.ErrMissingConstant)
	_, _, err = tables.Range("LOW", "HIGH")
	require.ErrorIs(t, err, arch.ErrMissingConstant)
}

func TestCloneIsDeep(t *testing.T) {
	t.Parallel()

	tables := newTestTables("original")
	tables.Instructions["B"] = arch.Instruction{Canonical: "B", Suffixes: []string{"S"}, Jump: true}
	tables.SpecialOperands = map[string]string{"KEEP": "KEEP"}
	clone := tables.Clone()
	clone.GOARCH = "clone"
	clone.BigEndian = true
	clone.Instructions["C"] = arch.Instruction{Canonical: "C", Suffixes: nil, Jump: false}
	clone.Instructions["B"].Suffixes[0] = "MUTATED"
	clone.RegisterNames[11] = "R1"
	clone.Prefixes["F"] = nil
	clone.Prefixes["R"][0].Last = 99
	clone.SpecialOperands["DROP"] = "DROP"
	clone.Constants["REG_R1"] = 11

	assert.Equal(t, "original", tables.GOARCH)
	assert.False(t, tables.BigEndian)
	assert.NotContains(t, tables.Instructions, "C")
	assert.Equal(t, []string{"S"}, tables.Instructions["B"].Suffixes)
	assert.NotContains(t, tables.RegisterNames, int16(11))
	assert.NotContains(t, tables.Prefixes, "F")
	assert.Equal(t, 15, tables.Prefixes["R"][0].Last)
	assert.NotContains(t, tables.SpecialOperands, "DROP")
	assert.NotContains(t, tables.Constants, "REG_R1")
	assert.Equal(t, tables.Family, clone.Family)
	assert.Equal(t, tables.PointerSize, clone.PointerSize)
	assert.Equal(t, tables.GoVersion, clone.GoVersion)
}

func TestSortedInstructionsEmpty(t *testing.T) {
	t.Parallel()

	tables := newTestTables("empty")
	tables.Instructions = nil
	assert.Empty(t, tables.SortedInstructions())
}

func newTestTables(goarch string) *arch.Tables {
	return &arch.Tables{
		Instructions:    map[string]arch.Instruction{"B": {Canonical: "B", Suffixes: nil, Jump: true}, "A": {Canonical: "A", Suffixes: nil, Jump: false}},
		Registers:       map[string]int16{"R0": 10},
		RegisterNames:   map[int16]string{10: "R0"},
		Prefixes:        map[string][]arch.NumberRange{"R": {{First: 0, Last: 15, Register: 10}}},
		SpecialOperands: nil,
		Constants:       map[string]int64{"REG_R0": 10},
		GOARCH:          goarch,
		GoVersion:       "go0",
		PointerSize:     8,
		Family:          arch.FamilyARM,
		BigEndian:       false,
	}
}
