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

package goenv

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	// amd64MaximumVersion is the highest GOAMD64 microarchitecture level (v4).
	amd64MaximumVersion = 4

	// armFirstVersion is the first GOARM version.
	armFirstVersion = 5

	// armVersion6 is GOARM version 6.
	armVersion6 = 6

	// armVersion7 is GOARM version 7.
	armVersion7 = 7

	// armv8Major is the ARMv8 major version, whose minor version 1 adds LSE atomics.
	armv8Major = 8

	// powerFirstVersion is the first GOPPC64 level.
	powerFirstVersion = 8

	// powerMaximumVersion is the highest GOPPC64 processor level (power10).
	powerMaximumVersion = 10

	// riscvProfile22 is the RVA22 profile number.
	riscvProfile22 = 22

	// riscvProfile23 is the RVA23 profile number.
	riscvProfile23 = 23

	// arm64V9 identifies versions that also enable compatible v8 tags.
	arm64V9 = 9

	// arm64V9Offset converts a v9 minor version to the matching v8 minor version.
	arm64V9Offset = 5

	// arm64MinorLimit is the highest v8 minor version.
	arm64MinorLimit = 9

	// arm64V9MinorLimit is the highest v9 minor version.
	arm64V9MinorLimit = 5

	// arm64VersionLength is the length of a GOARM64 version such as "v8.0".
	arm64VersionLength = len("v8.0")
)

var (
	// ErrInvalidContext signals an invalid macro name, ARM setting or experiment.
	ErrInvalidContext = errors.New("goenv: invalid context")
)

// Context describes a target platform and its build settings. Empty architecture settings
// use the toolchain defaults.
type Context struct {
	// GOOS is the target operating system.
	GOOS string

	// GOARCH is the target architecture.
	GOARCH string

	// GO386 is the 386 floating-point mode.
	GO386 string

	// GOAMD64 is the amd64 microarchitecture level.
	GOAMD64 string

	// GOARM is the arm version and float mode.
	GOARM string

	// GOARM64 is the arm64 version and options.
	GOARM64 string

	// GOMIPS is the mips float mode.
	GOMIPS string

	// GOMIPS64 is the mips64 float mode.
	GOMIPS64 string

	// GOPPC64 is the ppc64 processor level.
	GOPPC64 string

	// GORISCV64 is the riscv64 profile.
	GORISCV64 string

	// GOEXPERIMENT changes the default experiments, as the environment variable does.
	GOEXPERIMENT string

	// BuildTags holds extra build tags, as -tags does.
	BuildTags []string
}

// Validate checks macro names, ARM settings and experiment names.
//
// GOOS, GOARCH and non-ARM architecture settings allow only ASCII letters, digits and
// underscores. Validate does not check platform support or BuildTags. GOARM accepts 5, 6
// or 7 with an optional float mode. GOARM64 accepts v8.0 to v8.9 or v9.0 to v9.5 with
// optional lse and crypto flags. GOEXPERIMENT accepts "none", known experiments and the
// regabi alias. Empty entries are ignored.
//
// Returns error which wraps ErrInvalidContext and names the first field that fails.
func (c Context) Validate() error {
	fields := []struct {
		name  string
		value string
	}{
		{name: "GOOS", value: c.GOOS},
		{name: "GOARCH", value: c.GOARCH},
		{name: "GO386", value: c.GO386},
		{name: "GOAMD64", value: c.GOAMD64},
		{name: "GOMIPS", value: c.GOMIPS},
		{name: "GOMIPS64", value: c.GOMIPS64},
		{name: "GOPPC64", value: c.GOPPC64},
		{name: "GORISCV64", value: c.GORISCV64},
	}
	for _, field := range fields {
		if field.value != "" && !validIdentifierSegment(field.value) {
			return fmt.Errorf("%w: %s=%q", ErrInvalidContext, field.name, field.value)
		}
	}
	if _, ok := parseGOARM(c.GOARM); c.GOARM != "" && !ok {
		return fmt.Errorf("%w: GOARM=%q must be 5, 6 or 7, optionally followed by ,softfloat or ,hardfloat", ErrInvalidContext, c.GOARM)
	}
	if _, ok := parseGOARM64(c.GOARM64); c.GOARM64 != "" && !ok {
		return fmt.Errorf("%w: GOARM64=%q must be v8.0 to v8.9 or v9.0 to v9.5, optionally followed by ,lse and ,crypto", ErrInvalidContext, c.GOARM64)
	}
	for entry := range strings.SplitSeq(c.GOEXPERIMENT, ",") {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if !validIdentifierSegment(trimmed) {
			return fmt.Errorf("%w: GOEXPERIMENT=%q", ErrInvalidContext, trimmed)
		}
		if !knownExperiment(trimmed) {
			return fmt.Errorf("%w: unknown GOEXPERIMENT %q", ErrInvalidContext, trimmed)
		}
	}
	return nil
}

// Experiments applies GOEXPERIMENT to the platform defaults. The target architecture
// determines whether regabiargs and regabiwrappers are enabled, even after "none".
//
// Returns []string which lists the enabled experiment names in sorted order.
func (c Context) Experiments() []string {
	enabled := map[string]bool{}
	for _, name := range baselineExperiments[c.GOOS+"/"+c.GOARCH] {
		enabled[name] = true
	}
	for name := range strings.SplitSeq(c.GOEXPERIMENT, ",") {
		enabled = applyExperiment(enabled, strings.TrimSpace(name))
	}
	switch c.GOARCH {
	case "amd64", "arm64", "loong64", "ppc64le", "ppc64", "riscv64", "s390x":
		enabled["regabiwrappers"] = true
		enabled["regabiargs"] = true
	default:
		enabled["regabiwrappers"] = false
		enabled["regabiargs"] = false
	}
	names := make([]string, 0, len(enabled))
	for name, on := range enabled {
		if on {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// AssemblerDefines lists the assembler macros for a package. Only packages that allow ABI
// selectors receive GOEXPERIMENT macros.
//
// Takes packagePath (string) which is the package's import path.
// Takes dynlink (bool) which is true for -dynlink builds.
//
// Returns []string which holds the flags in "NAME" or "NAME=VALUE" form.
func (c Context) AssemblerDefines(packagePath string, dynlink bool) []string {
	defines := []string{"GOOS_" + c.GOOS, "GOARCH_" + c.GOARCH}
	if packagePath == "runtime" && c.GOARCH == "386" && dynlink {
		defines = append(defines, "GOBUILDMODE_shared=1")
	}
	defines = append(defines, c.architectureDefines()...)
	if AllowsABISelectors(packagePath) {
		for _, experiment := range c.Experiments() {
			defines = append(defines, "GOEXPERIMENT_"+experiment)
		}
	}
	return defines
}

// ToolTags lists experiment and architecture tags without the extra tags in BuildTags.
//
// Returns []string which holds the tags.
func (c Context) ToolTags() []string {
	var tags []string
	for _, experiment := range c.Experiments() {
		tags = append(tags, "goexperiment."+experiment)
	}
	return append(tags, c.architectureTags()...)
}

// architectureDefines lists the architecture-specific assembler macros.
//
// Returns []string which holds the flags.
func (c Context) architectureDefines() []string {
	switch c.GOARCH {
	case "386":
		return []string{"GO386_" + setting(c.GO386, "GO386")}
	case "amd64":
		return []string{"GOAMD64_" + setting(c.GOAMD64, "GOAMD64")}
	case "mips", "mipsle":
		return []string{"GOMIPS_" + setting(c.GOMIPS, "GOMIPS")}
	case "mips64", "mips64le":
		return []string{"GOMIPS64_" + setting(c.GOMIPS64, "GOMIPS64")}
	case "ppc64", "ppc64le":
		switch setting(c.GOPPC64, "GOPPC64") {
		case "power10":
			return []string{"GOPPC64_power10", "GOPPC64_power9", "GOPPC64_power8"}
		case "power9":
			return []string{"GOPPC64_power9", "GOPPC64_power8"}
		default:
			return []string{"GOPPC64_power8"}
		}
	case "riscv64":
		return []string{"GORISCV64_" + setting(c.GORISCV64, "GORISCV64")}
	case "arm":
		switch armVersion(setting(c.GOARM, "GOARM")) {
		case armVersion7:
			return []string{"GOARM_7", "GOARM_6", "GOARM_5"}
		case armVersion6:
			return []string{"GOARM_6", "GOARM_5"}
		default:
			return []string{"GOARM_5"}
		}
	case "arm64":
		if settings, ok := parseGOARM64(setting(c.GOARM64, "GOARM64")); ok && settings.lse {
			return []string{"GOARM64_LSE"}
		}
	}
	return nil
}

// architectureTags lists build tags for the target architecture and its features.
//
// Returns []string which holds the tags.
func (c Context) architectureTags() []string {
	switch c.GOARCH {
	case "386":
		return []string{"386." + setting(c.GO386, "GO386")}
	case "amd64":
		level := min(versionNumber(strings.TrimPrefix(setting(c.GOAMD64, "GOAMD64"), "v")), amd64MaximumVersion)
		return numberedTags("amd64.v%d", 1, level)
	case "arm":
		return numberedTags("arm.%d", armFirstVersion, armVersion(setting(c.GOARM, "GOARM")))
	case "arm64":
		return arm64Tags(setting(c.GOARM64, "GOARM64"))
	case "mips", "mipsle":
		return []string{c.GOARCH + "." + setting(c.GOMIPS, "GOMIPS")}
	case "mips64", "mips64le":
		return []string{c.GOARCH + "." + setting(c.GOMIPS64, "GOMIPS64")}
	case "ppc64", "ppc64le":
		level := min(versionNumber(strings.TrimPrefix(setting(c.GOPPC64, "GOPPC64"), "power")), powerMaximumVersion)
		return numberedTags(c.GOARCH+".power%d", powerFirstVersion, level)
	case "riscv64":
		profile := versionNumber(strings.TrimSuffix(strings.TrimPrefix(setting(c.GORISCV64, "GORISCV64"), "rva"), "u64"))
		tags := []string{"riscv64.rva20u64"}
		if profile >= riscvProfile22 {
			tags = append(tags, "riscv64.rva22u64")
		}
		if profile >= riscvProfile23 {
			tags = append(tags, "riscv64.rva23u64")
		}
		return tags
	case "wasm":
		return []string{"wasm.satconv", "wasm.signext"}
	}
	return nil
}

// arm64Settings is a parsed GOARM64 value.
type arm64Settings struct {
	// major is the architecture's major version, 8 or 9.
	major int

	// minor is the minor version.
	minor int

	// lse is true when the LSE atomics are available.
	lse bool
}

// Default selects the toolchain defaults for a target platform.
//
// Takes goos (string) which is the operating system.
// Takes goarch (string) which is the architecture.
//
// Returns Context which sets only GOOS and GOARCH.
func Default(goos, goarch string) Context {
	return Context{
		GOOS:         goos,
		GOARCH:       goarch,
		GO386:        "",
		GOAMD64:      "",
		GOARM:        "",
		GOARM64:      "",
		GOMIPS:       "",
		GOMIPS64:     "",
		GOPPC64:      "",
		GORISCV64:    "",
		GOEXPERIMENT: "",
		BuildTags:    nil,
	}
}

// AllowsABISelectors reports whether a package may use ABI selectors such as
// <ABIInternal> in assembly.
//
// Takes packagePath (string) which is the import path.
//
// Returns bool which is true when selectors are allowed.
func AllowsABISelectors(packagePath string) bool {
	return abiSelectorPackages[packagePath]
}

// Platforms returns every goos/goarch pair the toolchain supports, in sorted order.
//
// Returns []string which holds the pairs.
func Platforms() []string {
	return slices.Sorted(maps.Keys(baselineExperiments))
}

// knownExperiment recognises "none", experiment names and the "regabi" alias. A "no"
// prefix disables an experiment or alias.
//
// Takes entry (string) which is one GOEXPERIMENT entry.
//
// Returns bool which is true when the toolchain accepts the entry.
func knownExperiment(entry string) bool {
	if entry == "none" {
		return true
	}
	name := strings.TrimPrefix(entry, "no")
	return name == "regabi" || knownExperiments[name]
}

// validIdentifierSegment reports whether text contains only ASCII letters, digits and
// underscores, so appending it to a macro prefix yields a valid assembler identifier.
//
// Takes text (string) which is the segment to check.
//
// Returns bool which is true when every byte is allowed.
func validIdentifierSegment(text string) bool {
	for index := range len(text) {
		character := text[index]
		isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
		isDigit := character >= '0' && character <= '9'
		if !isLetter && !isDigit && character != '_' {
			return false
		}
	}
	return true
}

// setting returns a setting or its toolchain default.
//
// Takes value (string) which is the configured value.
// Takes name (string) which is the setting's name.
//
// Returns string which is the effective value.
func setting(value, name string) string {
	if value != "" {
		return value
	}
	return toolchainDefaults[name]
}

// applyExperiment updates the experiment map in place.
//
// The "regabi" alias controls regabiwrappers and regabiargs. A "no" prefix disables the
// named experiments.
//
// A map write panics if enabled is nil and name is neither empty nor "none".
//
// Takes enabled (map[string]bool) which holds the experiments so far.
// Takes name (string) which is the entry.
//
// Returns map[string]bool which is a new empty map for "none" or the original map.
func applyExperiment(enabled map[string]bool, name string) map[string]bool {
	switch name {
	case "":
		return enabled
	case "none":
		return map[string]bool{}
	default:
	}
	value := true
	if strings.HasPrefix(name, "no") {
		name, value = name[2:], false
	}
	targets := []string{name}
	if name == "regabi" {
		targets = []string{"regabiwrappers", "regabiargs"}
	}
	for _, target := range targets {
		enabled[target] = value
	}
	return enabled
}

// parseGOARM64 reads the architecture version and LSE setting.
//
// Versions from v8.1 onward imply LSE. The crypto option does not affect the result.
//
// Takes value (string) which is the GOARM64 value.
//
// Returns arm64Settings which holds the parsed value.
// Returns bool which is false for a malformed value.
func parseGOARM64(value string) (arm64Settings, bool) {
	var none arm64Settings
	lse := false
	for {
		if trimmed, found := strings.CutSuffix(value, ",lse"); found {
			value, lse = trimmed, true
			continue
		}
		if trimmed, found := strings.CutSuffix(value, ",crypto"); found {
			value = trimmed
			continue
		}
		break
	}
	if len(value) != arm64VersionLength || value[0] != 'v' || value[2] != '.' {
		return none, false
	}
	major, minor := int(value[1]-'0'), int(value[3]-'0')
	switch {
	case major == armv8Major && minor <= arm64MinorLimit:
	case major == arm64V9 && minor <= arm64V9MinorLimit:
	default:
		return none, false
	}
	return arm64Settings{major: major, minor: minor, lse: lse || major > armv8Major || minor >= 1}, true
}

// parseGOARM reads the ARM version after stripping an optional ",softfloat" suffix and
// then an optional ",hardfloat" suffix.
//
// Takes value (string) which is the GOARM value.
//
// Returns int which is the version.
// Returns bool which is false for a malformed value.
func parseGOARM(value string) (int, bool) {
	value = strings.TrimSuffix(value, ",softfloat")
	value = strings.TrimSuffix(value, ",hardfloat")
	switch value {
	case "5":
		return armFirstVersion, true
	case "6":
		return armVersion6, true
	case "7":
		return armVersion7, true
	default:
		return 0, false
	}
}

// numberedTags returns one tag per number from first to last.
//
// Takes format (string) which formats one number.
// Takes first (int) which is the first number.
// Takes last (int) which is the last number.
//
// Returns []string which holds the tags.
func numberedTags(format string, first, last int) []string {
	var tags []string
	for number := first; number <= last; number++ {
		tags = append(tags, fmt.Sprintf(format, number))
	}
	return tags
}

// versionNumber parses a decimal number, returning zero for malformed text.
//
// Takes text (string) which is the number.
//
// Returns int which is the value.
func versionNumber(text string) int {
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return value
}

// armVersion uses the configured ARM version, falling back to the toolchain default and
// then version 5.
//
// Takes value (string) which is the GOARM value.
//
// Returns int which is 5, 6 or 7.
func armVersion(value string) int {
	if version, ok := parseGOARM(value); ok {
		return version
	}
	if version, ok := parseGOARM(toolchainDefaults["GOARM"]); ok {
		return version
	}
	return armFirstVersion
}

// arm64Tags lists ARM64 version tags, including the compatible v8 levels for v9.
//
// Takes value (string) which is the GOARM64 value.
//
// Returns []string which holds the tags, nil for a malformed value.
func arm64Tags(value string) []string {
	settings, ok := parseGOARM64(value)
	if !ok {
		return nil
	}
	tags := numberedTags(fmt.Sprintf("arm64.v%d.%%d", settings.major), 0, settings.minor)
	if settings.major == arm64V9 {
		tags = append(tags, numberedTags("arm64.v8.%d", 0, min(settings.minor+arm64V9Offset, arm64MinorLimit))...)
	}
	return tags
}
