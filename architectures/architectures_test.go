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

package architectures_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/architectures"
)

func TestEveryArchitecture(t *testing.T) {
	t.Parallel()

	families := map[string]arch.Family{
		"386": arch.FamilyI386, "amd64": arch.FamilyAMD64, "arm": arch.FamilyARM, "arm64": arch.FamilyARM64,
		"loong64": arch.FamilyLoong64, "mips": arch.FamilyMIPS, "mipsle": arch.FamilyMIPS, "mips64": arch.FamilyMIPS64,
		"mips64le": arch.FamilyMIPS64, "ppc64": arch.FamilyPPC64, "ppc64le": arch.FamilyPPC64, "riscv64": arch.FamilyRISCV64,
		"s390x": arch.FamilyS390X, "wasm": arch.FamilyWasm,
	}
	require.Equal(t, len(families), len(architectures.Supported()))
	for _, goarch := range architectures.Supported() {
		architecture, err := architectures.New(goarch)
		require.NoError(t, err)
		info := architecture.Info()
		assert.Equal(t, goarch, info.GOARCH)
		assert.Equal(t, families[goarch], info.Family, goarch)
		assert.NotEmpty(t, info.GoVersion)
		assert.NotEmpty(t, architecture.Rules().Tables.Instructions, goarch)
		assert.Contains(t, architecture.Rules().Tables.Instructions, "RET", goarch)
	}
	little, err := architectures.New("ppc64le")
	require.NoError(t, err)
	assert.False(t, little.Info().BigEndian)
	big, err := architectures.New("ppc64")
	require.NoError(t, err)
	assert.True(t, big.Info().BigEndian)
}

func TestUnknownArchitecture(t *testing.T) {
	t.Parallel()

	_, err := architectures.New("pdp11")
	require.ErrorIs(t, err, architectures.ErrUnknownArchitecture)
	assert.False(t, architectures.IsSupported("pdp11"))
}

func TestSharedReservesX3(t *testing.T) {
	t.Parallel()

	normal, err := architectures.New("riscv64")
	require.NoError(t, err)
	shared, err := architectures.New("riscv64", arch.WithShared(true))
	require.NoError(t, err)
	assert.Contains(t, normal.Rules().Tables.Registers, "X3")
	assert.NotContains(t, shared.Rules().Tables.Registers, "X3")
}

func TestTableSizes(t *testing.T) {
	t.Parallel()

	minimums := map[string]int{"amd64": 1500, "arm64": 1300, "riscv64": 900, "loong64": 700, "s390x": 700, "ppc64": 800, "wasm": 450, "arm": 130, "mips": 130}
	for goarch, minimum := range minimums {
		architecture, err := architectures.New(goarch)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(architecture.Rules().Tables.Instructions), minimum, goarch)
	}
}
