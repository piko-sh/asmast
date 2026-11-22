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

func TestWordAndOperandsOf(t *testing.T) {
	t.Parallel()

	first := register("AX", 1)
	second := register("BX", 2)
	operands := []ast.Operand{first, second}
	symbol := memory(nil, 1, 4)

	testCases := []struct {
		statement        ast.Statement
		name             string
		expectedWord     string
		expectedOperands []ast.Operand
	}{
		{
			statement:        &ast.Label{Name: "loop", Range: rangeOf(0, 2)},
			name:             "label",
			expectedWord:     "",
			expectedOperands: nil,
		},
		{
			statement: &ast.Instruction{
				Mnemonic: "JZ", Canonical: "JEQ", Suffixes: nil, Operands: operands, Range: rangeOf(0, 3), Jump: true,
			},
			name:             "instruction uses the mnemonic as written",
			expectedWord:     "JZ",
			expectedOperands: operands,
		},
		{
			statement: &ast.Text{
				Symbol: symbol, Flags: nil, Frame: nil, Operands: operands, Range: rangeOf(0, 3), FlagsValue: 0,
			},
			name:             "text",
			expectedWord:     "TEXT",
			expectedOperands: operands,
		},
		{
			statement:        &ast.Data{Target: nil, Value: second, Operands: operands, Range: rangeOf(0, 3)},
			name:             "data",
			expectedWord:     "DATA",
			expectedOperands: operands,
		},
		{
			statement: &ast.Globl{
				Symbol: symbol, Flags: nil, Size: second, Operands: operands, Range: rangeOf(0, 3), FlagsValue: 0, SizeValue: 8,
			},
			name:             "globl",
			expectedWord:     "GLOBL",
			expectedOperands: operands,
		},
		{
			statement:        &ast.Pcdata{Key: first, Value: second, Operands: operands, Range: rangeOf(0, 3)},
			name:             "pcdata",
			expectedWord:     "PCDATA",
			expectedOperands: operands,
		},
		{
			statement:        &ast.Funcdata{Index: first, Symbol: second, Operands: operands, Range: rangeOf(0, 3)},
			name:             "funcdata",
			expectedWord:     "FUNCDATA",
			expectedOperands: operands,
		},
		{
			statement:        &ast.Pcalign{Alignment: first, Operands: operands[:1], Range: rangeOf(0, 2)},
			name:             "pcalign",
			expectedWord:     "PCALIGN",
			expectedOperands: operands[:1],
		},
		{
			statement:        &ast.BadStatement{Mnemonic: "BOGUS", Operands: operands, Range: rangeOf(0, 3)},
			name:             "bad statement with a word",
			expectedWord:     "BOGUS",
			expectedOperands: operands,
		},
		{
			statement:        &ast.BadStatement{Mnemonic: "", Operands: nil, Range: rangeOf(0, 1)},
			name:             "bad statement without a word",
			expectedWord:     "",
			expectedOperands: nil,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expectedWord, ast.Word(testCase.statement))
			assert.Equal(t, testCase.expectedOperands, ast.OperandsOf(testCase.statement))
		})
	}
}
