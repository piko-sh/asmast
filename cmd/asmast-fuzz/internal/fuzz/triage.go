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
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"piko.sh/asmast/architectures"
	"piko.sh/safedisk"
)

const (
	// maximumSavedBytes caps each saved file Triage and ReadSaved read.
	maximumSavedBytes = 1 << 20

	// seedPrefix starts the line of a saved description that names the seed.
	seedPrefix = "seed "
)

var (
	// ErrInvalidFinding is returned when a saved finding cannot be read back.
	ErrInvalidFinding = errors.New("fuzz: invalid saved finding")

	// signatureRules lists substitutions for file names, labels and numbers.
	signatureRules = []struct {
		pattern     *regexp.Regexp
		replacement string
	}{
		{pattern: regexp.MustCompile(`fuzz_\w+\.s`), replacement: "FILE"},
		{pattern: regexp.MustCompile(`line \d+`), replacement: "line N"},
		{pattern: regexp.MustCompile(`label\d+`), replacement: "labelN"},
		{pattern: regexp.MustCompile(`\b\d+\b`), replacement: "N"},
	}
)

// Saved is a finding read back from a findings directory.
type Saved struct {
	// Path is the path of the saved source.
	Path string

	// GOARCH is the architecture the finding was made on.
	GOARCH string

	// Seed is the tape seed that produced it, as saved.
	Seed string

	// Source is the minimised source.
	Source []byte

	// Mismatches holds the saved disagreements, one per line.
	Mismatches []string
}

// Group collects findings with the same signature.
type Group struct {
	// Signature is the normalised first mismatch the findings share.
	Signature string

	// Findings holds the findings, shortest source first.
	Findings []Saved
}

// ReadSaved loads a source and its optional description. A missing description leaves the
// seed empty and mismatches nil.
//
// Takes path (string) which is the .s file Save wrote.
//
// Returns Saved which is the finding.
// Returns error which wraps ErrInvalidFinding when the source's directory is not named
// for a supported GOARCH, or the source or its description cannot be read.
func ReadSaved(path string) (Saved, error) {
	directory, name := filepath.Split(path)
	goarch := filepath.Base(filepath.Clean(directory))
	if !architectures.IsSupported(goarch) {
		return Saved{}, fmt.Errorf("%w: %s is not under a directory named for a supported GOARCH (found %q)", ErrInvalidFinding, path, goarch)
	}
	sandbox, err := safedisk.NewSandbox(filepath.Clean(directory), safedisk.ModeReadOnly)
	if err != nil {
		return Saved{}, fmt.Errorf("%w: %w", ErrInvalidFinding, err)
	}
	saved, readError := readSaved(sandbox, name)
	if err := errors.Join(readError, sandbox.Close()); err != nil {
		return Saved{}, err
	}
	saved.Path = path
	saved.GOARCH = goarch
	return saved, nil
}

// Triage groups findings by their first mismatch signature, largest group first. Findings
// without mismatches share the empty signature.
//
// Takes directory (string) which is the findings directory, holding one directory per
// GOARCH.
//
// Returns []Group which holds the groups.
// Returns error when the glob pattern is invalid or a finding cannot be read.
func Triage(directory string) ([]Group, error) {
	paths, err := filepath.Glob(filepath.Join(directory, "*", "*.s"))
	if err != nil {
		return nil, fmt.Errorf(wrapFormat, err)
	}
	bySignature := map[string]*Group{}
	for _, path := range paths {
		saved, readError := ReadSaved(path)
		if readError != nil {
			return nil, readError
		}
		shared := ""
		if len(saved.Mismatches) > 0 {
			shared = signature(saved.Mismatches[0])
		}
		group, found := bySignature[shared]
		if !found {
			group = &Group{Signature: shared, Findings: nil}
			bySignature[shared] = group
		}
		group.Findings = append(group.Findings, saved)
	}
	groups := make([]Group, 0, len(bySignature))
	for _, group := range bySignature {
		slices.SortFunc(group.Findings, func(left, right Saved) int {
			return cmp.Or(cmp.Compare(len(left.Source), len(right.Source)), strings.Compare(left.Path, right.Path))
		})
		groups = append(groups, *group)
	}
	slices.SortFunc(groups, func(left, right Group) int {
		return cmp.Or(cmp.Compare(len(right.Findings), len(left.Findings)), strings.Compare(left.Signature, right.Signature))
	})
	return groups, nil
}

// signature normalises a mismatch for grouping similar findings.
//
// Takes mismatch (string) which is a mismatch as saved.
//
// Returns string which is the signature.
func signature(mismatch string) string {
	for _, rule := range signatureRules {
		mismatch = rule.pattern.ReplaceAllString(mismatch, rule.replacement)
	}
	return mismatch
}

// readSaved loads a source and any matching description.
//
// Takes sandbox (safedisk.Sandbox) which is rooted at the finding's directory.
// Takes name (string) which is the source's file name.
//
// Returns Saved which holds the source, seed and mismatches.
// Returns error which wraps ErrInvalidFinding when a file cannot be read.
func readSaved(sandbox safedisk.Sandbox, name string) (Saved, error) {
	source, _, err := sandbox.ReadFileLimit(name, maximumSavedBytes)
	if err != nil {
		return Saved{}, fmt.Errorf("%w: %s: %w", ErrInvalidFinding, name, err)
	}
	saved := Saved{Path: "", GOARCH: "", Seed: "", Source: source, Mismatches: nil}
	description, _, err := sandbox.ReadFileLimit(strings.TrimSuffix(name, ".s")+".txt", maximumSavedBytes)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return saved, nil
	case err != nil:
		return Saved{}, fmt.Errorf("%w: %s: %w", ErrInvalidFinding, name, err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(description)), "\n") {
		if seed, found := strings.CutPrefix(line, seedPrefix); found && saved.Seed == "" {
			saved.Seed = seed
			continue
		}
		if line != "" {
			saved.Mismatches = append(saved.Mismatches, line)
		}
	}
	return saved, nil
}
