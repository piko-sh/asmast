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

package parser_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
)

func spanning(register *ast.RegisterReference, end int) *ast.RegisterReference {
	copied := *register
	copied.End = end
	return &copied
}

func TestOperandNodes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		expected func(t *testing.T) []ast.Operand
		name     string
		goarch   string
		input    string
	}{
		{
			name:   "arm shifted register with base",
			goarch: "arm",
			input:  "MOVW R1<<1(R3), R2\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.ShiftedRegister{
						Count:         literal("1", 3, 1),
						CountRegister: nil,
						Base:          reference(t, "arm", "R3", 5),
						Register:      *reference(t, "arm", "R1", 1),
						Start:         1, End: 7,
						CountValue: 1,
						Operator:   token.LeftShift,
					},
					&ast.Register{RegisterReference: *reference(t, "arm", "R2", 8), Prefix: 0},
				}
			},
		},
		{
			name:   "arm register shifted by register",
			goarch: "arm",
			input:  "MOVW R1@>R2, R3\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.ShiftedRegister{
						Count:         nil,
						CountRegister: reference(t, "arm", "R2", 3),
						Base:          nil,
						Register:      *reference(t, "arm", "R1", 1),
						Start:         1, End: 4,
						CountValue: 0,
						Operator:   token.Rotate,
					},
					&ast.Register{RegisterReference: *reference(t, "arm", "R3", 5), Prefix: 0},
				}
			},
		},
		{
			name:   "arm register pair",
			goarch: "arm",
			input:  "MULLU R1, (R2, R3)\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.Register{RegisterReference: *reference(t, "arm", "R1", 1), Prefix: 0},
					&ast.RegisterPair{
						First:  *reference(t, "arm", "R2", 4),
						Second: *reference(t, "arm", "R3", 6),
						Start:  3, End: 8,
						Separator: ',',
					},
				}
			},
		},
		{
			name:   "arm64 lane",
			goarch: "arm64",
			input:  "VMOV V1.S[2], R3\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.ExtendedRegister{
						Extension: "S",
						Register:  *reference(t, "arm64", "V1", 1),
						Start:     1, End: 7,
						Shift:    0,
						Index:    2,
						HasShift: false,
						HasIndex: true,
					},
					&ast.Register{RegisterReference: *reference(t, "arm64", "R3", 8), Prefix: 0},
				}
			},
		},
		{
			name:   "arm64 extended register",
			goarch: "arm64",
			input:  "ADD R1.UXTW<<2, R2, R3\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.ExtendedRegister{
						Extension: "UXTW",
						Register:  *reference(t, "arm64", "R1", 1),
						Start:     1, End: 6,
						Shift:    2,
						Index:    0,
						HasShift: true,
						HasIndex: false,
					},
					&ast.Register{RegisterReference: *reference(t, "arm64", "R2", 7), Prefix: 0},
					&ast.Register{RegisterReference: *reference(t, "arm64", "R3", 9), Prefix: 0},
				}
			},
		},
		{
			name:   "arm64 special operand",
			goarch: "arm64",
			input:  "PRFM (R0), PLDL1KEEP\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.Memory{
						Symbol:           nil,
						Offset:           nil,
						Base:             reference(t, "arm64", "R0", 2),
						Index:            nil,
						Pseudo:           "",
						BaseArrangement:  "",
						IndexExtension:   "",
						IndexArrangement: "",
						IndexModifier:    "",
						Start:            1, End: 4,
						OffsetValue: 0,
						Scale:       0,
						IndexShift:  0,
						Prefix:      0,
						Scalable:    false,
					},
					&ast.SpecialOperand{Name: "PLDL1KEEP", Canonical: "PLDL1KEEP", Start: 5, End: 6},
				}
			},
		},
		{
			name:   "arm64 sve forms",
			goarch: "arm64",
			input:  "ZLD1D (-VL*3)(R0), [Z0.D-Z3.D], [P1, $2](P2.B)\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.VectorLengthMultiple{
						Operand: &ast.Memory{
							Symbol:           nil,
							Offset:           nil,
							Base:             reference(t, "arm64", "R0", 8),
							Index:            nil,
							Pseudo:           "",
							BaseArrangement:  "",
							IndexExtension:   "",
							IndexArrangement: "",
							IndexModifier:    "",
							Start:            7, End: 10,
							OffsetValue: 0,
							Scale:       0,
							IndexShift:  0,
							Prefix:      0,
							Scalable:    false,
						},
						Start: 1, End: 10,
						Multiplier: -3,
					},
					&ast.RegisterList{
						Items: []ast.RegisterListItem{{
							Arrangement:     "D",
							HighArrangement: "D",
							High:            reference(t, "arm64", "Z3", 16),
							Low:             *reference(t, "arm64", "Z0", 12),
						}},
						Start: 11, End: 20,
					},
					&ast.PredicateSelect{
						Arrangement: "B",
						Select:      *reference(t, "arm64", "P1", 22),
						Predicate:   *reference(t, "arm64", "P2", 28),
						Start:       21, End: 32,
						Index: 2,
					},
				}
			},
		},
		{
			name:   "ppc64 numbered register",
			goarch: "ppc64",
			input:  "MOVD SPR(269), R3\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				special := spanning(reference(t, "ppc64", "R3", 1), 5)
				special.Name = "SPR"
				special.Number = 269
				architecture, err := architectures.New("ppc64")
				require.NoError(t, err)
				register, ok := architecture.Rules().Tables.RegisterNumber("SPR", 269)
				require.True(t, ok)
				special.Register = register
				return []ast.Operand{
					&ast.Register{RegisterReference: *special, Prefix: 0},
					&ast.Register{RegisterReference: *reference(t, "ppc64", "R3", 6), Prefix: 0},
				}
			},
		},
		{
			name:   "amd64 register range",
			goarch: "amd64",
			input:  "VP4DPWSSD Z5, [Z10-Z13], K1, Z1\n",
			expected: func(t *testing.T) []ast.Operand {
				t.Helper()
				return []ast.Operand{
					&ast.Register{RegisterReference: *reference(t, "amd64", "Z5", 1), Prefix: 0},
					&ast.RegisterList{
						Items: []ast.RegisterListItem{{
							Arrangement:     "",
							HighArrangement: "",
							High:            reference(t, "amd64", "Z13", 6),
							Low:             *reference(t, "amd64", "Z10", 4),
						}},
						Start: 3, End: 8,
					},
					&ast.Register{RegisterReference: *reference(t, "amd64", "K1", 9), Prefix: 0},
					&ast.Register{RegisterReference: *reference(t, "amd64", "Z1", 11), Prefix: 0},
				}
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, operands := cleanOperands(t, testCase.goarch, testCase.input)
			assert.Equal(t, testCase.expected(t), operands)
		})
	}
}
