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

package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlabGrowsUpToItsMaximumAndHandsOutDistinctSlots(t *testing.T) {
	t.Parallel()

	slots := newSlab[int](maximumSmallNodeSlab)
	seen := map[*int]bool{}
	for range 4 * maximumSmallNodeSlab {
		slot := slots.next()
		assert.False(t, seen[slot], "every slot is distinct")
		seen[slot] = true
	}
	assert.Equal(t, maximumSmallNodeSlab, slots.nextSize, "growth stops at the maximum")
}

func TestOperandSlicesShareAChunkButNotTheirCapacity(t *testing.T) {
	t.Parallel()

	arena := newNodeArena()
	assert.Empty(t, arena.operands(0))
	first := arena.operands(2)
	second := arena.operands(2)
	assert.Equal(t, 2, cap(first), "a slice cannot grow into its neighbour")
	first = append(first, nil, nil)
	second = append(second, nil)
	assert.Len(t, first, 2)
	assert.Len(t, second, 1)
	large := arena.operands(maximumOperandSlab + 1)
	assert.Equal(t, maximumOperandSlab+1, cap(large), "an oversized request gets its own slice")
}
