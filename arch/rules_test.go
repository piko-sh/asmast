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

func TestArchitecture(t *testing.T) {
	t.Parallel()

	tables := newTestTables("base")
	tables.BigEndian = true
	tables.PointerSize = 4
	rules := arch.PlainRulesFor(nil, tables, nil)
	base := arch.New(rules)

	assert.Equal(t, rules, base.Rules())
	mutated := base.Rules()
	mutated.Name = "changed"
	assert.Equal(t, "base", base.Rules().Name)
	assert.Equal(t, arch.Info{
		GOARCH:      "base",
		GoVersion:   "go0",
		PointerSize: 4,
		Family:      arch.FamilyARM,
		BigEndian:   true,
	}, base.Info())

	var nilArch *arch.Architecture
	assert.Nil(t, nilArch.Rules())
	assert.Equal(t, arch.Info{}, nilArch.Info())
	assert.Nil(t, arch.New(nil).Rules().Tables)
}

func TestBaseInfoFollowsTables(t *testing.T) {
	t.Parallel()

	tables := newTestTables("before")
	base := arch.New(arch.PlainRulesFor(nil, tables, nil))
	tables.GOARCH = "after"

	assert.Equal(t, "after", base.Info().GOARCH)
}

func TestJumpMnemonicsAreCopied(t *testing.T) {
	t.Parallel()

	rules := arch.PlainRulesFor(nil, newTestTables("jump"), nil)
	rules.Jump.FirstOperandTwoArgs = []string{"ADR", "ADRP"}
	base := arch.New(rules)
	rules.Jump.FirstOperandTwoArgs[0] = "CHANGED_BEFORE"
	base.Rules().Jump.FirstOperandTwoArgs[1] = "CHANGED_AFTER"

	assert.Equal(t, []string{"ADR", "ADRP"}, base.Rules().Jump.FirstOperandTwoArgs)
}
