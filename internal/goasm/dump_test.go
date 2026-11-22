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

package goasm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/goasm"
)

func TestDump(t *testing.T) {
	if testing.Short() {
		t.Skip("dump needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	dump, toolchain, err := goasm.RunDump(t.Context())
	require.NoError(t, err)
	assert.Equal(t, dump.Version, toolchain.Version)
	assert.Contains(t, dump.KnownExperiments, "regabiargs")
	assert.Len(t, dump.Architectures, 28)
	assert.Contains(t, dump.AllowABI, "runtime")
	for _, architecture := range dump.Architectures {
		if architecture.GOARCH == "wasm" && !architecture.Shared {
			assert.True(t, architecture.Instructions["BrIf"].Jump)
			assert.Contains(t, architecture.Registers, "R0")
		}
	}
}
