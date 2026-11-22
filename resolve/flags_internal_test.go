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

package resolve

import (
	"bufio"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadTextFlagsReportsReadFailures(t *testing.T) {
	t.Parallel()

	_, err := loadTextFlags(func(string) ([]byte, error) { return nil, fs.ErrNotExist })
	require.ErrorIs(t, err, errTextFlags)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestLoadTextFlagsReportsScanFailures(t *testing.T) {
	t.Parallel()

	content := []byte("#define NOSPLIT 4\n" + strings.Repeat("x", bufio.MaxScanTokenSize+1) + "\n")
	_, err := loadTextFlags(func(string) ([]byte, error) { return content, nil })
	require.ErrorIs(t, err, errTextFlags)
	require.ErrorIs(t, err, bufio.ErrTooLong)
}

func TestLoadTextFlagsSortsByValueThenName(t *testing.T) {
	t.Parallel()

	content := []byte("#define B 2\n#define A 2\n#define C 1\n#define BAD x\n#define SHORT\n")
	flags, err := loadTextFlags(func(name string) ([]byte, error) {
		assert.Equal(t, "textflag.h", name)
		return content, nil
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"A": 2, "B": 2, "C": 1}, flags.byName)
	assert.Equal(t, []textFlagEntry{{name: "C", value: 1}, {name: "A", value: 2}, {name: "B", value: 2}}, flags.sorted)
}
