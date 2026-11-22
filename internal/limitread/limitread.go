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

package limitread

import (
	"errors"
	"fmt"
	"io"
	"math"
)

var (
	// ErrTooLarge is returned when a stream holds more bytes than the limit.
	ErrTooLarge = errors.New("limitread: more bytes than the limit")
)

// All reads a stream and rejects oversized content.
//
// Except at math.MaxInt64, a positive limit allows one extra byte to detect overflow.
// Read errors take precedence over overflow.
//
// Takes reader (io.Reader) which is the source.
// Takes limit (int64) which sets the maximum size. Nonpositive limits are unlimited.
//
// Returns []byte which holds the content, or nil on failure.
// Returns error which wraps the read error or ErrTooLarge if the stream exceeds the
// limit.
func All(reader io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 || limit == math.MaxInt64 {
		content, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("limitread: %w", err)
		}
		return content, nil
	}
	content, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, fmt.Errorf("limitread: %w", err)
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooLarge, limit)
	}
	return content, nil
}
