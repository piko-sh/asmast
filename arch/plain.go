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

package arch

// PlainRulesFor allows scaled indexes with or without a base register. The rules reject
// suffixes, shifts, extensions, pairs and lists.
//
// Takes options ([]Option) which configure the architecture.
// Takes normal (*Tables) which is the default table.
// Takes shared (*Tables) which is the table for -shared and -dynlink.
//
// Returns *Rules which shares the selected tables.
func PlainRulesFor(options []Option, normal, shared *Tables) *Rules {
	tables := normal
	if newConfig(options).Shared {
		tables = shared
	}
	name := ""
	if tables != nil {
		name = tables.GOARCH
	}
	return &Rules{
		Hooks: Hooks{
			Suffix:          nil,
			Shift:           nil,
			Extension:       nil,
			ListArrangement: nil,
			ListCount:       nil,
		},
		Tables:           tables,
		Name:             name,
		Jump:             JumpRule{FirstOperandTwoArgs: nil, ThreeOperands: false, ThreeOperandsConstantFirst: false, FourOperands: false},
		Shift:            ShiftNone,
		List:             ListNone,
		Suffixes:         false,
		Extensions:       false,
		PairComma:        false,
		PairPlus:         false,
		ScaledIndex:      true,
		ScaleOnly:        true,
		SVE:              false,
		SpecialOperands:  false,
		RegisterGInLists: false,
	}
}
