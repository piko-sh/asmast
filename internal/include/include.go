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

package include

import (
	"context"
	"embed"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"piko.sh/asmast/preprocess"
)

const (
	// Directory names the include directory to pass to
	// preprocess.Options.IncludeDirectories.
	Directory = "$GOROOT/pkg/include"
)

// Opener serves the bundled headers under Directory.
type Opener struct{}

var (
	// files holds the bundled Go toolchain headers under goroot.
	//
	//go:embed goroot/*.h
	files embed.FS

	_ preprocess.IncludeOpener = Opener{}
)

// OpenInclude returns a bundled header when the candidate names one under Directory.
//
// Takes candidate (string) which is the path to open.
// Takes limit (int64) which caps the header size only when positive.
//
// Returns []byte which holds a copy of the header.
// Returns error which reports the cancellation cause, preprocess.ErrIncludeNotFound for a
// missing header or preprocess.ErrIncludeTooLarge for an oversized header.
func (Opener) OpenInclude(ctx context.Context, candidate string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, context.Cause(ctx)
	}
	candidate = filepath.ToSlash(candidate)
	prefix := Directory + "/"
	name, found := strings.CutPrefix(candidate, prefix)
	if !found {
		return nil, preprocess.ErrIncludeNotFound
	}
	content, err := files.ReadFile("goroot/" + path.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", preprocess.ErrIncludeNotFound, err)
	}
	if limit > 0 && int64(len(content)) > limit {
		return nil, fmt.Errorf("%w: %s is more than %d bytes", preprocess.ErrIncludeTooLarge, candidate, limit)
	}
	return content, nil
}

// Read returns a bundled header by name.
//
// Takes name (string) which is the header name, such as "textflag.h".
//
// Returns []byte which is the content.
// Returns error which reports a missing or unreadable header.
func Read(name string) ([]byte, error) {
	return files.ReadFile("goroot/" + path.Clean(name))
}
