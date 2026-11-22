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

package fuzz

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/corpus"
)

var (
	errCheckFailed      = errors.New("oracle unavailable")
	errCampaignDeadline = errors.New("campaign deadline")
)

func badLineCheck(lines []string) ([]corpus.Mismatch, bool, error) {
	if slices.Contains(lines, "BAD") {
		return []corpus.Mismatch{{Kind: "operand", Detail: "disagrees", Line: 0}}, false, nil
	}
	return nil, false, nil
}

func TestMinimiseReducesToTheDisagreeingLine(t *testing.T) {
	t.Parallel()

	lines := []string{"one", "BAD", "two", "three", "four"}
	mismatches, _, _ := badLineCheck(lines)
	minimal, final, err := minimise(t.Context(), lines, mismatches, finalCallCheck(0, nil, false))
	require.NoError(t, err)
	assert.Equal(t, []string{"BAD", "four"}, minimal)
	assert.Equal(t, mismatches, final)
}

func TestMinimiseKeepsTheUnminimisedFindingWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		cancelAfter int
	}{
		{name: "context ends during reduction", cancelAfter: 2},
		{name: "context ends on the first candidate", cancelAfter: 0},
		{name: "context ends during the final check", cancelAfter: -1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			lines := []string{"one", "two", "BAD", "three", "four", "five", "six"}
			mismatches, _, _ := badLineCheck(lines)
			cancelAfter := testCase.cancelAfter
			if cancelAfter < 0 {
				cancelAfter = reductionCalls(t, lines, mismatches)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			calls := 0
			check := func(checkContext context.Context, candidate []string) ([]corpus.Mismatch, bool, error) {
				if calls >= cancelAfter {
					cancel(errCampaignDeadline)
				}
				calls++
				if checkContext.Err() != nil {
					return nil, false, context.Cause(checkContext)
				}
				return badLineCheck(candidate)
			}
			minimal, final, err := minimise(ctx, lines, mismatches, check)
			require.NoError(t, err)
			assert.Equal(t, lines, minimal)
			assert.Equal(t, mismatches, final)
		})
	}
}

func TestMinimiseFallsBackWhenTheFinalCheckNoLongerDisagrees(t *testing.T) {
	t.Parallel()

	lines := []string{"one", "BAD", "two", "three"}
	mismatches, _, _ := badLineCheck(lines)
	for _, crashed := range []bool{true, false} {
		check := finalCallCheck(reductionCalls(t, lines, mismatches), nil, crashed)
		minimal, final, err := minimise(t.Context(), lines, mismatches, check)
		require.NoError(t, err)
		assert.Equal(t, lines, minimal)
		assert.Equal(t, mismatches, final)
	}
}

func TestMinimiseReportsAFailingFinalCheck(t *testing.T) {
	t.Parallel()

	lines := []string{"one", "BAD", "two", "three"}
	mismatches, _, _ := badLineCheck(lines)
	check := finalCallCheck(reductionCalls(t, lines, mismatches), errCheckFailed, false)
	_, _, err := minimise(t.Context(), lines, mismatches, check)
	require.ErrorIs(t, err, errCheckFailed)
}

func finalCallCheck(finalCall int, err error, crashed bool) checkFunction {
	calls := 0
	return func(_ context.Context, candidate []string) ([]corpus.Mismatch, bool, error) {
		calls++
		if finalCall > 0 && calls == finalCall+1 {
			return nil, crashed, err
		}
		return badLineCheck(candidate)
	}
}

func reductionCalls(t *testing.T, lines []string, mismatches []corpus.Mismatch) int {
	t.Helper()
	calls := 0
	_, _, err := minimise(t.Context(), lines, mismatches, func(_ context.Context, candidate []string) ([]corpus.Mismatch, bool, error) {
		calls++
		return badLineCheck(candidate)
	})
	require.NoError(t, err)
	return calls - 1
}
