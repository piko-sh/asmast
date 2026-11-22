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

package asmast_arch_x86

import (
	"errors"
	"fmt"
	"strings"

	"piko.sh/asmast/arch"
)

var (
	// suffixes lists the EVEX suffix combinations the Go assembler accepts.
	suffixes = map[string]bool{
		"":         true,
		"Z":        true,
		"SAE":      true,
		"SAE.Z":    true,
		"RN_SAE":   true,
		"RZ_SAE":   true,
		"RD_SAE":   true,
		"RU_SAE":   true,
		"RN_SAE.Z": true,
		"RZ_SAE.Z": true,
		"RD_SAE.Z": true,
		"RU_SAE.Z": true,
		"BCST":     true,
		"BCST.Z":   true,
	}
)

// NewAMD64 returns the amd64 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes amd64.
func NewAMD64(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tablesAmd64, tablesAmd64Shared)
	rules.Hooks.Suffix = suffix
	rules.List = arch.ListX86
	rules.Suffixes = true
	return arch.New(rules)
}

// New386 returns the 386 architecture.
//
// Takes options (...arch.Option) which configure the architecture.
//
// Returns *arch.Architecture which describes 386.
func New386(options ...arch.Option) *arch.Architecture {
	rules := arch.PlainRulesFor(options, tables386, tables386Shared)
	rules.Hooks.Suffix = suffix
	rules.List = arch.ListX86
	rules.Suffixes = true
	return arch.New(rules)
}

// suffix checks an EVEX suffix combination.
//
// Takes text (string) which is the suffix with its leading dots.
//
// Returns error which carries the Go toolchain's message for an invalid suffix.
func suffix(_ string, _ arch.Instruction, text string) error {
	condition := strings.TrimPrefix(text, ".")
	if suffixes[condition] {
		return nil
	}
	return inferSuffixError(condition)
}

// inferSuffixError explains why an EVEX suffix combination is invalid.
//
// Takes condition (string) which is the suffix without its leading dot.
//
// Returns error which explains the problem.
func inferSuffixError(condition string) error {
	seen := map[string]bool{}
	unknown := map[string]bool{}
	hasBroadcast := false
	hasRounding := false
	var messages []string
	parts := strings.Split(condition, ".")
	for index, part := range parts {
		switch part {
		case "Z":
			if index != len(parts)-1 {
				messages = append(messages, "Z suffix should be the last")
			}
		case "BCST":
			hasBroadcast = true
		case "SAE", "RN_SAE", "RZ_SAE", "RD_SAE", "RU_SAE":
			hasRounding = true
		default:
			if !unknown[part] {
				messages = append(messages, fmt.Sprintf("unknown suffix %q", part))
			}
			unknown[part] = true
		}
		if seen[part] {
			messages = append(messages, fmt.Sprintf("duplicate suffix %q", part))
		}
		seen[part] = true
	}
	if hasBroadcast && hasRounding {
		messages = append(messages, "can't combine rounding/SAE and broadcast")
	}
	if len(messages) == 0 {
		return errors.New("bad suffix combination")
	}
	return errors.New(strings.Join(messages, "; "))
}
