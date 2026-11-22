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

package fuzz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/fuzzkit/reduce"
	"piko.sh/fuzzkit/tape"
	"piko.sh/safedisk"
)

const (
	// filePermissions is used for written files.
	filePermissions = 0o600

	// directoryPermissions is used for created directories.
	directoryPermissions = 0o750

	// findingNameLength is the number of hex digits naming a saved finding.
	findingNameLength = 16

	// wrapFormat wraps an error with the package prefix.
	wrapFormat = "fuzz: %w"
)

// Finding is a disagreement between asmast and the Go assembler on generated source.
type Finding struct {
	// Recording is the tape that generated the original source.
	Recording *tape.Recording

	// GOARCH is the architecture.
	GOARCH string

	// Lines holds the minimised source's lines.
	Lines []string

	// Mismatches holds the disagreements on the minimised source.
	Mismatches []corpus.Mismatch

	// Seed is the tape seed.
	Seed uint64
}

// Source returns the minimised source.
//
// Returns string which is the source with a final newline.
func (f *Finding) Source() string {
	return strings.Join(f.Lines, "\n") + "\n"
}

// Runner generates sources for one architecture and checks them against the oracle.
type Runner struct {
	// generator produces the sources.
	generator *Generator

	// scratch is the sandbox holding the temporary source file.
	scratch safedisk.Sandbox

	// environment holds the oracle.
	environment corpus.Environment
}

// NewRunner opens a scratch directory for one architecture.
//
// Call Close after the last run. Concurrent runners for the same architecture need
// separate directories.
//
// Takes goarch (string) which is the architecture.
// Takes environment (corpus.Environment) which holds the oracle.
// Takes directory (string) which is a scratch directory for the generated file.
//
// Returns *Runner which checks generated sources.
// Returns error when the architecture is unknown or the scratch directory cannot be
// opened.
func NewRunner(goarch string, environment corpus.Environment, directory string) (*Runner, error) {
	generator, err := newGenerator(goarch)
	if err != nil {
		return nil, err
	}
	scratch, err := safedisk.NewSandbox(directory, safedisk.ModeReadWrite)
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	return &Runner{generator: generator, scratch: scratch, environment: environment}, nil
}

// Close releases the runner's scratch sandbox.
//
// Returns error when the sandbox cannot be closed.
func (r *Runner) Close() error {
	return r.scratch.Close()
}

// Run checks assembly generated from a seed and minimises disagreements.
//
// Cancellation during minimisation preserves the original finding. Calls on the same
// runner must run serially because they share a source file.
//
// Takes seed (uint64) which seeds the tape.
//
// Returns *Finding which describes the disagreement, or nil for agreement, an assembler
// panic or a failed check.
// Returns bool which reports whether the assembler panicked on the original source.
// Returns error when the initial or final check fails.
func (r *Runner) Run(ctx context.Context, seed uint64) (*Finding, bool, error) {
	source := tape.New(seed)
	lines := r.generator.File(source)
	mismatches, crashed, err := r.check(ctx, lines)
	if err != nil || crashed || len(mismatches) == 0 {
		return nil, crashed, err
	}
	minimal, final, err := minimise(ctx, lines, mismatches, r.check)
	if err != nil {
		return nil, false, err
	}
	return &Finding{Recording: source.Recording(), GOARCH: r.generator.GOARCH(), Lines: minimal, Mismatches: final, Seed: seed}, false, nil
}

// check compares asmast and the Go assembler on source lines.
//
// Takes lines ([]string) which hold the source.
//
// Returns []corpus.Mismatch which holds the disagreements, nil when the Go assembler
// panicked.
// Returns bool which is true when the Go assembler panicked.
// Returns error when the source cannot be written or the oracle fails.
func (r *Runner) check(ctx context.Context, lines []string) ([]corpus.Mismatch, bool, error) {
	name := "fuzz_" + r.generator.GOARCH() + ".s"
	if err := r.scratch.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), filePermissions); err != nil {
		return nil, false, fmt.Errorf(wrapFormat, err)
	}
	path := filepath.Join(r.scratch.Root(), name)
	goos := operatingSystem(r.generator.GOARCH())
	current := corpus.Case{
		Name:               path,
		Path:               path,
		GOOS:               goos,
		GOARCH:             r.generator.GOARCH(),
		PackagePath:        "example.com/fuzz",
		ObjectDirectory:    "",
		Defines:            goenv.Default(goos, r.generator.GOARCH()).AssemblerDefines("example.com/fuzz", false),
		IncludeDirectories: nil,
		Dynlink:            false,
		ExpectClean:        false,
	}
	result, err := corpus.Compare(ctx, r.environment, current)
	if err != nil {
		return nil, false, err
	}
	if slices.ContainsFunc(result.Mismatches, func(mismatch corpus.Mismatch) bool {
		return mismatch.Kind == corpus.KindOraclePanic
	}) {
		return nil, true, nil
	}
	return result.Mismatches, false, nil
}

// checkFunction compares assembly with the Go assembler.
//
// Takes lines ([]string) which holds the source lines.
//
// Returns []corpus.Mismatch which lists disagreements.
// Returns bool which reports whether the assembler panicked.
// Returns error when the comparison fails.
type checkFunction func(ctx context.Context, lines []string) ([]corpus.Mismatch, bool, error)

// Save writes a finding under directory/GOARCH as the minimised source, its tape and a
// description, named by the hash of the source.
//
// Takes directory (string) which is the findings directory.
// Takes finding (*Finding) which supplies the source, tape and mismatch details.
//
// Returns string which is the path of the saved source.
// Returns error when a file cannot be written.
func Save(directory string, finding *Finding) (string, error) {
	sum := sha256.Sum256([]byte(finding.Source()))
	name := hex.EncodeToString(sum[:])[:findingNameLength]
	if err := os.MkdirAll(directory, directoryPermissions); err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	findings, err := safedisk.NewSandbox(directory, safedisk.ModeReadWrite)
	if err != nil {
		return "", fmt.Errorf(wrapFormat, err)
	}
	saveError := saveFinding(findings, name, finding)
	if err := errors.Join(saveError, findings.Close()); err != nil {
		return "", err
	}
	return filepath.Join(directory, finding.GOARCH, name+".s"), nil
}

// saveFinding writes a finding's source, tape and description into the sandbox.
//
// Takes findings (safedisk.Sandbox) which is the findings directory.
// Takes name (string) which is the base name of the files.
// Takes finding (*Finding) which supplies the source, tape and mismatch details.
//
// Returns error when a file cannot be written.
func saveFinding(findings safedisk.Sandbox, name string, finding *Finding) error {
	if err := findings.MkdirAll(finding.GOARCH, directoryPermissions); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	var description strings.Builder
	_, _ = fmt.Fprintf(&description, "seed %d\n", finding.Seed)
	for _, mismatch := range finding.Mismatches {
		description.WriteString(mismatch.String() + "\n")
	}
	base := filepath.Join(finding.GOARCH, name)
	files := []struct {
		path    string
		content []byte
	}{
		{path: base + ".s", content: []byte(finding.Source())},
		{path: base + ".tape", content: finding.Recording.Marshal()},
		{path: base + ".txt", content: []byte(description.String())},
	}
	for _, file := range files {
		if err := findings.WriteFileAtomic(file.path, file.content, filePermissions); err != nil {
			return fmt.Errorf(wrapFormat, err)
		}
	}
	return nil
}

// minimise reduces a source while preserving the first mismatch kind across candidate
// checks.
//
// An empty mismatches slice causes a panic.
//
// Takes lines ([]string) which hold the original source.
// Takes mismatches ([]corpus.Mismatch) which hold the original disagreements.
// Takes check (checkFunction) which compares a candidate source.
//
// Returns []string which holds the minimised lines, or the original lines when ctx ended
// first or the minimised source no longer disagrees cleanly.
// Returns []corpus.Mismatch which holds the disagreements on the returned lines.
// Returns error when the final check fails for a reason other than ctx ending.
func minimise(
	ctx context.Context,
	lines []string,
	mismatches []corpus.Mismatch,
	check checkFunction,
) ([]string, []corpus.Mismatch, error) {
	kind := mismatches[0].Kind
	minimal := reduce.Sequence(ctx, lines, func(reduceContext context.Context, candidate []string) bool {
		found, candidateCrashed, checkError := check(reduceContext, candidate)
		return checkError == nil && !candidateCrashed && slices.ContainsFunc(found, func(mismatch corpus.Mismatch) bool {
			return mismatch.Kind == kind
		})
	})
	if ctx.Err() != nil {
		return lines, mismatches, nil
	}
	final, finalCrashed, err := check(ctx, minimal)
	switch {
	case ctx.Err() != nil, err == nil && (finalCrashed || len(final) == 0):
		return lines, mismatches, nil
	case err != nil:
		return nil, nil, err
	}
	return minimal, final, nil
}

// operatingSystem selects js for wasm and linux for all other architectures.
//
// Takes goarch (string) which is the architecture.
//
// Returns string which is the operating system.
func operatingSystem(goarch string) string {
	if goarch == "wasm" {
		return "js"
	}
	return "linux"
}
