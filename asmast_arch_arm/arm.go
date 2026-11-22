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

package asmast_arch_arm

import (
	"fmt"

	"piko.sh/asmast/arch"
)

const (
	// conditionMask selects the four ARM condition bits.
	conditionMask = 0x0f

	// bitS is arm.C_SBIT.
	bitS = 1 << 4

	// bitP is arm.C_PBIT.
	bitP = 1 << 5

	// bitW is arm.C_WBIT.
	bitW = 1 << 6

	// bitF is arm.C_FBIT.
	bitF = 1 << 7

	// bitU is arm.C_UBIT.
	bitU = 1 << 7
)

var (
	// conditions maps ARM flag and condition names to their bit patterns.
	conditions = arch.ConditionTable{
		Flags: map[string]uint8{"U": bitU, "S": bitS, "W": bitW, "P": bitP, "PW": bitW | bitP, "WP": bitW | bitP},
		Conditions: map[string]uint8{
			"EQ": 0, "NE": 1, "CS": 2, "HS": 2, "CC": 3, "LO": 3, "MI": 4, "PL": 5, "VS": 6, "VC": 7,
			"HI": 8, "LS": 9, "GE": 10, "LT": 11, "GT": 12, "LE": 13, "AL": 14,
			"F":   bitF,
			"IBW": bitW | bitP | bitU, "IAW": bitW | bitU, "DBW": bitW | bitP, "DAW": bitW,
			"IB": bitP | bitU, "IA": bitU, "DB": bitP, "DA": 0,
		},
		ConditionMask: conditionMask,
	}
)

// New returns the arm architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes arm.
func New(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesArm, tablesArmShared)
	rules.Hooks.Suffix = suffix
	rules.Shift = arch.ShiftARM
	rules.List = arch.ListARM
	rules.Suffixes = true
	rules.PairComma = true
	rules.RegisterGInLists = true
	return arch.New(rules)
}

// suffix checks ARM condition and flag suffixes.
//
// Takes text (string) which is the suffix with its leading dots.
//
// Returns error which carries the Go toolchain's message for an invalid suffix.
func suffix(_ string, _ arch.Instruction, text string) error {
	if _, ok := arch.ParseCondition(text, conditions); !ok {
		return fmt.Errorf("unrecognized condition code .%q", text)
	}
	return nil
}
