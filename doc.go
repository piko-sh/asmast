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

// Package asmast parses Go assembly into a syntax tree that retains source positions,
// comments, directives and macro expansions.
//
// ParseFile reads source bytes and ParseFS reads a file from an fs.FS. Both infer the
// target from a name such as add_amd64.s unless you supply an architecture. Use
// WithPackagePath to qualify symbols that start with a middle dot.
//
// Check the returned error before inspecting File.Diagnostics for source problems. The
// parser checks syntax, suffixes and pseudo-instructions. It leaves instruction-specific
// operand counts and kinds to the assembler.
package asmast
