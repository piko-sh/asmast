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
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/goasm"
)

func TestTailKeepsTheEnd(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		expected string
		writes   []string
		limit    int
	}{
		{name: "short writes fit", limit: 10, writes: []string{"ab", "cd"}, expected: "abcd"},
		{name: "writes overflow", limit: 4, writes: []string{"abc", "def"}, expected: "cdef"},
		{name: "one long write", limit: 3, writes: []string{"abcdef"}, expected: "def"},
		{name: "cut rune is dropped", limit: 2, writes: []string{"xé!"}, expected: "!"},
		{name: "non-positive limit keeps one byte", limit: 0, writes: []string{"abc"}, expected: "c"},
		{name: "nothing written", limit: 4, writes: nil, expected: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tail := goasm.NewTail(testCase.limit)
			for _, write := range testCase.writes {
				written, err := tail.Write([]byte(write))
				require.NoError(t, err)
				assert.Equal(t, len(write), written)
			}
			assert.Equal(t, testCase.expected, tail.String())
		})
	}
}

func TestTailConcurrentWrites(t *testing.T) {
	t.Parallel()

	tail := goasm.NewTail(16)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 100 {
				_, _ = tail.Write([]byte("xy"))
			}
		})
	}
	group.Wait()
	assert.Equal(t, strings.Repeat("xy", 8), tail.String())
}
