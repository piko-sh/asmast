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

package ast_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/ast"
)

func TestRegisterReferenceIsPrefixForm(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		reference ast.RegisterReference
		expected  bool
	}{
		{name: "plain name", reference: ast.RegisterReference{Name: "R10", Range: rangeOf(0, 1), Number: -1, Register: 10}, expected: false},
		{name: "prefix form", reference: ast.RegisterReference{Name: "R", Range: rangeOf(0, 4), Number: 10, Register: 10}, expected: true},
		{name: "prefix form numbered zero", reference: ast.RegisterReference{Name: "SPR", Range: rangeOf(0, 4), Number: 0, Register: 0}, expected: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.reference.IsPrefixForm())
			promoted := ast.Register{RegisterReference: testCase.reference, Prefix: 0}
			assert.Equal(t, testCase.expected, promoted.IsPrefixForm())
			assert.Equal(t, testCase.reference.Range, promoted.TokenRange())
		})
	}
}

func TestFrameSizeHasArguments(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		arguments int64
		expected  bool
	}{
		{name: "unknown", arguments: ast.ArgumentSizeUnknown, expected: false},
		{name: "zero", arguments: 0, expected: true},
		{name: "positive", arguments: 24, expected: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			frame := &ast.FrameSize{Range: rangeOf(0, 2), Frame: -8, Arguments: testCase.arguments}
			assert.Equal(t, testCase.expected, frame.HasArguments())
		})
	}
}
