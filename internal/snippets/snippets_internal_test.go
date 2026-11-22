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

package snippets

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/internal/conformance"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/goasm"
)

const (
	suite        = "testdata"
	closeTimeout = 30 * time.Second
)

var (
	errCloseTimeout = errors.New("snippet oracle did not close in time")
	update          = flag.Bool("update", false, "record expected.txt for snippets the Go assembler agrees with")
)

func TestSnippets(t *testing.T) {
	all, err := Load(suite)
	require.NoError(t, err)
	require.NotEmpty(t, all)
	environment, oracleAvailable := oracleEnvironment(t)
	if *update {
		require.True(t, oracleAvailable, "-update needs the Go assembler oracle; run without -short")
	}
	for _, snippet := range all {
		t.Run(snippet.Name, func(t *testing.T) {
			if snippet.Spec.KnownBug != "" && snippet.Expected == nil && !oracleAvailable {
				t.Skip(snippet.Spec.KnownBug)
			}
			file, parseError := snippet.Parse(t.Context(), snippet.Input)
			require.NoError(t, parseError)
			requireConformance(t, snippet, file)
			rendering, renderError := Render(file)
			require.NoError(t, renderError)
			if oracleAvailable {
				requireOracleAgreement(t, environment, snippet)
			}
			if *update && snippet.Spec.KnownBug == "" {
				require.NoError(t, Write(suite, snippet.Name, rendering))
				return
			}
			if snippet.Spec.KnownBug != "" && snippet.Expected == nil {
				return
			}
			require.NotNil(t, snippet.Expected, "no %s recorded; run go test -run TestSnippets -update", expectedName)
			assert.Equal(t, string(snippet.Expected), rendering)
		})
	}
}

func TestSnippetsAreUniqueAndNumbered(t *testing.T) {
	t.Parallel()

	all, err := Load(suite)
	require.NoError(t, err)
	numbers := map[string]string{}
	inputs := map[[sha256.Size]byte]string{}
	for _, snippet := range all {
		number, slug, found := strings.Cut(snippet.Name, "_")
		require.True(t, found && len(number) == 4 && slug != "", "%s is not NNNN_slug", snippet.Name)
		previous, seen := numbers[number]
		require.False(t, seen, "%s and %s share number %s", previous, snippet.Name, number)
		numbers[number] = snippet.Name
		digest := sha256.Sum256(snippet.Input)
		duplicate, repeated := inputs[digest]
		require.False(t, repeated, "%s repeats the input of %s", snippet.Name, duplicate)
		inputs[digest] = snippet.Name
		_, archError := architectures.New(snippet.Spec.GOARCH)
		require.NoError(t, archError, snippet.Name)
	}
}

func TestLoadRejectsMalformedSnippets(t *testing.T) {
	t.Parallel()

	for name, files := range map[string]map[string]string{
		"missing input":     {specName: `{"description":"d","goarch":"amd64","origin":"o"}`},
		"missing spec":      {inputName: "\tRET\n"},
		"unknown field":     {inputName: "\tRET\n", specName: `{"description":"d","goarch":"amd64","origin":"o","extra":1}`},
		"empty description": {inputName: "\tRET\n", specName: `{"description":"","goarch":"amd64","origin":"o"}`},
	} {
		root := t.TempDir()
		directory := filepath.Join(root, "0001_case")
		require.NoError(t, os.MkdirAll(directory, 0o750))
		for file, content := range files {
			require.NoError(t, os.WriteFile(filepath.Join(directory, file), []byte(content), 0o600))
		}
		_, err := Load(root)
		require.ErrorIs(t, err, ErrInvalidSnippet, name)
	}
}

func requireConformance(t *testing.T, snippet Snippet, file *ast.File) {
	t.Helper()
	architecture, err := architectures.New(snippet.Spec.GOARCH)
	require.NoError(t, err)
	reparse := func(formatted []byte) (*ast.File, error) { return snippet.Parse(t.Context(), formatted) }
	require.NoError(t, conformance.Check(file, architecture.Rules().Tables, reparse))
}

func requireOracleAgreement(t *testing.T, environment corpus.Environment, snippet Snippet) {
	t.Helper()
	result, err := corpus.Compare(t.Context(), environment, snippet.Case())
	require.NoError(t, err)
	if snippet.Spec.KnownBug != "" {
		require.NotEmpty(t, result.Mismatches, "%s appears fixed: clear knownBug and run -update", snippet.Name)
		return
	}
	var details []string
	for _, mismatch := range result.Mismatches {
		details = append(details, mismatch.String())
	}
	require.Empty(t, details, "asmast and the Go assembler disagree")
}

func oracleEnvironment(t *testing.T) (corpus.Environment, bool) {
	t.Helper()
	if testing.Short() {
		return corpus.Environment{Oracle: nil, IncludeDirectories: nil}, false
	}
	toolchain, err := goasm.Detect(t.Context())
	if err != nil {
		t.Logf("checking without the Go assembler: %v", err)
		return corpus.Environment{Oracle: nil, IncludeDirectories: nil}, false
	}
	oracle, err := goasm.StartOracle(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeoutCause(context.WithoutCancel(t.Context()), closeTimeout, errCloseTimeout)
		defer cancel()
		assert.NoError(t, oracle.Close(ctx))
	})
	scratch := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(scratch, "go_asm.h"), nil, 0o600))
	return corpus.Environment{Oracle: oracle, IncludeDirectories: []string{scratch, filepath.Join(toolchain.GOROOT, "pkg", "include")}}, true
}

func TestCreateNumbersAfterTheHighestSnippet(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	spec := Spec{Description: "A return parses.", GOARCH: "amd64", Origin: "test", KnownBug: ""}
	first, err := Create(root, "parse_amd64_return", spec, []byte("\tRET\n"))
	require.NoError(t, err)
	assert.Equal(t, "0001_parse_amd64_return", first)
	require.NoError(t, os.Rename(filepath.Join(root, first), filepath.Join(root, "0040_parse_amd64_return")))
	second, err := Create(root, "parse_amd64_nop", spec, []byte("\tNOP\n"))
	require.NoError(t, err)
	assert.Equal(t, "0041_parse_amd64_nop", second)

	loaded, err := Load(root)
	require.NoError(t, err)
	require.Len(t, loaded, 2)
	assert.Equal(t, spec, loaded[1].Spec)
	assert.Equal(t, "\tNOP\n", string(loaded[1].Input))
	assert.Nil(t, loaded[1].Expected)
}

func TestCreateRejectsABadSlugOrSpec(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	spec := Spec{Description: "d", GOARCH: "amd64", Origin: "o", KnownBug: ""}
	for _, slug := range []string{"", "Upper_case", "trailing_", "has space", "../escape"} {
		_, err := Create(root, slug, spec, nil)
		require.ErrorIs(t, err, ErrInvalidSnippet, slug)
	}
	_, err := Create(root, "parse_amd64_return", Spec{Description: "", GOARCH: "amd64", Origin: "", KnownBug: ""}, nil)
	require.ErrorIs(t, err, ErrInvalidSnippet)
	_, err = Create(root, "parse_vax_return", Spec{Description: "d", GOARCH: "vax", Origin: "o", KnownBug: ""}, nil)
	require.ErrorIs(t, err, ErrInvalidSnippet)
	assert.Contains(t, err.Error(), `"vax"`)
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	assert.Empty(t, entries, "a rejected snippet writes nothing")
}

func TestParseReadsOnlyBundledHeaders(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(directory, "local.h"), []byte("#define LOCAL 1\n"), 0o600))
	snippet := Snippet{
		Name:     "0001_case",
		Path:     filepath.Join(directory, inputName),
		Spec:     Spec{Description: "d", GOARCH: "amd64", Origin: "o", KnownBug: ""},
		Input:    nil,
		Expected: nil,
	}

	file, err := snippet.Parse(t.Context(), []byte("#include \"textflag.h\"\nTEXT ·f(SB), NOSPLIT, $0\n\tRET\n"))
	require.NoError(t, err)
	assert.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())

	file, err = snippet.Parse(t.Context(), []byte("#include \"local.h\"\n\tRET\n"))
	require.NoError(t, err)
	assert.True(t, file.Diagnostics.HasErrors(), "a header beside the snippet on the host is not read")
}

func TestWriteRecordsTheExpectedRendering(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	name, err := Create(root, "parse_amd64_return", Spec{Description: "d", GOARCH: "amd64", Origin: "o", KnownBug: ""}, []byte("\tRET\n"))
	require.NoError(t, err)
	require.NoError(t, Write(root, name, "rendering\n"))
	loaded, err := Load(root)
	require.NoError(t, err)
	assert.Equal(t, "rendering\n", string(loaded[0].Expected))
}
