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

package decode_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestX86SpellingFollowsTheGoAssembler(t *testing.T) {
	t.Parallel()

	runs := expand(t, "amd64", `TEXT ·f(SB), $0-0
	BYTE $0x0F; BYTE $0xB6; BYTE $0x02
	BYTE $0x4C; BYTE $0x0F; BYTE $0x49; BYTE $0xC8
	BYTE $0x41; BYTE $0x0F; BYTE $0x97; BYTE $0xC1
	BYTE $0xF3; BYTE $0x0F; BYTE $0x6F; BYTE $0x02
	BYTE $0xF3; BYTE $0x48; BYTE $0x0F; BYTE $0xBC; BYTE $0xF0
	BYTE $0x48; BYTE $0x63; BYTE $0xC1
	RET
`)
	require.Len(t, runs, 1)
	assert.Equal(t, []string{"MOVBLZX", "CMOVQPL", "SETHI", "MOVOU", "TZCNTQ", "MOVLQSX"}, texts(runs[0]))
}
