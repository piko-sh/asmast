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
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/goasm"
)

func TestOracleParse(t *testing.T) {
	running := oracle(t)

	path := writeFile(t, "TEXT ·f(SB), 4, $0-8\n\tMOVQ a+0(FP), AX\n\tMOVQ $1, (AX)(BX*3)\n\tFOO AX\n\tADDQ.Q AX, BX\n\tRET\n")
	response, err := running.Ask(t.Context(), goasm.Request{Mode: "parse", GOARCH: "amd64", File: path, PkgPath: "example", Defines: nil, Includes: nil, Shared: false, Dynlink: false})
	require.NoError(t, err)
	require.Empty(t, response.Panic)
	stages := map[int]string{}
	for _, reported := range response.Errors {
		stages[reported.Line] = reported.Stage
	}
	assert.Equal(t, map[int]string{3: "operand", 4: "parse", 5: "suffix"}, stages)
	require.GreaterOrEqual(t, len(response.Statements), 2)
	assert.Equal(t, []string{"a(FP)", "AX"}, response.Statements[1].Operands)
}

func TestOracleTokensAndFatal(t *testing.T) {
	running := oracle(t)

	path := writeFile(t, "#define A(x) x+1\nMOVQ $A(2), AX\n#define A 1\n")
	response, err := running.Ask(t.Context(), goasm.Request{Mode: "tokens", GOARCH: "amd64", File: path, PkgPath: "", Defines: nil, Includes: nil, Shared: false, Dynlink: false})
	require.NoError(t, err)
	assert.Contains(t, response.Fatal, "redefinition of macro: A")
	require.NotEmpty(t, response.Tokens)
	assert.Equal(t, "MOVQ", response.Tokens[1].Text)
}

func TestOracleAskCancelled(t *testing.T) {
	running := oracle(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := running.Ask(ctx, goasm.Request{Mode: "parse", GOARCH: "amd64", File: writeFile(t, "RET\n"), PkgPath: "", Defines: nil, Includes: nil, Shared: false, Dynlink: false})
	require.ErrorIs(t, err, context.Canceled)
	assert.Contains(t, err.Error(), "request cancelled")

	response, err := running.Ask(t.Context(), goasm.Request{Mode: "parse", GOARCH: "amd64", File: writeFile(t, "RET\n"), PkgPath: "", Defines: nil, Includes: nil, Shared: false, Dynlink: false})
	require.NoError(t, err)
	assert.Empty(t, response.Errors)
	require.Len(t, response.Statements, 1)
	assert.Equal(t, "RET", response.Statements[0].Word)
}
