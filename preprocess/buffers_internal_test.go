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

package preprocess

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

func TestTokenBufferKeepsOrderAcrossPages(t *testing.T) {
	t.Parallel()

	var buffer tokenBuffer
	assert.Nil(t, buffer.finish(), "an empty buffer finishes as nil")
	count := 2*tokenPageSize + 3
	for index := range count {
		buffer.append(token.Token{File: nil, Expansion: nil, Text: "", Span: source.Span{Start: index, End: index + 1}, Kind: token.Identifier})
	}
	tokens := buffer.finish()
	require.Len(t, tokens, count)
	for index, current := range tokens {
		require.Equal(t, index, current.Span.Start)
	}
	assert.Zero(t, buffer.total, "finish resets the buffer for reuse")
	buffer.append(token.Token{File: nil, Expansion: nil, Text: "again", Span: source.Span{Start: 0, End: 1}, Kind: token.Identifier})
	assert.Equal(t, "again", buffer.finish()[0].Text)
}
