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

package constraint

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"io"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"piko.sh/asmast/goenv"
)

const (
	// defaultReleaseMinor is the fallback Go 1.x minor version when goenv.GoVersion does not
	// carry a recognisable "go1.N" prefix.
	defaultReleaseMinor = 27
)

var (
	// ErrNotAssembly is returned for a file name without the .s extension.
	ErrNotAssembly = errors.New("constraint: not an assembly file")
)

// fileInfo is a minimal fs.FileInfo for the in-memory directory listing.
type fileInfo struct {
	// name is the file name.
	name string

	// size counts bytes in the file.
	size int64
}

// Name returns the file name.
//
// Returns string which is the name.
func (f fileInfo) Name() string { return f.name }

// Size returns the file size.
//
// Returns int64 which is the size.
func (f fileInfo) Size() int64 { return f.size }

// Mode returns a regular file mode.
//
// Returns fs.FileMode which is zero.
func (fileInfo) Mode() fs.FileMode { return 0 }

// ModTime returns the zero time.
//
// Returns time.Time which is zero.
func (fileInfo) ModTime() time.Time { return time.Time{} }

// IsDir reports false.
//
// Returns bool which is false.
func (fileInfo) IsDir() bool { return false }

// Sys returns nil.
//
// Returns any which is nil.
func (fileInfo) Sys() any { return nil }

// Matches checks whether the build selects an assembly file by name and build
// constraints.
//
// Only the base name matters. Both slash styles separate directories.
//
// Takes name (string) which names the assembly file.
// Takes content ([]byte) which is the file's content.
// Takes context (goenv.Context) which is the build configuration.
//
// Returns bool which reports whether the build includes the file.
// Returns error which wraps ErrNotAssembly for a missing .s suffix or the error from
// go/build for invalid build constraints.
func Matches(name string, content []byte, context goenv.Context) (bool, error) {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if !strings.HasSuffix(base, ".s") {
		return false, fmt.Errorf("%w: %s", ErrNotAssembly, name)
	}
	buildContext := goBuildContext(context)
	buildContext.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}
	buildContext.ReadDir = func(string) ([]fs.FileInfo, error) {
		return []fs.FileInfo{fileInfo{name: base, size: int64(len(content))}}, nil
	}
	buildContext.IsDir = func(string) bool { return true }
	buildContext.HasSubdir = func(string, string) (string, bool) { return "", false }
	buildContext.JoinPath = path.Join
	matched, err := buildContext.MatchFile("/", base)
	if err != nil {
		return false, fmt.Errorf("constraint: %s: %w", name, err)
	}
	return matched, nil
}

// goBuildContext builds an independent context for the gc compiler with cgo disabled.
//
// Takes context (goenv.Context) which is the build configuration.
//
// Returns build.Context which uses a copy of the build tags.
func goBuildContext(context goenv.Context) build.Context {
	return build.Context{
		GOARCH:        context.GOARCH,
		GOOS:          context.GOOS,
		GOROOT:        "",
		GOPATH:        "",
		Dir:           "/",
		CgoEnabled:    false,
		UseAllFiles:   false,
		Compiler:      "gc",
		BuildTags:     append([]string(nil), context.BuildTags...),
		ToolTags:      context.ToolTags(),
		ReleaseTags:   releaseTagsFor(goenv.GoVersion),
		InstallSuffix: "",
		JoinPath:      nil,
		SplitPathList: nil,
		IsAbsPath:     nil,
		IsDir:         nil,
		HasSubdir:     nil,
		ReadDir:       nil,
		OpenFile:      nil,
	}
}

// releaseTagsFor lists Go release tags through the given minor version. A missing or
// invalid go1.N prefix selects defaultReleaseMinor.
//
// Takes version (string) which is the toolchain version string.
//
// Returns []string which contains the tags from go1.1 through go1.N.
func releaseTagsFor(version string) []string {
	minor := defaultReleaseMinor
	if rest, ok := strings.CutPrefix(version, "go1."); ok {
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if parsed, err := strconv.Atoi(rest[:end]); err == nil && parsed >= 1 {
			minor = parsed
		}
	}
	tags := make([]string, 0, minor)
	for number := 1; number <= minor; number++ {
		tags = append(tags, fmt.Sprintf("go1.%d", number))
	}
	return tags
}
