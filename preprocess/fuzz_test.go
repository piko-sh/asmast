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

package preprocess_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"piko.sh/asmast/preprocess"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const fuzzMaximumBytes = 4096

func FuzzPreprocess(f *testing.F) {
	seeds := []string{
		"", "#define A 1\nA\n", "#define A(x) x+x\nA(A(1))\n", "#define A() A()\nA()\n",
		"#ifdef X\n#else\n#endif\n", "#define A a\\\nb\nA\n", "#include \"x.h\"\n", "#line 10 \"y.s\"\nB\n",
		"#define F(x) x\nF\n", "#ifdef\n", "#define\n", "# 3\n", "#undef A\n", "#define A(x,x) x\n",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzMaximumBytes {
			return
		}
		opener := preprocess.MapOpener{"x.h": []byte("#define FROM_HEADER 1\n")}
		result, err := preprocess.Run(t.Context(), source.NewFile("fuzz.s", data), preprocess.Options{Opener: opener, Defines: []string{"GOARCH_amd64"}, IncludeDirectories: nil, MaximumTokens: 1 << 16})
		require.NoError(t, err)
		require.NotEmpty(t, result.Tokens)
		require.Equal(t, token.EOF, result.Tokens[len(result.Tokens)-1].Kind, "token stream does not end with EOF")
		require.Equal(t, result.Fatal, result.Diagnostics.HasErrors(), "a run is fatal exactly when it reports an error")
	})
}
