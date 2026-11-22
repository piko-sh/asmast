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

func TestWithSharedSelectsTheSharedTables(t *testing.T) {
	t.Parallel()

	normal := newTestTables("normal")
	shared := newTestTables("shared")
	testCases := []struct {
		name     string
		options  []arch.Option
		expected bool
	}{
		{name: "no options leaves shared off", options: nil, expected: false},
		{name: "shared on", options: []arch.Option{arch.WithShared(true)}, expected: true},
		{name: "shared off explicitly", options: []arch.Option{arch.WithShared(false)}, expected: false},
		{name: "last option wins", options: []arch.Option{arch.WithShared(true), arch.WithShared(false)}, expected: false},
		{name: "later shared overrides earlier off", options: []arch.Option{arch.WithShared(false), arch.WithShared(true)}, expected: true},
		{name: "nil options are skipped", options: []arch.Option{nil, arch.WithShared(true)}, expected: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			rules := arch.PlainRulesFor(testCase.options, normal, shared)
			if testCase.expected {
				assert.Same(t, shared, rules.Tables)
				assert.Equal(t, "shared", rules.Name)
			} else {
				assert.Same(t, normal, rules.Tables)
				assert.Equal(t, "normal", rules.Name)
			}
		})
	}
}
