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

package goasm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// NumberRange maps register numbers First..Last of a prefix such as R(n) to registers
// Register..Register+(Last-First).
type NumberRange struct {
	// First is the first number.
	First int `json:"first"`

	// Last is the last number.
	Last int `json:"last"`

	// Register is the register for First.
	Register int16 `json:"register"`
}

// DumpInstruction describes one instruction word.
type DumpInstruction struct {
	// Canonical is the name the Go assembler prints.
	Canonical string `json:"canonical"`

	// Suffixes lists the RISC-V suffixes the instruction accepts.
	Suffixes []string `json:"suffixes,omitempty"`

	// Jump is true when the Go assembler treats the word as a jump.
	Jump bool `json:"jump"`
}

// ArchDump holds one architecture's tables.
type ArchDump struct {
	// Instructions maps each instruction word to its description.
	Instructions map[string]DumpInstruction `json:"instructions"`

	// Registers maps each register name to its number.
	Registers map[string]int16 `json:"registers"`

	// RegisterNames maps each register number, as a decimal string, to its printed name.
	RegisterNames map[string]string `json:"registernames"`

	// Prefixes maps each register prefix to its number ranges.
	Prefixes map[string][]NumberRange `json:"prefixes"`

	// Special maps each special operand name to its printed name.
	Special map[string]string `json:"special"`

	// Constants holds register constants used by validation.
	Constants map[string]int64 `json:"constants"`

	// GOARCH is the architecture.
	GOARCH string `json:"goarch"`

	// Family is the architecture family.
	Family string `json:"family"`

	// PtrSize is the pointer size in bytes.
	PtrSize int `json:"ptrsize"`

	// Shared is true for the -shared variant.
	Shared bool `json:"shared"`

	// BigEndian is true for big-endian architectures.
	BigEndian bool `json:"bigendian"`
}

// ExperimentDump lists the GOEXPERIMENTs enabled by default on a platform.
type ExperimentDump struct {
	// GOOS is the operating system.
	GOOS string `json:"goos"`

	// GOARCH is the architecture.
	GOARCH string `json:"goarch"`

	// Experiments holds the enabled experiment names.
	Experiments []string `json:"experiments"`
}

// Dump holds the assembler tables and default toolchain settings.
type Dump struct {
	// Version is the toolchain version.
	Version string `json:"version"`

	// Architectures holds each architecture, with and without -shared.
	Architectures []ArchDump `json:"architectures"`

	// Experiments holds the default experiments per platform.
	Experiments []ExperimentDump `json:"experiments"`

	// Defaults maps GO386, GOAMD64 and the other per-architecture settings to the
	// toolchain's default values.
	Defaults map[string]string `json:"defaults"`

	// AllowABI lists the packages whose assembly may use ABI selectors.
	AllowABI []string `json:"allowabi"`

	// KnownExperiments lists every GOEXPERIMENT name the toolchain accepts.
	KnownExperiments []string `json:"knownexperiments"`
}

// sourcePackages lists directories under GOROOT/src as import paths, skipping hidden
// directories and testdata.
//
// Returns []string which holds the import paths.
// Returns error when the tree cannot be walked.
func (t Toolchain) sourcePackages() ([]string, error) {
	root := filepath.Join(t.GOROOT, "src")
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if !entry.IsDir() {
			return nil
		}
		if name := entry.Name(); name == "testdata" || strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}
		relative, relativeError := filepath.Rel(root, path)
		if relativeError != nil || relative == "." {
			return relativeError
		}
		paths = append(paths, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: walking GOROOT/src: %w", errBuild, err)
	}
	return paths, nil
}

// output runs the go command and returns its standard output.
//
// Takes arguments (...string) which are the go command's arguments.
//
// Returns string which is the output.
// Returns error when the command fails.
func (t Toolchain) output(ctx context.Context, arguments ...string) (string, error) {
	command := Command(ctx, t.GoCommand, arguments...)
	stderr := NewTail(stderrTailBytes)
	command.Stderr = stderr
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("%w: go %s: %w: %s", errBuild, strings.Join(arguments, " "), err, stderr)
	}
	return string(output), nil
}

// RunDump builds and runs the table dumper.
//
// Returns Dump which holds the tables.
// Returns Toolchain which is the toolchain the tables came from.
// Returns error when the toolchain is missing or a step fails.
func RunDump(ctx context.Context) (Dump, Toolchain, error) {
	var result Dump
	toolchain, err := Detect(ctx)
	if err != nil {
		return result, toolchain, err
	}
	binary, err := toolchain.build(ctx, "asmast-dump", []overlayFile{
		{template: "dump_main.go.txt", target: "cmd/asm/internal/asmastdump/main.go"},
	}, "cmd/asm/internal/asmastdump")
	if err != nil {
		return result, toolchain, err
	}
	platforms, err := toolchain.output(ctx, "tool", "dist", "list")
	if err != nil {
		return result, toolchain, err
	}
	packages, err := toolchain.sourcePackages()
	if err != nil {
		return result, toolchain, err
	}
	command := Command(ctx, binary,
		"-platforms="+strings.Join(strings.Fields(platforms), ","),
		"-packages="+strings.Join(packages, ","))
	var stdout bytes.Buffer
	stderr := NewTail(stderrTailBytes)
	command.Stdout = &stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return result, toolchain, fmt.Errorf("%w: dump: %w: %s", errBuild, err, stderr)
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return result, toolchain, fmt.Errorf("%w: dump output: %w", errBuild, err)
	}
	return result, toolchain, nil
}
