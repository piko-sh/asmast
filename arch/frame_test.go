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
	"piko.sh/asmast/architectures"
)

func TestFrameFactsMatchTheToolchain(t *testing.T) {
	t.Parallel()

	type want struct {
		stackPointer, goroutine, temporary, link, framePointerRegister string
		fixed                                                          int64
		noFrame                                                        int64
		hasNoFrame                                                     bool
		autoNosplit                                                    bool
		framePointer                                                   bool
	}
	cases := map[string]want{
		"amd64":   {stackPointer: "SP", goroutine: "R14", framePointerRegister: "BP", autoNosplit: true, framePointer: true},
		"386":     {stackPointer: "SP"},
		"arm64":   {stackPointer: "RSP", goroutine: "g", temporary: "R27", link: "R30", framePointerRegister: "R29", fixed: 8, noFrame: -8, hasNoFrame: true, autoNosplit: true, framePointer: true},
		"arm":     {stackPointer: "R13", goroutine: "g", temporary: "R11", link: "R14", fixed: 4, noFrame: -4, hasNoFrame: true},
		"riscv64": {stackPointer: "X2", goroutine: "g", temporary: "X31", link: "X1", fixed: 8, noFrame: -8, hasNoFrame: true},
		"loong64": {stackPointer: "R3", goroutine: "g", temporary: "R30", link: "R1", fixed: 8, autoNosplit: true},
		"ppc64le": {stackPointer: "R1", goroutine: "g", temporary: "R31", link: "LR", fixed: 32, noFrame: -8, hasNoFrame: true, autoNosplit: true},
		"s390x":   {stackPointer: "R15", goroutine: "g", temporary: "R10", link: "R14", fixed: 8, noFrame: -8, hasNoFrame: true, autoNosplit: true},
		"mips64":  {stackPointer: "R29", goroutine: "g", temporary: "R23", link: "R31", fixed: 8, noFrame: -8, hasNoFrame: true},
		"wasm":    {stackPointer: "SP", goroutine: "g"},
	}
	for goarch, want := range cases {
		tables := tablesOf(t, goarch)
		for role, expected := range map[arch.Role]string{arch.RoleSP: want.stackPointer, arch.RoleG: want.goroutine, arch.RoleTmp: want.temporary,
			arch.RoleLink: want.link, arch.RoleFramePointer: want.framePointerRegister} {
			name, ok := tables.RoleRegister(role)
			assert.Equal(t, expected != "", ok, "%s %s", goarch, role)
			if expected != "" {
				assert.Contains(t, append(tables.RoleNames(role), name), expected, "%s %s", goarch, role)
			}
		}
		assert.Equal(t, want.fixed, tables.FixedFrameSize(), goarch)
		noFrame, ok := tables.NoFrameValue()
		assert.Equal(t, want.hasNoFrame, ok, goarch)
		assert.Equal(t, want.noFrame, noFrame, goarch)
		assert.Equal(t, want.autoNosplit, tables.AutoNosplitLeaf(), goarch)
		assert.Equal(t, want.framePointer, tables.FramePointer(), goarch)
		assert.Equal(t, int64(128), tables.StackSmall(), goarch)
	}
	amd64 := tablesOf(t, "amd64")
	assert.Equal(t, int64(792), amd64.NosplitLimit("linux", false), "800 less the pushed return address")
	assert.Equal(t, int64(1592), amd64.NosplitLimit("linux", true))
	assert.Equal(t, int64(1592), tablesOf(t, "arm64").NosplitLimit("openbsd", false))
	assert.Equal(t, int64(792), tablesOf(t, "arm64").NosplitLimit("linux", false))
}

func TestFrameFactsOnNilTablesAreZero(t *testing.T) {
	t.Parallel()

	var tables *arch.Tables
	name, ok := tables.RoleRegister(arch.RoleSP)
	assert.False(t, ok)
	assert.Empty(t, name)
	assert.Nil(t, tables.RoleNames(arch.RoleSP))
	assert.Zero(t, tables.FixedFrameSize())
	noFrame, ok := tables.NoFrameValue()
	assert.False(t, ok)
	assert.Zero(t, noFrame)
	assert.Zero(t, tables.StackSmall())
	assert.Zero(t, tables.StackBig())
	assert.False(t, tables.AutoNosplitLeaf())
	assert.False(t, tables.FramePointer())
	assert.Zero(t, tables.NosplitLimit("linux", true))
}

func TestRoleNamesResolveThroughTheRoleConstant(t *testing.T) {
	t.Parallel()

	tables := newTestTables("role")
	tables.Constants = map[string]int64{string(arch.RoleSP): 10 + 1<<16, string(arch.RoleG): 10, string(arch.RoleTmp): 11}
	tables.RegisterNames[11] = "PRINTED"

	_, ok := tables.RoleRegister(arch.RoleSP)
	assert.False(t, ok)
	assert.Nil(t, tables.RoleNames(arch.RoleSP))
	name, ok := tables.RoleRegister(arch.RoleG)
	assert.True(t, ok)
	assert.Equal(t, "R0", name)
	assert.Equal(t, []string{"R0"}, tables.RoleNames(arch.RoleG))
	assert.Equal(t, []string{"PRINTED"}, tables.RoleNames(arch.RoleTmp))
}

func tablesOf(t *testing.T, goarch string) *arch.Tables {
	t.Helper()
	architecture, err := architectures.New(goarch)
	require.NoError(t, err, goarch)
	return architecture.Rules().Tables
}
