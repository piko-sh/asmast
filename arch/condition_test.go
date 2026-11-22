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

	"piko.sh/asmast/arch"
)

func TestParseConditionReadsEveryDottedSuffix(t *testing.T) {
	t.Parallel()

	table := arch.ConditionTable{Flags: map[string]uint8{"S": 16}, Conditions: map[string]uint8{"EQ": 0, "NE": 1}, ConditionMask: 15}
	bits, ok := arch.ParseCondition(".NE.S", table)
	assert.True(t, ok)
	assert.Equal(t, uint8(17), bits)
	_, ok = arch.ParseCondition(".XX", table)
	assert.False(t, ok)
	bits, ok = arch.ParseCondition("", table)
	assert.True(t, ok)
	assert.Equal(t, uint8(0), bits)
}
