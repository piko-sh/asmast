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

package corpus

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"piko.sh/asmast/internal/goasm"
	"piko.sh/safedisk"
)

const (
	// headerMarker records that a platform's headers are complete in the cache.
	headerMarker = "complete"

	// headerDirectoryPermissions is used for cache directories.
	headerDirectoryPermissions = 0o750

	// headerFilePermissions is used for cached files.
	headerFilePermissions = 0o600

	// scannerInitialBytes is the initial line buffer for build output.
	scannerInitialBytes = 1 << 20

	// scannerMaximumBytes caps one line of build output.
	scannerMaximumBytes = 1 << 24

	// headerBuildTimeout bounds one `go build -a std`.
	headerBuildTimeout = 30 * time.Minute

	// stderrTailBytes caps the build output kept for an error message.
	stderrTailBytes = 16 << 10

	// workPrefix starts the name of every work directory the go command creates.
	workPrefix = "go-build"
)

var (
	// errHeaderBuildTimeout is the cause when building the standard library takes too long.
	errHeaderBuildTimeout = errors.New("corpus: building std for go_asm.h headers timed out")

	// errUnexpectedWork is returned when the build reports a work directory that is not one
	// the go command would create, so it is neither read nor removed.
	errUnexpectedWork = errors.New("corpus: unexpected build work directory")
)

// buildHeader is one package's go_asm.h in the build's work directory.
type buildHeader struct {
	// packagePath is the package's import path.
	packagePath string

	// path is the header's path relative to the work directory.
	path string
}

// goAsmHeaders finds cached go_asm.h directories for standard library packages. A cache
// miss builds the headers for the requested toolchain version and platform.
//
// Takes toolchain (goasm.Toolchain) which is the Go toolchain.
// Takes goos (string) which is the operating system.
// Takes goarch (string) which is the architecture.
// Takes cacheRoot (string) which is the cache directory.
//
// Returns map[string]string which maps import paths to header directories.
// Returns error when building the headers or reading the cache fails.
func goAsmHeaders(ctx context.Context, toolchain goasm.Toolchain, goos, goarch, cacheRoot string) (map[string]string, error) {
	root := filepath.Join(cacheRoot, toolchain.Version, goos+"_"+goarch)
	if _, err := os.Stat(filepath.Join(root, headerMarker)); err != nil {
		if buildError := buildHeaders(ctx, toolchain, goos, goarch, root); buildError != nil {
			return nil, buildError
		}
	}
	headers := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkError error) error {
		if walkError != nil || entry.IsDir() || entry.Name() != "go_asm.h" {
			return walkError
		}
		relative, relativeError := filepath.Rel(root, filepath.Dir(path))
		if relativeError != nil {
			return relativeError
		}
		headers[filepath.ToSlash(relative)] = filepath.Dir(path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	return headers, nil
}

// buildHeaders builds the standard library and copies each package's go_asm.h under root.
// Only the tail of the build output appears in error messages.
//
// Takes toolchain (goasm.Toolchain) which is the Go toolchain.
// Takes goos (string) which is the operating system.
// Takes goarch (string) which is the architecture.
// Takes root (string) which receives the headers.
//
// Returns error when the build, header collection or cleanup fails.
func buildHeaders(ctx context.Context, toolchain goasm.Toolchain, goos, goarch, root string) (err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, headerBuildTimeout, errHeaderBuildTimeout)
	defer cancel()
	temporary := temporaryRoot()
	command := goasm.Command(ctx, toolchain.GoCommand, "build", "-buildvcs=false", "-a", "-work", "-x", "std")
	command.Env = goasm.Environment("GOOS="+goos, "GOARCH="+goarch, "GOTMPDIR="+temporary)
	stderr, err := command.StderrPipe()
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	tail := goasm.NewTail(stderrTailBytes)
	output := io.TeeReader(stderr, tail)
	work, headers, parseError := parseBuildOutput(output)
	_, drainError := io.Copy(io.Discard, output)
	runError := command.Wait()
	workError := validateWork(work, temporary)
	if work != "" && workError == nil {
		defer func() { err = errors.Join(err, removeWork(work)) }()
	}
	if runError != nil {
		return fmt.Errorf("corpus: building std for %s/%s: %w: %s", goos, goarch, errors.Join(runError, context.Cause(ctx)), lastLines(tail.String()))
	}
	if err := errors.Join(parseError, drainError, workError); err != nil {
		return err
	}
	if len(headers) == 0 {
		return fmt.Errorf("corpus: no go_asm.h headers found when building std for %s/%s", goos, goarch)
	}
	return copyHeaders(work, root, headers)
}

// temporaryRoot uses GOTMPDIR when set and the system temporary directory otherwise.
//
// Returns string which is the cleaned path, made absolute when possible.
func temporaryRoot() string {
	directory := os.Getenv("GOTMPDIR")
	if directory == "" {
		directory = os.TempDir()
	}
	if absolute, err := filepath.Abs(directory); err == nil {
		return absolute
	}
	return filepath.Clean(directory)
}

// validateWork accepts an empty path or a clean absolute path to a go-build* directory
// directly under the temporary root. Symlinks are rejected.
//
// Takes work (string) which is the reported directory, "" when none was reported.
// Takes temporary (string) which is the temporary root the build was given.
//
// Returns error which wraps errUnexpectedWork for an invalid path or the underlying error
// if the directory cannot be inspected.
func validateWork(work, temporary string) error {
	if work == "" {
		return nil
	}
	cleaned := filepath.Clean(work)
	if !filepath.IsAbs(work) || cleaned != work || filepath.Dir(cleaned) != temporary || !strings.HasPrefix(filepath.Base(cleaned), workPrefix) {
		return fmt.Errorf("%w: %q is not a %s* directory directly under %q", errUnexpectedWork, work, workPrefix, temporary)
	}
	info, err := os.Lstat(cleaned)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %q is not a directory", errUnexpectedWork, work)
	}
	return nil
}

// removeWork removes a validated work directory.
//
// Takes work (string) which is the directory.
//
// Returns error when it cannot be removed.
func removeWork(work string) error {
	if err := os.RemoveAll(work); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// parseBuildOutput finds the work directory and the go_asm.h of every package in the
// output of `go build -x`.
//
// Takes output (io.Reader) which is the build's standard error.
//
// Returns string which is the work directory.
// Returns []buildHeader which lists the headers.
// Returns error when the output cannot be read.
func parseBuildOutput(output io.Reader) (string, []buildHeader, error) {
	work := ""
	var headers []buildHeader
	lines := bufio.NewScanner(output)
	lines.Buffer(make([]byte, scannerInitialBytes), scannerMaximumBytes)
	for lines.Scan() {
		line := lines.Text()
		if directory, found := strings.CutPrefix(line, "WORK="); found {
			work = directory
			continue
		}
		packagePath, header := compileHeader(line)
		relative, found := strings.CutPrefix(header, "$WORK/")
		if header == "" || !found {
			continue
		}
		headers = append(headers, buildHeader{packagePath: packagePath, path: relative})
	}
	if err := lines.Err(); err != nil {
		return "", nil, fmt.Errorf(wrapFormat, err)
	}
	return work, headers, nil
}

// copyHeaders publishes the completed header cache by renaming a temporary directory. A
// concurrent writer that finishes first also counts as success.
//
// Takes work (string) which is the build's work directory.
// Takes root (string) which is the cache directory for the platform.
// Takes headers ([]buildHeader) which lists the headers.
//
// Returns error when the cache cannot be built or published.
func copyHeaders(work, root string, headers []buildHeader) error {
	parent := filepath.Dir(root)
	if err := os.MkdirAll(parent, headerDirectoryPermissions); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	stage, err := os.MkdirTemp(parent, filepath.Base(root)+".tmp-*")
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	moved := false
	defer func() {
		if !moved {
			_ = os.RemoveAll(stage)
		}
	}()
	cache, err := safedisk.NewSandbox(stage, safedisk.ModeReadWrite)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	copyError := copyIntoCache(work, cache, headers)
	if copyError == nil {
		copyError = cache.WriteFileAtomic(headerMarker, nil, headerFilePermissions)
	}
	if err := errors.Join(copyError, cache.Close()); err != nil {
		return err
	}
	if err := os.Rename(stage, root); err != nil {
		if _, statError := os.Stat(filepath.Join(root, headerMarker)); statError == nil {
			return nil
		}
		return fmt.Errorf(wrapFormat, err)
	}
	moved = true
	return nil
}

// copyIntoCache copies each header from the work directory into the cache sandbox.
//
// Takes work (string) which is the build's work directory.
// Takes cache (safedisk.Sandbox) which receives the generated headers.
// Takes headers ([]buildHeader) which lists the headers.
//
// Returns error when a header cannot be read or written.
func copyIntoCache(work string, cache safedisk.Sandbox, headers []buildHeader) error {
	if len(headers) == 0 {
		return nil
	}
	workSandbox, err := safedisk.NewSandbox(work, safedisk.ModeReadOnly)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	var copyError error
	for _, header := range headers {
		if copyError = copyHeader(workSandbox, cache, header); copyError != nil {
			break
		}
	}
	return errors.Join(copyError, workSandbox.Close())
}

// compileHeader extracts the package path and -asmhdr file of a compile command line.
//
// Takes line (string) which is one line of `go build -x` output.
//
// Returns packagePath (string) which is the package path.
// Returns header (string) which is the header path, or "" when the line has none.
func compileHeader(line string) (packagePath, header string) {
	fields := splitShellFields(line)
	for index := 0; index+1 < len(fields); index++ {
		switch fields[index] {
		case "-p":
			packagePath = fields[index+1]
		case "-asmhdr":
			header = fields[index+1]
		}
	}
	if packagePath == "" {
		return "", ""
	}
	return packagePath, header
}

// splitShellFields splits a `go build -x` command line into tokens, stripping matching
// single or double quotes around arguments that contain spaces.
//
// Takes line (string) which is one line of build output.
//
// Returns []string which holds the unquoted arguments.
func splitShellFields(line string) []string {
	var fields []string
	var current strings.Builder
	inToken := false
	var quote byte
	for index := range len(line) {
		character := line[index]
		switch {
		case quote != 0:
			if character == quote {
				quote = 0
			} else {
				current.WriteByte(character)
			}
		case character == '\'' || character == '"':
			quote = character
			inToken = true
		case character == ' ' || character == '\t':
			if inToken {
				fields = append(fields, current.String())
				current.Reset()
				inToken = false
			}
		default:
			current.WriteByte(character)
			inToken = true
		}
	}
	if inToken {
		fields = append(fields, current.String())
	}
	return fields
}

// copyHeader copies one header from the work directory into the cache.
//
// Takes work (safedisk.Sandbox) which is the build's work directory.
// Takes cache (safedisk.Sandbox) which receives the generated headers.
// Takes header (buildHeader) which identifies the header to copy.
//
// Returns error when the header cannot be read or written, or its package path would
// leave the cache.
func copyHeader(work, cache safedisk.Sandbox, header buildHeader) error {
	directory := filepath.FromSlash(header.packagePath)
	if !filepath.IsLocal(directory) {
		return fmt.Errorf("corpus: package path %q leaves the header cache", header.packagePath)
	}
	content, err := work.ReadFile(filepath.FromSlash(header.path))
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	if err := cache.MkdirAll(directory, headerDirectoryPermissions); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	if err := cache.WriteFileAtomic(filepath.Join(directory, "go_asm.h"), content, headerFilePermissions); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// lastLines returns the last few lines of text, for error messages.
//
// Takes text (string) which contains the command output.
//
// Returns string which holds at most the last ten lines.
func lastLines(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-10):], "\n")
}
