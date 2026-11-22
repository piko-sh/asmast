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

package architectures

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/asmast_arch_arm"
	"piko.sh/asmast/asmast_arch_arm64"
	"piko.sh/asmast/asmast_arch_loong64"
	"piko.sh/asmast/asmast_arch_mips"
	"piko.sh/asmast/asmast_arch_ppc64"
	"piko.sh/asmast/asmast_arch_riscv64"
	"piko.sh/asmast/asmast_arch_s390x"
	"piko.sh/asmast/asmast_arch_wasm"
	"piko.sh/asmast/asmast_arch_x86"
)

var (
	// ErrUnknownArchitecture is returned for a GOARCH asmast does not support.
	ErrUnknownArchitecture = errors.New("architectures: unknown architecture")

	// constructors maps each supported GOARCH to its constructor.
	constructors = map[string]func(...arch.Option) *arch.Architecture{
		"386":      asmast_arch_x86.New386,
		"amd64":    asmast_arch_x86.NewAMD64,
		"arm":      asmast_arch_arm.New,
		"arm64":    asmast_arch_arm64.New,
		"loong64":  asmast_arch_loong64.New,
		"mips":     asmast_arch_mips.NewMIPS,
		"mipsle":   asmast_arch_mips.NewMIPSLE,
		"mips64":   asmast_arch_mips.NewMIPS64,
		"mips64le": asmast_arch_mips.NewMIPS64LE,
		"ppc64":    asmast_arch_ppc64.NewPPC64,
		"ppc64le":  asmast_arch_ppc64.NewPPC64LE,
		"riscv64":  asmast_arch_riscv64.New,
		"s390x":    asmast_arch_s390x.New,
		"wasm":     asmast_arch_wasm.New,
	}
)

// New returns the architecture for a GOARCH.
//
// Takes goarch (string) which is the architecture name.
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes the architecture.
// Returns error which wraps ErrUnknownArchitecture for an unsupported GOARCH.
func New(goarch string, options ...arch.Option) (*arch.Architecture, error) {
	constructor, ok := constructors[goarch]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownArchitecture, goarch)
	}
	return constructor(options...), nil
}

// Supported returns the supported GOARCH names in sorted order.
//
// Returns []string which holds the names.
func Supported() []string {
	return slices.Sorted(maps.Keys(constructors))
}

// IsSupported reports whether a GOARCH is supported.
//
// Takes goarch (string) which is the architecture name.
//
// Returns bool which is true when supported.
func IsSupported(goarch string) bool {
	_, ok := constructors[goarch]
	return ok
}
