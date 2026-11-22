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

// Package preprocess expands Go assembly macros and directives. The token stream retains
// directive markers, build constraints and macro expansion locations.
//
// A macro takes parameters only when the opening parenthesis touches its name in #define.
// Without a following parenthesis, a function-like macro expands to its own name. Macro
// names expand even in disabled branches.
//
// A backslash can escape only a newline or another backslash. An escaped newline stays in
// the macro body, so one invocation can produce several statements.
package preprocess
