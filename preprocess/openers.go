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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"piko.sh/asmast/internal/limitread"
	"piko.sh/safedisk"
)

const (
	// pathErrorFormat attaches a path to an error.
	pathErrorFormat = "%s: %w"
)

var (
	_ IncludeOpener = OSOpener{}

	_ IncludeOpener = FSOpener{FS: nil}

	_ IncludeOpener = SandboxOpener{Sandbox: nil}

	_ IncludeOpener = MapOpener(nil)

	_ IncludeOpener = ChainOpener(nil)
)

// OSOpener reads any regular file accessible to the process.
//
// Use OSOpener only with trusted source. Relative paths start at the working directory.
type OSOpener struct{}

// OpenInclude reads a regular file from disk. On Unix, a non-blocking open prevents a
// named pipe from stalling the lookup.
//
// Takes candidate (string) which is the path to read.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the file content.
// Returns error which reports cancellation or an open, size, read or close failure.
func (OSOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	name := filepath.Clean(candidate)
	info, err := os.Stat(name)
	if err != nil {
		return nil, notFound(err)
	}
	if !info.Mode().IsRegular() {
		return nil, notFound(fmt.Errorf(pathErrorFormat, candidate, errNotRegular))
	}
	file, err := os.OpenFile(name, os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		return nil, notFound(err)
	}
	return readRegularAndClose(file, candidate, limit)
}

// FSOpener reads cleaned, slash-separated paths from an fs.FS.
//
// A named pipe can block a lookup if Stat opens the file or if the file changes between
// Stat and Open. Cancellation cannot interrupt a blocked open. Use RootedOpener for
// mutable, untrusted directories on Unix.
type FSOpener struct {
	// FS is the file system to read from.
	FS fs.FS
}

// OpenInclude reads a regular file using a relative fs.FS path.
//
// Takes candidate (string) which is the path to read.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the file content.
// Returns error which reports cancellation, an invalid path or a failure to open,
// validate, read or close the file.
func (o FSOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	if o.FS == nil {
		return nil, ErrIncludeNotFound
	}
	slashed := filepath.ToSlash(candidate)
	if strings.HasPrefix(slashed, "/") {
		return nil, ErrIncludeNotFound
	}
	name := path.Clean(slashed)
	if name == "." || !fs.ValidPath(name) {
		return nil, ErrIncludeNotFound
	}
	info, err := fs.Stat(o.FS, name)
	if err != nil {
		return nil, notFound(err)
	}
	if !info.Mode().IsRegular() {
		return nil, notFound(fmt.Errorf(pathErrorFormat, candidate, errNotRegular))
	}
	file, err := o.FS.Open(name)
	if err != nil {
		return nil, notFound(err)
	}
	return readRegularAndClose(file, candidate, limit)
}

// SandboxOpener confines includes to a safedisk sandbox, even through symbolic links.
type SandboxOpener struct {
	// Sandbox supplies the files and should be read-only.
	Sandbox safedisk.Sandbox
}

// OpenInclude reads a regular file inside the sandbox. Absolute paths must fall under the
// sandbox root.
//
// Takes candidate (string) which is the path to read.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the file content.
// Returns error which matches ErrIncludeNotFound for missing or refused files or
// ErrIncludeTooLarge for oversized files. Read and close failures propagate. A cancelled
// lookup returns the cancellation cause.
func (o SandboxOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	if o.Sandbox == nil {
		return nil, ErrIncludeNotFound
	}
	relative := filepath.Clean(candidate)
	if filepath.IsAbs(relative) {
		within, err := filepath.Rel(o.Sandbox.Root(), relative)
		if err != nil {
			return nil, notFound(err)
		}
		relative = within
	}
	if !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("%w: %s leaves the sandbox", ErrIncludeNotFound, candidate)
	}
	return readFromSandbox(o.Sandbox, relative, candidate, limit)
}

// MapOpener serves file contents by cleaned, slash-separated path.
type MapOpener map[string][]byte

// OpenInclude returns the mapped content of the candidate.
//
// Takes candidate (string) which is the path to look up.
// Takes limit (int64) which caps the content size only when positive.
//
// Returns []byte which holds a copy of the mapped content.
// Returns error which reports the cancellation cause, ErrIncludeNotFound for an unmapped
// path or ErrIncludeTooLarge for oversized content.
func (o MapOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	content, ok := o[filepath.ToSlash(filepath.Clean(candidate))]
	if !ok {
		return nil, ErrIncludeNotFound
	}
	if limit > 0 && int64(len(content)) > limit {
		return nil, fmt.Errorf("%w: %s is more than %d bytes", ErrIncludeTooLarge, candidate, limit)
	}
	return bytes.Clone(content), nil
}

// ChainOpener tries non-nil openers in order until one succeeds or fails with
// ErrIncludeTooLarge or a cancelled context.
type ChainOpener []IncludeOpener

// OpenInclude asks each opener in turn.
//
// Takes candidate (string) which is the path to open.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the content from the first opener that succeeds.
// Returns error which is the last failure, or ErrIncludeNotFound if no opener ran.
func (o ChainOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	lastError := ErrIncludeNotFound
	for _, opener := range o {
		if opener == nil {
			continue
		}
		content, err := opener.OpenInclude(ctx, candidate, limit)
		if err == nil {
			return content, nil
		}
		if errors.Is(err, ErrIncludeTooLarge) || ctx.Err() != nil {
			return nil, err
		}
		lastError = err
	}
	return nil, lastError
}

// notFoundError wraps an include failure without formatting the message until needed.
type notFoundError struct {
	// err is the underlying failure.
	err error
}

// Error formats the wrapped error identically to fmt.Errorf("%w: %w", ...).
//
// Returns string which is the formatted error message.
func (e notFoundError) Error() string {
	return ErrIncludeNotFound.Error() + ": " + e.err.Error()
}

// Unwrap exposes both ErrIncludeNotFound and the underlying failure to errors.Is and
// errors.As.
//
// Returns []error which holds both wrapped errors.
func (e notFoundError) Unwrap() []error {
	return []error{ErrIncludeNotFound, e.err}
}

// readFromSandbox reads a regular file inside a sandbox. On Unix, a non-blocking open
// keeps a replacement pipe from stalling the lookup.
//
// Takes sandbox (safedisk.Sandbox) which holds the file.
// Takes relative (string) which is the file's path inside the sandbox.
// Takes candidate (string) which is the path as requested, for messages.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the content.
// Returns error which reports an open, size, read or close failure.
func readFromSandbox(sandbox safedisk.Sandbox, relative, candidate string, limit int64) ([]byte, error) {
	info, err := sandbox.Stat(relative)
	if err != nil {
		return nil, notFound(err)
	}
	if !info.Mode().IsRegular() {
		return nil, notFound(fmt.Errorf(pathErrorFormat, candidate, errNotRegular))
	}
	file, err := sandbox.OpenFile(relative, os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		return nil, notFound(err)
	}
	return readRegularAndClose(file, candidate, limit)
}

// readRegularAndClose reads only regular files and always closes the file. A stat, size
// or read failure takes precedence over a close failure.
//
// Takes file (fs.File) which is the open file.
// Takes candidate (string) which is the path as requested, for messages.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the content.
// Returns error which wraps ErrIncludeNotFound for a failed stat or non-regular file,
// ErrIncludeTooLarge for an oversized file, or the read or close failure.
func readRegularAndClose(file fs.File, candidate string, limit int64) ([]byte, error) {
	info, statError := file.Stat()
	var content []byte
	var readError error
	switch {
	case statError != nil:
		readError = notFound(statError)
	case !info.Mode().IsRegular():
		readError = notFound(fmt.Errorf(pathErrorFormat, candidate, errNotRegular))
	default:
		content, readError = limitread.All(file, limit)
	}
	closeError := file.Close()
	switch {
	case errors.Is(readError, limitread.ErrTooLarge):
		return nil, fmt.Errorf("%w: %s: %w", ErrIncludeTooLarge, candidate, readError)
	case readError != nil:
		return nil, readError
	case closeError != nil:
		return nil, fmt.Errorf("preprocess: closing %s: %w", candidate, closeError)
	}
	return content, nil
}

// notFound wraps an open failure so that it matches ErrIncludeNotFound.
//
// Takes err (error) which is the failure.
//
// Returns error which wraps both ErrIncludeNotFound and err.
func notFound(err error) error {
	return notFoundError{err: err}
}
