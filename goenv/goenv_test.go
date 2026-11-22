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
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/goenv"
)

func contextWith(goos, goarch string, configure func(*goenv.Context)) goenv.Context {
	context := goenv.Default(goos, goarch)
	if configure != nil {
		configure(&context)
	}
	return context
}

func architectureTags(context goenv.Context) []string {
	var tags []string
	for _, tag := range context.ToolTags() {
		if !strings.HasPrefix(tag, "goexperiment.") {
			tags = append(tags, tag)
		}
	}
	return tags
}

func TestDefault(t *testing.T) {
	t.Parallel()

	expected := goenv.Context{
		GOOS:         "linux",
		GOARCH:       "riscv64",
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
	assert.Equal(t, expected, goenv.Default("linux", "riscv64"))
}

func TestAssemblerDefines(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		context  goenv.Context
		path     string
		expected []string
	}{
		{name: "amd64 default", context: goenv.Default("linux", "amd64"), path: "example.com/p", expected: []string{"GOOS_linux", "GOARCH_amd64", "GOAMD64_v1"}},
		{name: "amd64 v3", context: contextWith("linux", "amd64", func(context *goenv.Context) { context.GOAMD64 = "v3" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_amd64", "GOAMD64_v3"}},
		{name: "386 default", context: goenv.Default("linux", "386"), path: "p", expected: []string{"GOOS_linux", "GOARCH_386", "GO386_sse2"}},
		{name: "386 softfloat", context: contextWith("linux", "386", func(context *goenv.Context) { context.GO386 = "softfloat" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_386", "GO386_softfloat"}},
		{name: "arm default is cumulative", context: goenv.Default("linux", "arm"), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm", "GOARM_7", "GOARM_6", "GOARM_5"}},
		{name: "arm 6 softfloat", context: contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "6,softfloat" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm", "GOARM_6", "GOARM_5"}},
		{name: "arm 5", context: contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "5" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm", "GOARM_5"}},
		{name: "mips default", context: goenv.Default("linux", "mips"), path: "p", expected: []string{"GOOS_linux", "GOARCH_mips", "GOMIPS_hardfloat"}},
		{name: "mipsle softfloat", context: contextWith("linux", "mipsle", func(context *goenv.Context) { context.GOMIPS = "softfloat" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_mipsle", "GOMIPS_softfloat"}},
		{name: "mips64le default", context: goenv.Default("linux", "mips64le"), path: "p", expected: []string{"GOOS_linux", "GOARCH_mips64le", "GOMIPS64_hardfloat"}},
		{name: "ppc64 default", context: goenv.Default("linux", "ppc64"), path: "p", expected: []string{"GOOS_linux", "GOARCH_ppc64", "GOPPC64_power8"}},
		{name: "ppc64 power9", context: contextWith("linux", "ppc64le", func(context *goenv.Context) { context.GOPPC64 = "power9" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_ppc64le", "GOPPC64_power9", "GOPPC64_power8"}},
		{name: "ppc64 power10", context: contextWith("linux", "ppc64le", func(context *goenv.Context) { context.GOPPC64 = "power10" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_ppc64le", "GOPPC64_power10", "GOPPC64_power9", "GOPPC64_power8"}},
		{name: "riscv64 default", context: goenv.Default("linux", "riscv64"), path: "p", expected: []string{"GOOS_linux", "GOARCH_riscv64", "GORISCV64_rva20u64"}},
		{name: "riscv64 rva23", context: contextWith("linux", "riscv64", func(context *goenv.Context) { context.GORISCV64 = "rva23u64" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_riscv64", "GORISCV64_rva23u64"}},
		{name: "arm64 v8.1 has lse", context: contextWith("darwin", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.1" }), path: "p", expected: []string{"GOOS_darwin", "GOARCH_arm64", "GOARM64_LSE"}},
		{name: "arm64 explicit lse", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.0,lse" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm64", "GOARM64_LSE"}},
		{name: "arm64 v9 has lse", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v9.0" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm64", "GOARM64_LSE"}},
		{name: "arm64 malformed version", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm64"}},
		{name: "arm64 malformed minor", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.x" }), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm64"}},
		{name: "arm64 no lse", context: goenv.Default("linux", "arm64"), path: "p", expected: []string{"GOOS_linux", "GOARCH_arm64"}},
		{name: "s390x has no settings", context: goenv.Default("linux", "s390x"), path: "p", expected: []string{"GOOS_linux", "GOARCH_s390x"}},
		{name: "wasm", context: goenv.Default("js", "wasm"), path: "p", expected: []string{"GOOS_js", "GOARCH_wasm"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, testCase.context.AssemblerDefines(testCase.path, false))
		})
	}
}

func TestRuntimeGetsExperimentMacros(t *testing.T) {
	t.Parallel()

	context := goenv.Default("linux", "amd64")
	defines := context.AssemblerDefines("runtime", false)
	assert.Equal(t, []string{"GOOS_linux", "GOARCH_amd64", "GOAMD64_v1"}, defines[:3])
	var experiments []string
	for _, experiment := range context.Experiments() {
		experiments = append(experiments, "GOEXPERIMENT_"+experiment)
	}
	assert.Equal(t, experiments, defines[3:])
	assert.Contains(t, defines, "GOEXPERIMENT_regabiargs")
	assert.True(t, goenv.AllowsABISelectors("runtime"))
	assert.False(t, goenv.AllowsABISelectors("example.com/p"))
}

func TestSharedRuntimeOn386(t *testing.T) {
	t.Parallel()

	context := goenv.Default("linux", "386")
	defines := context.AssemblerDefines("runtime", true)
	assert.Equal(t, []string{"GOOS_linux", "GOARCH_386", "GOBUILDMODE_shared=1", "GO386_sse2"}, defines[:4])
	assert.NotContains(t, context.AssemblerDefines("runtime", false), "GOBUILDMODE_shared=1")
	assert.NotContains(t, context.AssemblerDefines("example.com/p", true), "GOBUILDMODE_shared=1")
	assert.NotContains(t, goenv.Default("linux", "amd64").AssemblerDefines("runtime", true), "GOBUILDMODE_shared=1")
}

func TestExperiments(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		goarch     string
		experiment string
		present    []string
		absent     []string
	}{
		{name: "defaults include regabi on amd64", goarch: "amd64", experiment: "", present: []string{"regabiwrappers", "regabiargs", "greenteagc"}, absent: nil},
		{name: "enable and disable", goarch: "amd64", experiment: "nogreenteagc,simd", present: []string{"simd"}, absent: []string{"greenteagc"}},
		{name: "regabi is forced on amd64", goarch: "amd64", experiment: "noregabi", present: []string{"regabiargs", "regabiwrappers"}, absent: nil},
		{name: "regabi stays disabled on 386", goarch: "386", experiment: "regabi", present: nil, absent: []string{"regabiargs", "regabiwrappers"}},
		{name: "386 has no regabi by default", goarch: "386", experiment: "", present: []string{"greenteagc"}, absent: []string{"regabiargs", "regabiwrappers"}},
		{name: "spaces and empty entries are ignored", goarch: "386", experiment: " simd ,, ", present: []string{"simd", "greenteagc"}, absent: []string{""}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			context := contextWith("linux", testCase.goarch, func(context *goenv.Context) { context.GOEXPERIMENT = testCase.experiment })
			experiments := context.Experiments()
			assert.True(t, slices.IsSorted(experiments))
			for _, name := range testCase.present {
				assert.Contains(t, experiments, name)
			}
			for _, name := range testCase.absent {
				assert.NotContains(t, experiments, name)
			}
		})
	}
}

func TestExperimentsNone(t *testing.T) {
	t.Parallel()

	none386 := contextWith("linux", "386", func(context *goenv.Context) { context.GOEXPERIMENT = "none" })
	assert.Empty(t, none386.Experiments())

	noneAMD64 := contextWith("linux", "amd64", func(context *goenv.Context) { context.GOEXPERIMENT = "none,simd" })
	assert.Equal(t, []string{"regabiargs", "regabiwrappers", "simd"}, noneAMD64.Experiments())

	unknown := goenv.Default("plan9", "vax")
	assert.Empty(t, unknown.Experiments())
}

func TestToolTags(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		context  goenv.Context
		expected []string
	}{
		{name: "386 default", context: goenv.Default("linux", "386"), expected: []string{"386.sse2"}},
		{name: "amd64 default", context: goenv.Default("linux", "amd64"), expected: []string{"amd64.v1"}},
		{name: "amd64 v3", context: contextWith("linux", "amd64", func(context *goenv.Context) { context.GOAMD64 = "v3" }), expected: []string{"amd64.v1", "amd64.v2", "amd64.v3"}},
		{name: "amd64 malformed", context: contextWith("linux", "amd64", func(context *goenv.Context) { context.GOAMD64 = "fast" }), expected: nil},
		{name: "arm default", context: goenv.Default("linux", "arm"), expected: []string{"arm.5", "arm.6", "arm.7"}},
		{name: "arm 6 softfloat", context: contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "6,softfloat" }), expected: []string{"arm.5", "arm.6"}},
		{name: "arm 5", context: contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "5" }), expected: []string{"arm.5"}},
		{name: "arm64 default", context: goenv.Default("linux", "arm64"), expected: []string{"arm64.v8.0"}},
		{name: "arm64 v8.2 lse", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.2,lse" }), expected: []string{"arm64.v8.0", "arm64.v8.1", "arm64.v8.2"}},
		{
			name:     "arm64 v9.1 implies v8.6",
			context:  contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v9.1" }),
			expected: []string{"arm64.v9.0", "arm64.v9.1", "arm64.v8.0", "arm64.v8.1", "arm64.v8.2", "arm64.v8.3", "arm64.v8.4", "arm64.v8.5", "arm64.v8.6"},
		},
		{
			name:    "arm64 v9.5 caps at v8.9",
			context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v9.5" }),
			expected: []string{
				"arm64.v9.0", "arm64.v9.1", "arm64.v9.2", "arm64.v9.3", "arm64.v9.4", "arm64.v9.5",
				"arm64.v8.0", "arm64.v8.1", "arm64.v8.2", "arm64.v8.3", "arm64.v8.4", "arm64.v8.5", "arm64.v8.6", "arm64.v8.7", "arm64.v8.8", "arm64.v8.9",
			},
		},
		{name: "arm64 malformed", context: contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "nine" }), expected: nil},
		{name: "mips default", context: goenv.Default("linux", "mips"), expected: []string{"mips.hardfloat"}},
		{name: "mipsle softfloat", context: contextWith("linux", "mipsle", func(context *goenv.Context) { context.GOMIPS = "softfloat" }), expected: []string{"mipsle.softfloat"}},
		{name: "mips64 default", context: goenv.Default("linux", "mips64"), expected: []string{"mips64.hardfloat"}},
		{name: "mips64le softfloat", context: contextWith("linux", "mips64le", func(context *goenv.Context) { context.GOMIPS64 = "softfloat" }), expected: []string{"mips64le.softfloat"}},
		{name: "ppc64 default", context: goenv.Default("linux", "ppc64"), expected: []string{"ppc64.power8"}},
		{name: "ppc64le power10", context: contextWith("linux", "ppc64le", func(context *goenv.Context) { context.GOPPC64 = "power10" }), expected: []string{"ppc64le.power8", "ppc64le.power9", "ppc64le.power10"}},
		{name: "riscv64 default", context: goenv.Default("linux", "riscv64"), expected: []string{"riscv64.rva20u64"}},
		{name: "riscv64 rva22", context: contextWith("linux", "riscv64", func(context *goenv.Context) { context.GORISCV64 = "rva22u64" }), expected: []string{"riscv64.rva20u64", "riscv64.rva22u64"}},
		{name: "riscv64 rva23", context: contextWith("linux", "riscv64", func(context *goenv.Context) { context.GORISCV64 = "rva23u64" }), expected: []string{"riscv64.rva20u64", "riscv64.rva22u64", "riscv64.rva23u64"}},
		{name: "wasm", context: goenv.Default("js", "wasm"), expected: []string{"wasm.satconv", "wasm.signext"}},
		{name: "s390x", context: goenv.Default("linux", "s390x"), expected: nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.expected, architectureTags(testCase.context))
		})
	}
}

func TestToolTagsListExperimentsFirst(t *testing.T) {
	t.Parallel()

	context := goenv.Default("linux", "amd64")
	tags := context.ToolTags()
	experiments := context.Experiments()
	for index, experiment := range experiments {
		assert.Equal(t, "goexperiment."+experiment, tags[index])
	}
	assert.Equal(t, []string{"amd64.v1"}, tags[len(experiments):])
}

func TestPlatforms(t *testing.T) {
	t.Parallel()

	platforms := goenv.Platforms()
	assert.True(t, slices.IsSorted(platforms))
	assert.Contains(t, platforms, "linux/amd64")
	assert.Contains(t, platforms, "js/wasm")
	assert.Contains(t, platforms, "darwin/arm64")
	for _, platform := range platforms {
		goos, goarch, found := strings.Cut(platform, "/")
		assert.True(t, found, platform)
		assert.NotEmpty(t, goos, platform)
		assert.NotEmpty(t, goarch, platform)
	}
	assert.True(t, strings.HasPrefix(goenv.GoVersion, "go1."), goenv.GoVersion)
}

func TestToolTagsBoundedAndContextValidate(t *testing.T) {
	t.Parallel()

	hugeAMD64 := contextWith("linux", "amd64", func(context *goenv.Context) { context.GOAMD64 = "v999999999" })
	assert.Equal(t, []string{"amd64.v1", "amd64.v2", "amd64.v3", "amd64.v4"}, architectureTags(hugeAMD64))

	hugePPC := contextWith("linux", "ppc64le", func(context *goenv.Context) { context.GOPPC64 = "power999999999" })
	assert.Equal(t, []string{"ppc64le.power8", "ppc64le.power9", "ppc64le.power10"}, architectureTags(hugePPC))

	hugeARM64 := contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.999999999" })
	assert.Empty(t, architectureTags(hugeARM64))

	assert.NoError(t, goenv.Default("linux", "amd64").Validate())
	badAMD64 := contextWith("linux", "amd64", func(context *goenv.Context) { context.GOAMD64 = "v1=2" })
	assert.ErrorIs(t, badAMD64.Validate(), goenv.ErrInvalidContext)

	badExperiment := contextWith("linux", "amd64", func(context *goenv.Context) { context.GOEXPERIMENT = "foo=bar" })
	assert.ErrorIs(t, badExperiment.Validate(), goenv.ErrInvalidContext)
}

func TestValidateSettingGrammar(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		configure func(*goenv.Context)
		name      string
		message   string
	}{
		{name: "GOARM 5", configure: func(context *goenv.Context) { context.GOARM = "5" }, message: ""},
		{name: "GOARM 6 softfloat", configure: func(context *goenv.Context) { context.GOARM = "6,softfloat" }, message: ""},
		{name: "GOARM 7 hardfloat", configure: func(context *goenv.Context) { context.GOARM = "7,hardfloat" }, message: ""},
		{name: "GOARM 8", configure: func(context *goenv.Context) { context.GOARM = "8" }, message: "GOARM"},
		{name: "GOARM containing 7", configure: func(context *goenv.Context) { context.GOARM = "17" }, message: "GOARM"},
		{name: "GOARM unknown float mode", configure: func(context *goenv.Context) { context.GOARM = "7,fastfloat" }, message: "GOARM"},
		{name: "GOARM64 v8.0", configure: func(context *goenv.Context) { context.GOARM64 = "v8.0" }, message: ""},
		{name: "GOARM64 v9.5 with options", configure: func(context *goenv.Context) { context.GOARM64 = "v9.5,crypto,lse" }, message: ""},
		{name: "GOARM64 v9.6", configure: func(context *goenv.Context) { context.GOARM64 = "v9.6" }, message: "GOARM64"},
		{name: "GOARM64 v10.0", configure: func(context *goenv.Context) { context.GOARM64 = "v10.0" }, message: "GOARM64"},
		{name: "GOARM64 unknown option", configure: func(context *goenv.Context) { context.GOARM64 = "v8.0,sve" }, message: "GOARM64"},
		{name: "GOARM64 without v", configure: func(context *goenv.Context) { context.GOARM64 = "8.0" }, message: "GOARM64"},
		{name: "known experiments", configure: func(context *goenv.Context) { context.GOEXPERIMENT = "none, simd,noregabi,noarenas" }, message: ""},
		{name: "unknown experiment", configure: func(context *goenv.Context) { context.GOEXPERIMENT = "simd,warpdrive" }, message: `unknown GOEXPERIMENT "warpdrive"`},
		{name: "none cannot be negated", configure: func(context *goenv.Context) { context.GOEXPERIMENT = "nonone" }, message: "unknown GOEXPERIMENT"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := contextWith("linux", "arm", testCase.configure).Validate()
			if testCase.message == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, goenv.ErrInvalidContext)
			assert.ErrorContains(t, err, testCase.message)
		})
	}
}

func TestToolTagsFollowExactGOARMVersions(t *testing.T) {
	t.Parallel()

	containsSeven := contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "17" })
	assert.Equal(t, []string{"arm.5", "arm.6", "arm.7"}, architectureTags(containsSeven), "a malformed GOARM falls back to the default")

	five := contextWith("linux", "arm", func(context *goenv.Context) { context.GOARM = "5,hardfloat" })
	assert.Equal(t, []string{"arm.5"}, architectureTags(five))
	assert.Equal(t, []string{"GOOS_linux", "GOARCH_arm", "GOARM_5"}, five.AssemblerDefines("p", false))

	crypto := contextWith("linux", "arm64", func(context *goenv.Context) { context.GOARM64 = "v8.0,crypto" })
	assert.Equal(t, []string{"arm64.v8.0"}, architectureTags(crypto))
	assert.Equal(t, []string{"GOOS_linux", "GOARCH_arm64"}, crypto.AssemblerDefines("p", false))
}
