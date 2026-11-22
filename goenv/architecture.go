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

package goenv

import (
	"path"
	"strings"
)

var (
	// architectures lists recognised GOARCH file name suffixes.
	architectures = map[string]bool{
		"386": true, "amd64": true, "arm": true, "arm64": true, "loong64": true, "mips": true, "mipsle": true,
		"mips64": true, "mips64le": true, "ppc64": true, "ppc64le": true, "riscv64": true, "s390x": true, "wasm": true,
	}
)

// ArchitectureOf finds the GOARCH in a _GOARCH.s or _GOARCH_test.s file name without
// evaluating build constraints.
//
// Takes name (string) which is the file name or path.
//
// Returns string which names the architecture, or "" for an unrecognised suffix.
func ArchitectureOf(name string) string {
	normalised := strings.ReplaceAll(name, "\\", "/")
	if normalised == "" || strings.HasSuffix(normalised, "/") {
		return ""
	}
	base, hasSuffix := strings.CutSuffix(path.Base(normalised), ".s")
	if !hasSuffix {
		return ""
	}
	base = strings.TrimSuffix(base, "_test")
	parts := strings.Split(base, "_")
	if len(parts) < 2 {
		return ""
	}
	if last := parts[len(parts)-1]; architectures[last] {
		return last
	}
	return ""
}
