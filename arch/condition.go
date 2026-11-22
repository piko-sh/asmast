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

import (
	"strings"
)

// ConditionTable maps condition and flag suffixes to their bit patterns.
type ConditionTable struct {
	// Flags holds suffixes that OR into the bits, such as S or W.
	Flags map[string]uint8

	// Conditions holds suffixes that replace the condition field, such as EQ.
	Conditions map[string]uint8

	// ConditionMask is the condition field's mask.
	ConditionMask uint8
}

// ParseCondition combines dotted suffixes such as ".EQ.S".
//
// Flags accumulate and each condition replaces the masked bits. An empty suffix or a
// single dot sets no bits.
//
// Takes suffix (string) which is the suffix, with or without a leading dot.
// Takes table (ConditionTable) which defines the names.
//
// Returns uint8 which holds the combined bits, or zero for an unknown name.
// Returns bool which is false when a name is unknown.
func ParseCondition(suffix string, table ConditionTable) (uint8, bool) {
	suffix = strings.TrimPrefix(suffix, ".")
	if suffix == "" {
		return 0, true
	}
	bits := uint8(0)
	for name := range strings.SplitSeq(suffix, ".") {
		if flag, present := table.Flags[name]; present {
			bits |= flag
			continue
		}
		if condition, present := table.Conditions[name]; present {
			bits = (bits &^ table.ConditionMask) | condition
			continue
		}
		return 0, false
	}
	return bits, true
}
