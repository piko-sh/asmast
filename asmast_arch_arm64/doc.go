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

// Package asmast_arch_arm64 supports ARM64 assembly with NEON and SVE.
//
// Vector operands may specify arrangements such as V0.S4 or lanes such as V1.S[2].
// Register lists accept consecutive registers such as [V1.S4, V2.S4] and SVE ranges such
// as [Z0.S-Z3.S].
package asmast_arch_arm64
