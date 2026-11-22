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
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"piko.sh/safedisk"
)

// RootedOpener confines includes to regular files under the configured directories, even
// through symbolic links. Close releases the read-only sandboxes opened on demand.
type RootedOpener struct {
	// sandboxes holds the outcome of opening each root used so far.
	sandboxes map[string]rootSandbox

	// roots holds the absolute, cleaned roots in search order.
	roots []string

	// mu guards sandboxes and closed.
	mu sync.Mutex

	// closed is true once Close has run.
	closed bool
}

var (
	// errOutsideRoots is the cause of a candidate that lies outside every root.
	errOutsideRoots = errors.New("outside the include roots")

	// errUnavailableRoot is the cause of a root that could not be opened as a sandbox.
	errUnavailableRoot = errors.New("include root is not an accessible directory")

	// errOpenerClosed is the cause of a read after Close.
	errOpenerClosed = errors.New("the opener is closed")

	_ IncludeOpener = (*RootedOpener)(nil)
)

// NewRootedOpener prepares an opener that ignores empty paths, duplicates and file system
// or volume roots.
//
// Takes roots (...string) which lists the allowed directories in search order.
//
// Returns *RootedOpener which is ready to use and must be closed.
// Returns error which reports a failure to make a root path absolute.
func NewRootedOpener(roots ...string) (*RootedOpener, error) {
	opener := &RootedOpener{sandboxes: map[string]rootSandbox{}, roots: nil, mu: sync.Mutex{}, closed: false}
	for _, root := range roots {
		if root == "" {
			continue
		}
		absolute, err := filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("preprocess: include root %q: %w", root, err)
		}
		if filepath.Dir(absolute) == absolute || slices.Contains(opener.roots, absolute) {
			continue
		}
		opener.roots = append(opener.roots, absolute)
	}
	return opener, nil
}

// OpenInclude reads a regular file from the first available root containing the path.
//
// Failed root lookups are cached. A file error stops the search. OpenInclude is safe to
// call concurrently with other lookups and Close.
//
// Takes candidate (string) which is the path to read.
// Takes limit (int64) which caps the file size only when positive.
//
// Returns []byte which is the file content.
// Returns error which matches ErrIncludeNotFound for missing, refused or inaccessible
// paths or ErrIncludeTooLarge for oversized files. Cancellation returns the context's
// cause. Read and close failures propagate.
func (o *RootedOpener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	absolute, err := filepath.Abs(candidate)
	if err != nil {
		return nil, notFound(err)
	}
	var unavailable []error
	for _, root := range o.roots {
		relative, relError := filepath.Rel(root, absolute)
		if relError != nil || !filepath.IsLocal(relative) {
			continue
		}
		sandbox, sandboxError := o.sandbox(root)
		if errors.Is(sandboxError, errUnavailableRoot) {
			unavailable = append(unavailable, sandboxError)
			continue
		}
		if sandboxError != nil {
			return nil, sandboxError
		}
		return readFromSandbox(sandbox, relative, candidate, limit)
	}
	if len(unavailable) > 0 {
		return nil, errors.Join(unavailable...)
	}
	return nil, notFound(fmt.Errorf(pathErrorFormat, candidate, errOutsideRoots))
}

// Close releases every sandbox the opener opened. Calling it again does nothing.
//
// Returns error which joins the failures of closing the sandboxes.
//
// Concurrency: Safe for concurrent use, including with OpenInclude. A second Close can
// return before the first finishes closing the sandboxes.
func (o *RootedOpener) Close() error {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil
	}
	o.closed = true
	opened := make([]safedisk.Sandbox, 0, len(o.sandboxes))
	names := make([]string, 0, len(o.sandboxes))
	for _, root := range o.roots {
		if entry := o.sandboxes[root]; entry.sandbox != nil {
			opened = append(opened, entry.sandbox)
			names = append(names, root)
		}
	}
	clear(o.sandboxes)
	o.mu.Unlock()
	var failures []error
	for index, sandbox := range opened {
		if err := sandbox.Close(); err != nil {
			failures = append(failures, fmt.Errorf("preprocess: closing include root %s: %w", names[index], err))
		}
	}
	return errors.Join(failures...)
}

// sandbox caches the result of opening a root. Concurrent callers close any redundant
// sandbox before returning the cached result.
//
// Takes root (string) which is one of the opener's roots.
//
// Returns safedisk.Sandbox which is the root's sandbox.
// Returns error which wraps ErrIncludeNotFound with errUnavailableRoot or
// errOpenerClosed. Failure to close a redundant sandbox takes precedence.
func (o *RootedOpener) sandbox(root string) (safedisk.Sandbox, error) {
	entry, found, closed := o.lookup(root)
	if closed {
		return nil, fmt.Errorf(wrapTwoFormat, ErrIncludeNotFound, errOpenerClosed)
	}
	if found {
		return entry.unwrap(root)
	}
	created, createError := safedisk.NewSandbox(root, safedisk.ModeReadOnly)
	entry, stored, closed := o.store(root, rootSandbox{sandbox: created, err: createError})
	if !stored && created != nil {
		if closeError := created.Close(); closeError != nil {
			return nil, fmt.Errorf("preprocess: closing a discarded sandbox for %s: %w", root, closeError)
		}
	}
	if closed {
		return nil, fmt.Errorf(wrapTwoFormat, ErrIncludeNotFound, errOpenerClosed)
	}
	return entry.unwrap(root)
}

// lookup returns the stored outcome of opening a root.
//
// Takes root (string) which is one of the opener's roots.
//
// Returns rootSandbox which is the stored outcome when found is true.
// Returns bool which is true when a cached result exists, including a failure.
// Returns bool which is true when the opener is closed.
//
// Concurrency: Safe for concurrent use.
func (o *RootedOpener) lookup(root string) (entry rootSandbox, found bool, closed bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	entry, found = o.sandboxes[root]
	return entry, found, o.closed
}

// store records the outcome of opening a root unless another outcome was stored first or
// the opener is closed.
//
// Takes root (string) which is one of the opener's roots.
// Takes candidate (rootSandbox) which is the outcome to store.
//
// Returns rootSandbox which holds the stored result, or candidate if closed.
// Returns bool which is true when candidate was stored.
// Returns bool which is true when the opener is closed.
//
// Concurrency: Safe for concurrent use.
func (o *RootedOpener) store(root string, candidate rootSandbox) (entry rootSandbox, stored bool, closed bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return candidate, false, true
	}
	if existing, found := o.sandboxes[root]; found {
		return existing, false, false
	}
	o.sandboxes[root] = candidate
	return candidate, true, false
}

// rootSandbox is the outcome of opening one root's sandbox.
type rootSandbox struct {
	// sandbox is the root's sandbox, nil when it could not be opened.
	sandbox safedisk.Sandbox

	// err is why the sandbox could not be opened, nil when it was.
	err error
}

// unwrap turns a stored outcome into the sandbox or the error that explains its absence.
//
// Takes root (string) which is the root, for messages.
//
// Returns safedisk.Sandbox which is the sandbox.
// Returns error which wraps ErrIncludeNotFound, errUnavailableRoot and the reason when
// the root could not be opened.
func (r rootSandbox) unwrap(root string) (safedisk.Sandbox, error) {
	if r.sandbox == nil {
		return nil, notFound(fmt.Errorf("%s: %w: %w", root, errUnavailableRoot, r.err))
	}
	return r.sandbox, nil
}
