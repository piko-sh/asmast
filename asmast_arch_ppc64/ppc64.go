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

package asmast_arch_ppc64

import (
	"piko.sh/asmast/arch"
)

// NewPPC64 returns the big-endian ppc64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes ppc64.
func NewPPC64(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesPpc64, tablesPpc64Shared)
	rules.Jump.ThreeOperands = true
	rules.Jump.FourOperands = true
	rules.PairPlus = true
	rules.ScaledIndex = false
	return arch.New(rules)
}

// NewPPC64LE returns the little-endian ppc64le architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes ppc64le.
func NewPPC64LE(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesPpc64le, tablesPpc64leShared)
	rules.Jump.ThreeOperands = true
	rules.Jump.FourOperands = true
	rules.PairPlus = true
	rules.ScaledIndex = false
	return arch.New(rules)
}
