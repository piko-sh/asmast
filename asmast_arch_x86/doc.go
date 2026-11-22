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

// Package asmast_arch_x86 describes the 386 and amd64 architectures to the asmast parser.
//
// Both share the x86 instruction set, including SSE, AVX, AVX2 and AVX-512, and the EVEX
// suffixes .Z, .BCST, .SAE and the rounding modes. AVX-512 opmask registers are written
// as ordinary operands, and the four-register forms take a simple range such as [Z0-Z3].
package asmast_arch_x86
