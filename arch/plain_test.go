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

func TestPlainRulesForTurnsEveryCapabilityOff(t *testing.T) {
	t.Parallel()

	tables := newTestTables("plain")
	rules := arch.PlainRulesFor(nil, tables, nil)

	assert.Same(t, tables, rules.Tables)
	assert.Equal(t, "plain", rules.Name)
	assert.Equal(t, arch.ShiftNone, rules.Shift)
	assert.Equal(t, arch.ListNone, rules.List)
	assert.False(t, rules.Suffixes)
	assert.False(t, rules.Extensions)
	assert.False(t, rules.PairComma)
	assert.False(t, rules.PairPlus)
	assert.True(t, rules.ScaledIndex)
	assert.True(t, rules.ScaleOnly)
	assert.False(t, rules.SVE)
	assert.False(t, rules.SpecialOperands)
	assert.False(t, rules.RegisterGInLists)
	assert.Nil(t, rules.Hooks.Suffix)
	assert.Nil(t, rules.Hooks.Shift)
	assert.Nil(t, rules.Hooks.Extension)
	assert.Nil(t, rules.Hooks.ListArrangement)
	assert.Nil(t, rules.Hooks.ListCount)
}

func TestPlainRulesForReturnsIndependentRules(t *testing.T) {
	t.Parallel()

	tables := newTestTables("plain")
	first := arch.PlainRulesFor(nil, tables, tables)
	second := arch.PlainRulesFor(nil, tables, tables)
	first.Suffixes = true

	assert.NotSame(t, first, second)
	assert.False(t, second.Suffixes)
}

func TestPlainRulesForNilTablesHasNoName(t *testing.T) {
	t.Parallel()

	rules := arch.PlainRulesFor(nil, nil, nil)
	assert.Nil(t, rules.Tables)
	assert.Empty(t, rules.Name)
}
