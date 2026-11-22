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
	"context"
	"errors"
)

var (
	// ErrIncludeNotFound is returned by an opener when a candidate does not exist, is not a
	// regular file or may not be read.
	ErrIncludeNotFound = errors.New("preprocess: include file not found")

	// ErrIncludeTooLarge is returned by an opener when a candidate exceeds the read limit.
	ErrIncludeTooLarge = errors.New("preprocess: include file exceeds the size limit")

	// ErrCancelled is returned by Run when its context ends before the run does.
	ErrCancelled = errors.New("preprocess: run cancelled")

	// errNotRegular is the cause of a refused candidate that is a directory, device, pipe or
	// other non-regular file.
	errNotRegular = errors.New("not a regular file")
)

// IncludeOpener opens the files named by #include directives.
//
// The preprocessor tries the name as written, then the top-level file's directory and
// each include directory in order. A successful lookup or ErrIncludeTooLarge ends the
// search.
type IncludeOpener interface {
	// OpenInclude reads a regular file and rejects oversized files without truncating them.
	//
	// Takes candidate (string) which is the path to try.
	// Takes limit (int64) which caps the file size only when positive.
	//
	// Returns []byte which is the file content.
	// Returns error which matches ErrIncludeNotFound for a missing or refused file or
	// ErrIncludeTooLarge for an oversized file. Cancellation returns the context's cause.
	// Read and close failures may return other errors.
	OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error)
}
