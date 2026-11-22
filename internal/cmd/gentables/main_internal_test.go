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

package main

import (
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast/goenv"
	"piko.sh/asmast/internal/goasm"
	"piko.sh/safedisk"
)

func sampleDump(goarch string, shared, bigEndian bool) goasm.ArchDump {
	return goasm.ArchDump{
		Instructions: map[string]goasm.DumpInstruction{
			"JMP": {Canonical: "JMP", Suffixes: nil, Jump: true},
			"ADD": {Canonical: "ADDU", Suffixes: []string{"W"}, Jump: false},
		},
		Registers:     map[string]int16{"R1": 33, "R0": 32},
		RegisterNames: map[string]string{"33": "R1", "32": "R0"},
		Prefixes:      map[string][]goasm.NumberRange{"R": {{First: 0, Last: 31, Register: 32}}},
		Special:       map[string]string{"SPECIAL": "S"},
		Constants:     map[string]int64{"REGSP": 61},
		GOARCH:        goarch,
		Family:        "MIPS",
		PtrSize:       4,
		Shared:        shared,
		BigEndian:     bigEndian,
	}
}

func collapse(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func readSandbox(t *testing.T, root string, mode safedisk.Mode) safedisk.Sandbox {
	t.Helper()
	sandbox, err := safedisk.NewSandbox(root, mode)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sandbox.Close()) })
	return sandbox
}

func TestKeyAndIdentifier(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		goarch     string
		key        string
		identifier string
		shared     bool
	}{
		{name: "plain", goarch: "amd64", shared: false, key: "amd64", identifier: "tablesAmd64"},
		{name: "shared", goarch: "amd64", shared: true, key: "amd64/shared", identifier: "tablesAmd64Shared"},
		{name: "digit first", goarch: "386", shared: false, key: "386", identifier: "tables386"},
		{name: "little endian mips", goarch: "mips64le", shared: true, key: "mips64le/shared", identifier: "tablesMips64leShared"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.key, key(testCase.goarch, testCase.shared))
			assert.Equal(t, testCase.identifier, identifier(testCase.goarch, testCase.shared))
		})
	}
}

func TestWriteTablesRejectsOutOfRangeRegisterNumber(t *testing.T) {
	t.Parallel()

	dump := sampleDump("mips", false, true)
	dump.RegisterNames["40000"] = "R40000"
	var builder strings.Builder
	err := writeTables(&builder, "go1.27.0", "tablesMips", dump)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "out of int16 range")
}

func TestSameTablesComparesOnlyTheTableContents(t *testing.T) {
	t.Parallel()

	base := sampleDump("mips", false, true)
	twin := sampleDump("mipsle", true, false)
	twin.PtrSize = 8
	twin.Family = "Other"
	assert.True(t, sameTables(base, twin), "name, byte order, shared flag, family and pointer size are ignored")

	mutations := map[string]func(*goasm.ArchDump){
		"instructions": func(dump *goasm.ArchDump) {
			dump.Instructions["NOP"] = goasm.DumpInstruction{Canonical: "NOP", Suffixes: nil, Jump: false}
		},
		"registers":      func(dump *goasm.ArchDump) { dump.Registers["R2"] = 34 },
		"register names": func(dump *goasm.ArchDump) { dump.RegisterNames["34"] = "R2" },
		"prefixes":       func(dump *goasm.ArchDump) { dump.Prefixes["F"] = nil },
		"special":        func(dump *goasm.ArchDump) { dump.Special["OTHER"] = "O" },
		"constants":      func(dump *goasm.ArchDump) { dump.Constants["REGZERO"] = 0 },
	}
	for name, mutate := range mutations {
		changed := sampleDump("mips", false, true)
		mutate(&changed)
		assert.False(t, sameTables(base, changed), name)
	}
}

func TestEndianTwin(t *testing.T) {
	t.Parallel()

	byKey := map[string]goasm.ArchDump{
		"mips":   sampleDump("mips", false, true),
		"mips64": sampleDump("mips64", false, true),
	}
	other := byKey["mips64"]
	other.PtrSize = 8
	byKey["mips64"] = other
	emitted := map[string]string{"mips": "tablesMips", "mips64": "tablesMips64"}

	assert.Equal(t, "tablesMips", endianTwin(sampleDump("mipsle", false, false), emitted, byKey))

	wide := sampleDump("mips64le", false, false)
	wide.PtrSize = 8
	assert.Equal(t, "tablesMips64", endianTwin(wide, emitted, byKey))

	assert.Empty(t, endianTwin(sampleDump("mipsle", true, false), emitted, byKey), "shared flag must match")

	family := sampleDump("mipsle", false, false)
	family.Family = "Other"
	assert.Empty(t, endianTwin(family, emitted, byKey), "family must match")

	different := sampleDump("mipsle", false, false)
	different.Registers["R9"] = 41
	assert.Empty(t, endianTwin(different, emitted, byKey), "tables must match")

	assert.Empty(t, endianTwin(sampleDump("mipsle", false, false), map[string]string{}, byKey))
}

func TestWriteTables(t *testing.T) {
	t.Parallel()

	var builder strings.Builder
	require.NoError(t, writeTables(&builder, "go1.27.0", "tablesMipsShared", sampleDump("mips", true, true)))
	expected := "// tablesMipsShared holds the mips tables for -shared and -dynlink.\n" +
		"var tablesMipsShared = &arch.Tables{\n" +
		"GOARCH: \"mips\",\nGoVersion: \"go1.27.0\",\nFamily: arch.FamilyMIPS,\nPointerSize: 4,\nBigEndian: true,\n" +
		"Instructions: map[string]arch.Instruction{\n" +
		"\"ADD\": {Canonical: \"ADDU\", Jump: false, Suffixes: []string{\"W\"}},\n" +
		"\"JMP\": {Canonical: \"JMP\", Jump: true},\n" +
		"},\nRegisters: map[string]int16{\n\"R0\": 32,\n\"R1\": 33,\n" +
		"},\nRegisterNames: map[int16]string{\n32: \"R0\",\n33: \"R1\",\n" +
		"},\nPrefixes: map[string][]arch.NumberRange{\n\"R\": {{First: 0, Last: 31, Register: 32},},\n" +
		"},\nSpecialOperands: map[string]string{\n\"SPECIAL\": \"S\",\n" +
		"},\nConstants: map[string]int64{\n\"REGSP\": 61,\n" +
		"},\n}\n\n"
	assert.Equal(t, expected, builder.String())

	var plain strings.Builder
	require.NoError(t, writeTables(&plain, "go1.27.0", "tablesMips", sampleDump("mips", false, true)))
	assert.True(t, strings.HasPrefix(plain.String(), "// tablesMips holds the mips tables.\n"), plain.String())
}

func TestWriteTablesRejectsRegisterNumber(t *testing.T) {
	t.Parallel()

	dump := sampleDump("mips", false, true)
	dump.RegisterNames["R3"] = "R3"
	var builder strings.Builder
	err := writeTables(&builder, "go1.27.0", "tablesMips", dump)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `register number "R3"`)
}

func TestFamilyFile(t *testing.T) {
	t.Parallel()

	sharedDifferent := sampleDump("mipsle", true, false)
	sharedDifferent.Registers["g"] = 62
	byKey := map[string]goasm.ArchDump{
		"mips":          sampleDump("mips", false, true),
		"mips/shared":   sampleDump("mips", true, true),
		"mipsle":        sampleDump("mipsle", false, false),
		"mipsle/shared": sharedDifferent,
	}
	current := family{directory: "asmast_arch_mips", goarches: []string{"mips", "mipsle"}}
	content, err := familyFile("go1.27.0", current, byKey)
	require.NoError(t, err)

	file, err := parser.ParseFile(token.NewFileSet(), "tables_gen.go", content, parser.ParseComments)
	require.NoError(t, err)
	assert.Equal(t, "asmast_arch_mips", file.Name.Name)

	source := string(content)
	assert.Contains(t, source, "Apache License, Version 2.0")
	assert.Contains(t, source, "// Code generated by asmast/internal/cmd/gentables from go1.27.0; DO NOT EDIT.\n")
	collapsed := collapse(source)
	assert.Contains(t, collapsed, "var tablesMips = &arch.Tables{")
	assert.Contains(t, collapsed, "// tablesMipsShared points to the same tables as tablesMips. var tablesMipsShared = tablesMips")
	assert.Contains(t, collapsed, `// tablesMipsle differs from tablesMips only in name and byte order. var tablesMipsle = variant(tablesMips, "mipsle", false)`)
	assert.Contains(t, collapsed, "// tablesMipsleShared holds the mipsle tables for -shared and -dynlink. var tablesMipsleShared = &arch.Tables{")
	assert.Contains(t, collapsed, `"g": 62,`)
	assert.Contains(t, collapsed, "func variant(base *arch.Tables, goarch string, bigEndian bool) *arch.Tables {")
	assert.Equal(t, 2, strings.Count(source, "&arch.Tables{"))
}

func TestFamilyFileErrors(t *testing.T) {
	t.Parallel()

	broken := sampleDump("mips", false, true)
	broken.RegisterNames["x"] = "X"
	_, err := familyFile("go1.27.0", family{directory: "asmast_arch_mips", goarches: []string{"mips"}}, map[string]goasm.ArchDump{"mips": broken})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "register number")

	_, err = familyFile("go1.27.0", family{directory: "asmast_arch_mips", goarches: []string{"mips"}}, map[string]goasm.ArchDump{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing dump")

	single, err := familyFile("go1.27.0", family{directory: "asmast_arch_single", goarches: []string{"mips"}}, map[string]goasm.ArchDump{
		"mips":        sampleDump("mips", false, true),
		"mips/shared": sampleDump("mips", true, true),
	})
	require.NoError(t, err)
	assert.NotContains(t, string(single), "func variant(")

	_, err = familyFile("go1.27.0", family{directory: "not a package", goarches: nil}, map[string]goasm.ArchDump{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "formatting generated source")
}

func TestEnvironmentFile(t *testing.T) {
	t.Parallel()

	dump := goasm.Dump{
		Version:       "go1.27.0",
		Architectures: nil,
		Experiments: []goasm.ExperimentDump{
			{GOOS: "linux", GOARCH: "arm64", Experiments: []string{"regabiargs"}},
			{GOOS: "darwin", GOARCH: "amd64", Experiments: []string{"regabiwrappers", "regabiargs"}},
		},
		Defaults:         map[string]string{"GOAMD64": "v1", "GO386": "sse2"},
		AllowABI:         []string{"runtime", "internal/bytealg"},
		KnownExperiments: []string{"simd", "arenas"},
	}
	content, err := environmentFile(dump)
	require.NoError(t, err)
	_, err = parser.ParseFile(token.NewFileSet(), "tables_gen.go", content, 0)
	require.NoError(t, err)

	collapsed := collapse(string(content))
	assert.Contains(t, collapsed, "package goenv")
	assert.Contains(t, collapsed, `const GoVersion = "go1.27.0"`)
	assert.Contains(t, collapsed, `var toolchainDefaults = map[string]string{ "GO386": "sse2", "GOAMD64": "v1", }`)
	assert.Contains(t, collapsed, `"darwin/amd64": []string{"regabiwrappers", "regabiargs"}, "linux/arm64": []string{"regabiargs"}, }`)
	assert.Contains(t, collapsed, `var knownExperiments = map[string]bool{ "arenas": true, "simd": true, }`)
	assert.Contains(t, collapsed, `var abiSelectorPackages = map[string]bool{ "internal/bytealg": true, "runtime": true, }`)

	dump.KnownExperiments = nil
	_, err = environmentFile(dump)
	require.ErrorIs(t, err, errNoExperiments)
}

func TestFormatSource(t *testing.T) {
	t.Parallel()

	formatted, err := formatSource("package x\nvar   y=1\n")
	require.NoError(t, err)
	assert.Equal(t, "package x\n\nvar y = 1\n", string(formatted))

	_, err = formatSource("package\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gentables: formatting generated source")
}

func TestReadHeaders(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	for _, header := range headers {
		require.NoError(t, os.WriteFile(filepath.Join(directory, header), []byte("// "+header+"\n"), 0o600))
	}
	outputs := map[string][]byte{}
	require.NoError(t, readHeaders(readSandbox(t, directory, safedisk.ModeReadOnly), outputs))
	assert.Len(t, outputs, len(headers))
	assert.Equal(t, "// textflag.h\n", string(outputs[filepath.Join("internal", "include", "goroot", "textflag.h")]))

	require.NoError(t, os.Remove(filepath.Join(directory, "funcdata.h")))
	err := readHeaders(readSandbox(t, directory, safedisk.ModeReadOnly), map[string][]byte{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gentables:")
}

func TestEmit(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	module := readSandbox(t, root, safedisk.ModeReadWrite)
	outputs := map[string][]byte{
		filepath.Join("one", "tables_gen.go"):    []byte("package one\n"),
		filepath.Join("two", "deep", "header.h"): []byte("#define X 1\n"),
	}

	err := emit(module, outputs, true)
	require.ErrorIs(t, err, errStale)
	assert.Contains(t, err.Error(), filepath.Join("one", "tables_gen.go")+", "+filepath.Join("two", "deep", "header.h"))

	require.NoError(t, emit(module, outputs, false))
	content, err := os.ReadFile(filepath.Join(root, "two", "deep", "header.h"))
	require.NoError(t, err)
	assert.Equal(t, "#define X 1\n", string(content))
	require.NoError(t, emit(module, outputs, true))

	changed := maps.Clone(outputs)
	changed[filepath.Join("one", "tables_gen.go")] = []byte("package one // changed\n")
	err = emit(module, changed, true)
	require.ErrorIs(t, err, errStale)
	assert.NotContains(t, err.Error(), "header.h")
}

func TestEmitErrors(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "file"), nil, 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "directory", "inner"), 0o750))
	module := readSandbox(t, root, safedisk.ModeReadWrite)

	err := emit(module, map[string][]byte{filepath.Join("file", "x.go"): nil}, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gentables:")

	err = emit(module, map[string][]byte{"directory": nil}, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gentables:")

	err = emit(module, map[string][]byte{"directory": nil}, true)
	require.Error(t, err)
	assert.NotErrorIs(t, err, errStale)
}

func TestIsCurrent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "present"), []byte("abc"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(root, "directory"), 0o750))
	module := readSandbox(t, root, safedisk.ModeReadOnly)

	current, err := isCurrent(module, "present", []byte("abc"))
	require.NoError(t, err)
	assert.True(t, current)

	current, err = isCurrent(module, "present", []byte("abd"))
	require.NoError(t, err)
	assert.False(t, current)

	current, err = isCurrent(module, "missing", []byte("abc"))
	require.NoError(t, err)
	assert.False(t, current)

	_, err = isCurrent(module, "directory", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gentables:")
}

func TestRunWritesAndValidates(t *testing.T) {
	if testing.Short() {
		t.Skip("gentables needs a Go toolchain build")
	}
	if _, err := goasm.Detect(t.Context()); err != nil {
		t.Skip(err)
	}
	t.Parallel()

	root := t.TempDir()
	err := run(t.Context(), root, true)
	require.ErrorIs(t, err, errStale)

	require.NoError(t, run(t.Context(), root, false))
	for _, current := range families {
		_, statError := os.Stat(filepath.Join(root, current.directory, "tables_gen.go"))
		require.NoError(t, statError, current.directory)
	}
	environment, err := os.ReadFile(filepath.Join(root, "goenv", "tables_gen.go"))
	require.NoError(t, err)
	assert.Contains(t, string(environment), "const GoVersion = ")
	_, err = os.Stat(filepath.Join(root, "internal", "include", "goroot", "textflag.h"))
	require.NoError(t, err)

	require.NoError(t, run(t.Context(), root, true))

	require.NoError(t, os.WriteFile(filepath.Join(root, "goenv", "tables_gen.go"), []byte("package goenv\n"), 0o600))
	err = run(t.Context(), root, true)
	require.ErrorIs(t, err, errStale)
	assert.Contains(t, err.Error(), filepath.Join("goenv", "tables_gen.go"))
}

func TestGeneratedFilesAreFresh(t *testing.T) {
	if testing.Short() {
		t.Skip("gentables needs a Go toolchain build")
	}
	t.Parallel()

	toolchain, err := goasm.Detect(t.Context())
	if err != nil {
		t.Skip(err)
	}
	if toolchain.Version != goenv.GoVersion {
		t.Skipf("the tables were generated by %s, not %s; make generate-validate checks them on that toolchain", goenv.GoVersion, toolchain.Version)
	}
	require.NoError(t, run(t.Context(), filepath.Join("..", "..", ".."), true))
}
