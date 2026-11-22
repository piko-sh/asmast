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

package decode

import (
	"container/heap"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/arch/arm64/arm64asm"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/preprocess"
)

func decodeOptions() []asmast.Option {
	return []asmast.Option{asmast.WithGOARCH("arm64"), asmast.WithoutDefaultIncludes(), asmast.WithTolerant(), asmast.WithOpener(preprocess.MapOpener{})}
}

func TestParseMatchesLinesWhenTheBatchDoesNotGiveOneStatementEach(t *testing.T) {
	t.Parallel()

	origin := []*ast.Instruction{{Mnemonic: "WORD", Canonical: "WORD"}}
	out := []Decoded{
		{Text: "NOP", Origin: origin, Target: -1},
		{Text: "NOP; NOP", Origin: origin, Target: -1},
		{Err: ErrInvalid, Text: "skipped", Origin: origin, Target: -1},
		{Text: "MOVD R1, R2", Origin: origin, Target: -1},
	}
	require.NoError(t, parse(t.Context(), out, decodeOptions()))

	require.NoError(t, out[0].Err)
	assert.Equal(t, "NOP", out[0].Instruction.Canonical)
	require.ErrorIs(t, out[1].Err, ErrUnparsed, "two statements on one line are not one instruction")
	require.ErrorIs(t, out[2].Err, ErrInvalid, "an entry that did not decode is left alone")
	require.NoError(t, out[3].Err)
	assert.Equal(t, "MOVD", out[3].Instruction.Canonical)
}

func TestParseDoesNotAssignByPositionWhenOnlyTheCountsAgree(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		texts []string
	}{
		{name: "two statements on one line and a line with none", texts: []string{"NOP; NOP", "// dropped"}},
		{name: "a diagnostic on a line with no statement", texts: []string{"1", "NOP; NOP"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			origin := []*ast.Instruction{{Mnemonic: "WORD", Canonical: "WORD"}}
			out := make([]Decoded, 0, len(testCase.texts))
			for _, text := range testCase.texts {
				out = append(out, Decoded{Text: text, Origin: origin, Target: -1})
			}
			require.NoError(t, parse(t.Context(), out, decodeOptions()))
			for _, entry := range out {
				require.ErrorIs(t, entry.Err, ErrUnparsed, "%q is not one instruction", entry.Text)
				assert.Nil(t, entry.Instruction)
			}
		})
	}
}

func TestARM64DecodeLockIsReleasedWhenTheDecoderPanics(t *testing.T) {
	panicking := func([]byte) (arm64asm.Inst, error) {
		panic("decoder fault")
	}
	require.Panics(t, func() {
		_, _ = lockedARM64(panicking, nil)
	})
	require.True(t, arm64DecodeMu.TryLock(), "the panic released the lock")
	arm64DecodeMu.Unlock()
	found, err := decodeARM64([]byte{0x1f, 0x20, 0x03, 0xd5}, 0)
	require.NoError(t, err)
	assert.Equal(t, "NOOP", found.text, "the decoder spelling before respelling")
}

func TestParseStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	cause := errors.New("stopped by the test")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(cause)
	out := []Decoded{{Text: "NOP", Origin: []*ast.Instruction{{Mnemonic: "WORD"}}, Target: -1}}
	err := parse(ctx, out, []asmast.Option{asmast.WithGOARCH("arm64")})
	require.ErrorIs(t, err, ErrCancelled)
	require.ErrorIs(t, parseSingle(ctx, &out[0], []asmast.Option{asmast.WithGOARCH("arm64")}), ErrCancelled)
}

func TestParseReportsInvalidOptionsOnEveryLine(t *testing.T) {
	t.Parallel()

	out := []Decoded{{Text: "NOP", Target: -1}, {Text: "NOP", Target: -1}}
	require.NoError(t, parse(t.Context(), out, []asmast.Option{asmast.WithGOARCH("no-such-arch")}))
	for _, entry := range out {
		require.ErrorIs(t, entry.Err, ErrUnparsed)
	}
	single := Decoded{Text: "NOP", Target: -1}
	require.NoError(t, parseSingle(t.Context(), &single, []asmast.Option{asmast.WithGOARCH("no-such-arch")}))
	require.ErrorIs(t, single.Err, ErrUnparsed)
	for _, entry := range out {
		require.ErrorIs(t, entry.Err, asmast.ErrInvalidOption, "the parse error stays in the chain")
	}
}

func TestOffsetHeapResumesAtTheEarliestPendingTarget(t *testing.T) {
	t.Parallel()

	var pending offsetHeap
	for _, target := range []int{40, 8, 24, 16} {
		heap.Push(&pending, target)
	}
	heap.Push(&pending, "not an offset")
	assert.Equal(t, 4, pending.Len(), "only int offsets are kept")
	assert.Equal(t, 16, pending.resume(12, 32), "targets behind the next offset are dropped")
	assert.Equal(t, 3, pending.Len())
	assert.Equal(t, 30, pending.resume(28, 30), "the jump's own target wins when it is nearer")
	assert.Equal(t, 50, pending.resume(48, 50), "with nothing pending the jump's target is used")
	assert.Zero(t, pending.Len())
}
