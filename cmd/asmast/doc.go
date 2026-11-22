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

// Command asmast parses, checks and formats Go assembly.
//
// Use parse to print a syntax tree and check to report diagnostics. The fmt command
// prints formatted source by default. Pass -l to list changed files or -w to rewrite
// them.
//
// The functions command lists functions and data symbols, including block trees for wasm
// functions. The tokens command prints preprocessed tokens. Use parity to compare results
// with the Go assembler.
//
// Run asmast followed by a command and -h for flags. Use -arch when the file name lacks a
// _GOARCH suffix.
package main
