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

package asmast_arch_riscv64

import (
	"fmt"
	"slices"
	"strings"

	"piko.sh/asmast/arch"
)

// New returns the riscv64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes riscv64.
func New(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesRiscv64, tablesRiscv64Shared)
	rules.Jump.ThreeOperands = true
	rules.Suffixes = true
	rules.SpecialOperands = true
	rules.Hooks.Suffix = suffix
	return arch.New(rules)
}

// suffix checks a RISC-V suffix against the instruction's accepted suffixes.
//
// Takes instruction (arch.Instruction) which describes the instruction.
// Takes text (string) which is the suffix with its leading dots.
//
// Returns error which carries the Go assembler's message for an invalid suffix.
func suffix(_ string, instruction arch.Instruction, text string) error {
	trimmed := strings.TrimPrefix(text, ".")
	if trimmed == "" {
		return nil
	}
	if slices.Contains(instruction.Suffixes, trimmed) {
		return nil
	}
	return fmt.Errorf("unrecognized suffix .%q", text)
}
