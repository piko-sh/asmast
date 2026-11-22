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

package asmast

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/preprocess"
)

type failingCloseOpener struct {
	failure error
}

func (failingCloseOpener) OpenInclude(context.Context, string, int64) ([]byte, error) {
	return nil, preprocess.ErrIncludeNotFound
}

func (o failingCloseOpener) Close() error {
	return o.failure
}

func TestParseAndCloseJoinsTheCloseFailure(t *testing.T) {
	t.Parallel()

	settings, architecture, err := prepareConfig("x_amd64.s", nil, nil)
	require.NoError(t, err)
	failure := errors.New("close refused by the test")

	file, err := parseAndClose(t.Context(), "x_amd64.s", []byte("\tNOP\n"), &settings, architecture, failingCloseOpener{failure: failure})
	assert.Nil(t, file)
	require.ErrorIs(t, err, ErrRead)
	require.ErrorIs(t, err, failure)

	cancelled, cancel := context.WithCancelCause(t.Context())
	cause := errors.New("stopped by the test")
	cancel(cause)
	_, err = parseAndClose(cancelled, "x_amd64.s", []byte("\tNOP\n"), &settings, architecture, failingCloseOpener{failure: failure})
	require.ErrorIs(t, err, ErrCancelled, "the parse error and the close error are both kept")
	require.ErrorIs(t, err, cause)
	require.ErrorIs(t, err, ErrRead)
}
