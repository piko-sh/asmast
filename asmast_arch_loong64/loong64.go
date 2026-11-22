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

package asmast_arch_loong64

import (
	"errors"
	"fmt"

	"piko.sh/asmast/arch"
)

var (
	// elementTypes lists the lane types shared by LSX and LASX.
	elementTypes = map[string]bool{"B": true, "H": true, "W": true, "V": true, "BU": true, "HU": true, "WU": true, "VU": true}

	// lsxArrangements lists arrangements for V registers.
	lsxArrangements = map[string]bool{"B16": true, "H8": true, "W4": true, "V2": true}

	// lasxArrangements lists arrangements for X registers.
	lasxArrangements = map[string]bool{"B32": true, "H16": true, "W8": true, "V4": true, "Q2": true}
)

// extensionValidator stores the inclusive LSX and LASX register bounds.
type extensionValidator struct {
	// err is the error from resolving the bounds, which every validation reports.
	err error

	// lsxFirst is REG_V0.
	lsxFirst int16

	// lsxLast is REG_V31.
	lsxLast int16

	// lasxFirst is REG_X0.
	lasxFirst int16

	// lasxLast is REG_X31.
	lasxLast int16
}

// newExtensionValidator resolves REG_V0 to REG_V31 and REG_X0 to REG_X31 from tables.
//
// Takes tables (*arch.Tables) which supplies the register constants.
//
// Returns extensionValidator which retains the first range error for every check.
func newExtensionValidator(tables *arch.Tables) extensionValidator {
	lsxFirst, lsxLast, err := tables.Range("REG_V0", "REG_V31")
	if err != nil {
		return extensionValidator{err: err, lsxFirst: 0, lsxLast: 0, lasxFirst: 0, lasxLast: 0}
	}
	lasxFirst, lasxLast, err := tables.Range("REG_X0", "REG_X31")
	if err != nil {
		return extensionValidator{err: err, lsxFirst: 0, lsxLast: 0, lasxFirst: 0, lasxLast: 0}
	}
	return extensionValidator{err: nil, lsxFirst: lsxFirst, lsxLast: lsxLast, lasxFirst: lasxFirst, lasxLast: lasxLast}
}

// validate checks a vector register arrangement or lane type.
//
// Takes register (int16) which is the register number.
// Takes extension (string) which is the arrangement or element type.
// Takes isIndex (bool) which is true for a lane index.
//
// Returns error when bounds are unavailable or the register or extension is invalid.
func (v extensionValidator) validate(register int16, extension string, isIndex bool) error {
	if v.err != nil {
		return v.err
	}
	lsx := register >= v.lsxFirst && register <= v.lsxLast
	lasx := register >= v.lasxFirst && register <= v.lasxLast
	return checkExtensionKind(register, extension, lsx, lasx, isIndex)
}

// New returns the loong64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes loong64.
func New(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesLoong64, tablesLoong64Shared)
	validator := newExtensionValidator(rules.Tables)
	rules.Jump.ThreeOperands = true
	rules.Suffixes = true
	rules.Extensions = true
	rules.Hooks.Extension = func(operand arch.Operand, extension string, _ int, _, isIndex bool) error {
		return validator.validate(operand.Register, extension, isIndex)
	}
	return arch.New(rules)
}

// checkExtensionKind checks the element type for a lane or the arrangement for a whole
// vector.
//
// Takes register (int16) which is the register number.
// Takes extension (string) which is the arrangement or element type.
// Takes lsx (bool) which is true for V0..V31.
// Takes lasx (bool) which is true for X0..X31.
// Takes isIndex (bool) which is true for a lane index.
//
// Returns error which carries the Go toolchain's message for an invalid extension.
func checkExtensionKind(register int16, extension string, lsx, lasx, isIndex bool) error {
	if !lsx && !lasx {
		return fmt.Errorf("Loong64 extension: invalid LSX/LASX register: %d", register)
	}
	switch {
	case isIndex:
		if !elementTypes[extension] {
			return errors.New("Loong64 extension: invalid LSX/LASX arrangement type: " + extension)
		}
	case lsx:
		if !lsxArrangements[extension] {
			return errors.New("Loong64 extension: invalid LSX arrangement type: " + extension)
		}
	default:
		if !lasxArrangements[extension] {
			return errors.New("Loong64 extension: invalid LASX arrangement type: " + extension)
		}
	}
	return nil
}
