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

package goenv_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/goenv"
)

func TestArchitectureOf(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		file     string
		expected string
	}{
		{name: "arch suffix with directory", file: "x/asm_amd64.s", expected: "amd64"},
		{name: "os and arch suffix", file: "sys_linux_arm64.s", expected: "arm64"},
		{name: "test suffix stripped", file: "sys_amd64_test.s", expected: "amd64"},
		{name: "windows separators", file: "x\\y\\asm_ppc64le.s", expected: "ppc64le"},
		{name: "every architecture", file: "a_386.s", expected: "386"},
		{name: "mips64le", file: "a_mips64le.s", expected: "mips64le"},
		{name: "loong64", file: "a_loong64.s", expected: "loong64"},
		{name: "riscv64", file: "a_riscv64.s", expected: "riscv64"},
		{name: "s390x", file: "a_s390x.s", expected: "s390x"},
		{name: "wasm", file: "a_wasm.s", expected: "wasm"},
		{name: "mipsle", file: "a_mipsle.s", expected: "mipsle"},
		{name: "no suffix", file: "asm.s", expected: ""},
		{name: "os suffix only", file: "asm_linux.s", expected: ""},
		{name: "bare architecture name", file: "amd64.s", expected: ""},
		{name: "unknown architecture", file: "asm_vax.s", expected: ""},
		{name: "upper case is not an architecture", file: "asm_AMD64.s", expected: ""},
		{name: "no extension", file: "asm_arm", expected: ""},
		{name: "trailing slash", file: "asm_amd64.s/", expected: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, goenv.ArchitectureOf(testCase.file))
		})
	}
}
