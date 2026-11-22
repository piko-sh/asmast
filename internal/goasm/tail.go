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

package goasm

import (
	"sync"
	"unicode/utf8"
)

// Tail retains a bounded suffix of a byte stream and supports concurrent use.
type Tail struct {
	// buffer holds the kept bytes.
	buffer []byte

	// limit is the number of bytes kept.
	limit int

	// mu guards buffer.
	mu sync.Mutex
}

// NewTail returns a tail that keeps the last limit bytes, at least one.
//
// Takes limit (int) which is the number of bytes kept.
//
// Returns *Tail which is empty.
func NewTail(limit int) *Tail {
	return &Tail{buffer: nil, limit: max(limit, 1), mu: sync.Mutex{}}
}

// Write copies the latest bytes into the tail.
//
// Takes data ([]byte) which is the written data.
//
// Returns int which is always len(data).
// Returns error which is always nil.
//
// Concurrency: Safe for concurrent use.
func (t *Tail) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(data) >= t.limit {
		t.buffer = append(t.buffer[:0], data[len(data)-t.limit:]...)
		return len(data), nil
	}
	t.buffer = append(t.buffer, data...)
	if excess := len(t.buffer) - t.limit; excess > 0 {
		t.buffer = append(t.buffer[:0], t.buffer[excess:]...)
	}
	return len(data), nil
}

// String skips up to three leading UTF-8 continuation bytes in the retained data.
//
// Returns string which is the tail.
//
// Concurrency: Safe for concurrent use.
func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	kept := t.buffer
	for skipped := 0; skipped < utf8.UTFMax-1 && len(kept) > 0 && !utf8.RuneStart(kept[0]); skipped++ {
		kept = kept[1:]
	}
	return string(kept)
}
