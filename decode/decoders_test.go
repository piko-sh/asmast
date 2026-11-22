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

package decode_test

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/architectures"
	"piko.sh/asmast/decode"
	"piko.sh/asmast/resolve"
)

var (
	listingLine  = regexp.MustCompile(`^\t0x([0-9a-f]{4}) \d+ \(d\.s:(\d+)\)\t`)
	dumpLine     = regexp.MustCompile(`^\t0x([0-9a-f]{4}) ((?:[0-9a-f]{2} )+)`)
	sizeField    = regexp.MustCompile(` size=(\d+) `)
	rejectedLine = regexp.MustCompile(`d\.s:(\d+)`)
)

type roundTripResult struct {
	mismatches []string
	matched    int
	total      int
}

func assembled(t *testing.T, goarch string, lines []string) (map[int][]byte, []string) {
	t.Helper()
	kept := map[int]bool{}
	for index := range lines {
		kept[index] = true
	}
	var rejected []string
	for range 8 {
		output, failed := assemble(t, goarch, lines, kept)
		if !failed {
			return parseListing(t, output, lines, kept), rejected
		}
		bad := map[int]bool{}
		for text := range strings.SplitSeq(output, "\n") {
			match := rejectedLine.FindStringSubmatch(text)
			if match == nil || !strings.HasPrefix(text, "asm:") && !strings.HasPrefix(text, "d.s:") {
				continue
			}
			number, err := strconv.Atoi(match[1])
			require.NoError(t, err, text)
			if index := lineIndex(lines, kept, number); index >= 0 {
				bad[index] = true
			}
		}
		dropped := len(bad) > 0
		for index := range bad {
			kept[index] = false
			rejected = append(rejected, lines[index])
		}
		require.True(t, dropped, output)
	}
	require.Fail(t, "the assembler kept rejecting lines")
	return nil, nil
}

func lineIndex(lines []string, kept map[int]bool, number int) int {
	position := 1
	for index := range lines {
		if !kept[index] {
			continue
		}
		position++
		if position == number {
			return index
		}
	}
	return -1
}

func assemble(t *testing.T, goarch string, lines []string, kept map[int]bool) (string, bool) {
	t.Helper()
	directory := t.TempDir()
	var source strings.Builder
	source.WriteString("TEXT ·d(SB), 4, $0-0\n")
	for index, line := range lines {
		if kept[index] {
			source.WriteString(line + "\n")
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(directory, "d.s"), []byte(source.String()), 0o600))
	command := exec.CommandContext(t.Context(), "go", "tool", "asm", "-p", "x", "-S", "-o", filepath.Join(directory, "d.o"), "d.s")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOARCH="+goarch, "GOOS=linux")
	output, err := command.CombinedOutput()
	return string(output), err != nil
}

func parseListing(t *testing.T, output string, lines []string, kept map[int]bool) map[int][]byte {
	t.Helper()
	starts := map[int]int{}
	var code []byte
	for line := range strings.SplitSeq(output, "\n") {
		if match := listingLine.FindStringSubmatch(line); match != nil {
			offset, err := strconv.ParseInt(match[1], 16, 64)
			require.NoError(t, err, line)
			number, err := strconv.Atoi(match[2])
			require.NoError(t, err, line)
			if index := lineIndex(lines, kept, number); index >= 0 {
				starts[index] = int(offset)
			}
			continue
		}
		if match := dumpLine.FindStringSubmatch(line); match != nil {
			chunk, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(match[2]), " ", ""))
			require.NoError(t, err)
			code = append(code, chunk...)
		}
	}
	if match := sizeField.FindStringSubmatch(output); match != nil {
		if size, err := strconv.Atoi(match[1]); err == nil && size < len(code) {
			code = code[:size]
		}
	}
	out := map[int][]byte{}
	for index := range lines {
		start, found := starts[index]
		if !found {
			continue
		}
		end := len(code)
		for other := range lines {
			if next, ok := starts[other]; ok && next > start && next < end {
				end = next
			}
		}
		out[index] = code[start:min(end, len(code))]
	}
	return out
}

func roundTrip(t *testing.T, goarch, file string, source []byte) roundTripResult {
	var result roundTripResult
	t.Helper()
	parsed, err := asmast.ParseFile(t.Context(), file, source, asmast.WithGOARCH(goarch), asmast.WithTolerant())
	require.NoError(t, err)
	architecture, err := architectures.New(goarch)
	require.NoError(t, err)
	var lines []string
	var want [][]byte
	for _, function := range resolve.Resolve(parsed).Functions {
		runs, err := decode.Expand(t.Context(), function, architecture.Rules().Tables)
		require.NoError(t, err)
		for _, run := range runs {
			for _, decoded := range run.Decoded {
				if decoded.Err != nil || decoded.Instruction.Jump || decoded.Target >= 0 {
					continue
				}
				lines = append(lines, "\t"+decoded.Text)
				want = append(want, run.Bytes[decoded.Offset:decoded.Offset+decoded.Length])
			}
		}
	}
	got, rejected := assembled(t, goarch, lines)
	for _, line := range rejected {
		result.mismatches = append(result.mismatches, line+": the Go assembler rejects the decoder's spelling")
	}
	for index, original := range want {
		if _, assembledLine := got[index]; !assembledLine {
			continue
		}
		result.total++
		assembledBytes := got[index]
		if bytes.HasPrefix(assembledBytes, original) && len(bytes.Trim(assembledBytes[len(original):], "\x00")) == 0 {
			assembledBytes = assembledBytes[:len(original)]
		}
		if bytes.Equal(assembledBytes, original) {
			result.matched++
			continue
		}
		result.mismatches = append(result.mismatches, lines[index]+": "+hex.EncodeToString(original)+" != "+hex.EncodeToString(got[index]))
	}
	return result
}

func TestDecodedInstructionsReassembleToTheirBytes(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the Go assembler")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	t.Parallel()

	goat, err := os.ReadFile(filepath.Join("testdata", "goat_arm64.s"))
	require.NoError(t, err)
	goatResult := roundTrip(t, "arm64", "goat_arm64.s", goat)
	t.Logf("arm64: %d of %d reassemble to their bytes; mismatches: %v", goatResult.matched, goatResult.total, goatResult.mismatches)
	assert.Greater(t, goatResult.total, 150)
	assert.GreaterOrEqual(t, goatResult.matched*100, goatResult.total*95, "at least 95%% of GoAT's words round-trip: %v", goatResult.mismatches)
	for _, mismatch := range goatResult.mismatches {
		assert.NotContains(t, mismatch, "RSP", "every stack-pointer instruction round-trips")
	}

	neon, err := os.ReadFile(filepath.Join("testdata", "goat_neon_arm64.s"))
	require.NoError(t, err)
	neonResult := roundTrip(t, "arm64", "goat_neon_arm64.s", neon)
	t.Logf("arm64 NEON: %d of %d reassemble to their bytes; mismatches: %v", neonResult.matched, neonResult.total, neonResult.mismatches)
	assert.Equal(t, neonResult.total, neonResult.matched, "%v", neonResult.mismatches)

	const amd64 = `TEXT ·f(SB), $0-0
	BYTE $0x48; BYTE $0x83; BYTE $0xEC; BYTE $0x10
	BYTE $0x48; BYTE $0x89; BYTE $0x04; BYTE $0x24
	BYTE $0x48; BYTE $0x8B; BYTE $0x0C; BYTE $0x24
	BYTE $0x48; BYTE $0x01; BYTE $0xC8
	BYTE $0x48; BYTE $0x83; BYTE $0xC4; BYTE $0x10
	BYTE $0xC5; BYTE $0xFC; BYTE $0x58; BYTE $0xC1
	BYTE $0x0F; BYTE $0xB6; BYTE $0x02
	BYTE $0x4C; BYTE $0x0F; BYTE $0x49; BYTE $0xC8
	BYTE $0x41; BYTE $0x0F; BYTE $0x97; BYTE $0xC1
	BYTE $0xF3; BYTE $0x0F; BYTE $0x6F; BYTE $0x02
	BYTE $0xF3; BYTE $0x48; BYTE $0x0F; BYTE $0xBC; BYTE $0xF0
	BYTE $0x48; BYTE $0x63; BYTE $0xC1
	BYTE $0x66; BYTE $0x0F; BYTE $0x76; BYTE $0xC0
	BYTE $0x66; BYTE $0x0F; BYTE $0x61; BYTE $0xCD
	BYTE $0xF2; BYTE $0x0F; BYTE $0x10; BYTE $0x06
	BYTE $0x66; BYTE $0x0F; BYTE $0x62; BYTE $0xC1
	BYTE $0x66; BYTE $0x0F; BYTE $0xFE; BYTE $0xC1
	QUAD $0xfffe88ba213a0f66; WORD $0x10ff
	QUAD $0xfffffe04b2100ff3
	BYTE $0xC3
`
	amd64Result := roundTrip(t, "amd64", "f_amd64.s", []byte(amd64))
	t.Logf("amd64: %d of %d; mismatches: %v", amd64Result.matched, amd64Result.total, amd64Result.mismatches)
	assert.Equal(t, amd64Result.total, amd64Result.matched, "%v", amd64Result.mismatches)
}

func TestBranchTargetsOnEveryArchitecture(t *testing.T) {
	t.Parallel()

	cases := []struct {
		goarch, source string
	}{
		{"loong64", "TEXT ·f(SB), $0-0\n\tWORD $0x50000800\n\tWORD $0x00000000\n\tWORD $0x4c000020\n"},
		{"ppc64le", "TEXT ·f(SB), $0-0\n\tWORD $0x48000008\n\tWORD $0x00000000\n\tWORD $0x4e800020\n"},
		{"riscv64", "TEXT ·f(SB), $0-0\n\tWORD $0x0080006f\n\tWORD $0x00000000\n\tWORD $0x00008067\n"},
		{"s390x", "TEXT ·f(SB), $0-0\n\tWORD $0xa7f40004\n\tWORD $0x00000000\n\tWORD $0x07fe0000\n"},
	}
	for _, testCase := range cases {
		runs := expand(t, testCase.goarch, testCase.source)
		require.Len(t, runs, 1, testCase.goarch)
		require.NotEmpty(t, runs[0].Decoded, testCase.goarch)
		first := runs[0].Decoded[0]
		require.NoError(t, first.Err, testCase.goarch)
		assert.Equal(t, 8, first.Target, "%s: %s jumps 8 bytes ahead", testCase.goarch, first.Text)
		assert.False(t, first.External, testCase.goarch)
	}
}
