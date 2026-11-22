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

package limitread_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/internal/limitread"
)

func TestAllReadsContentWithinTheLimit(t *testing.T) {
	t.Parallel()

	for _, limit := range []int64{5, 6, 0, -1, math.MaxInt64} {
		content, err := limitread.All(strings.NewReader("hello"), limit)
		require.NoError(t, err, limit)
		assert.Equal(t, "hello", string(content), limit)
	}
}

func TestAllRejectsContentOverTheLimit(t *testing.T) {
	t.Parallel()

	_, err := limitread.All(strings.NewReader("hello"), 4)
	require.ErrorIs(t, err, limitread.ErrTooLarge)
	assert.Contains(t, err.Error(), "more than 4 bytes")
}

func TestAllReportsReadFailures(t *testing.T) {
	t.Parallel()

	failure := errors.New("disk on fire")
	for _, limit := range []int64{0, 10} {
		_, err := limitread.All(iotest.ErrReader(failure), limit)
		require.ErrorIs(t, err, failure, limit)
	}
}
