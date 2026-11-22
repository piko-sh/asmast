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

package asmast_arch_mips

import (
	"piko.sh/asmast/arch"
)

// NewMIPS returns the big-endian 32-bit mips architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes mips.
func NewMIPS(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesMips, tablesMipsShared)
	rules.Jump.ThreeOperands = true
	return arch.New(rules)
}

// NewMIPSLE returns the little-endian 32-bit mipsle architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes mipsle.
func NewMIPSLE(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesMipsle, tablesMipsleShared)
	rules.Jump.ThreeOperands = true
	return arch.New(rules)
}

// NewMIPS64 returns the big-endian 64-bit mips64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes mips64.
func NewMIPS64(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesMips64, tablesMips64Shared)
	rules.Jump.ThreeOperands = true
	return arch.New(rules)
}

// NewMIPS64LE returns the little-endian 64-bit mips64le architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes mips64le.
func NewMIPS64LE(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesMips64le, tablesMips64leShared)
	rules.Jump.ThreeOperands = true
	return arch.New(rules)
}
