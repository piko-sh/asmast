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

package constraint

import (
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"piko.sh/asmast/goenv"
)

func TestFileInfo(t *testing.T) {
	t.Parallel()

	info := fileInfo{name: "a_amd64.s", size: 42}
	var asFileInfo fs.FileInfo = info

	assert.Equal(t, "a_amd64.s", asFileInfo.Name())
	assert.Equal(t, int64(42), asFileInfo.Size())
	assert.Equal(t, fs.FileMode(0), asFileInfo.Mode())
	assert.True(t, asFileInfo.Mode().IsRegular())
	assert.Equal(t, time.Time{}, asFileInfo.ModTime())
	assert.False(t, asFileInfo.IsDir())
	assert.Nil(t, asFileInfo.Sys())
}

func TestGoBuildContextCopiesTheConfiguration(t *testing.T) {
	t.Parallel()

	context := goenv.Default("darwin", "arm64")
	context.BuildTags = []string{"purego", "netgo"}
	context.GOARM64 = "v8.1"
	buildContext := goBuildContext(context)

	assert.Equal(t, "darwin", buildContext.GOOS)
	assert.Equal(t, "arm64", buildContext.GOARCH)
	assert.Equal(t, "gc", buildContext.Compiler)
	assert.False(t, buildContext.CgoEnabled)
	assert.Equal(t, "/", buildContext.Dir)
	assert.Equal(t, []string{"purego", "netgo"}, buildContext.BuildTags)
	assert.Equal(t, context.ToolTags(), buildContext.ToolTags)
	assert.Contains(t, buildContext.ToolTags, "arm64.v8.1")
	assert.Contains(t, buildContext.ReleaseTags, "go1.27")
	assert.Empty(t, buildContext.GOROOT)
	assert.Empty(t, buildContext.GOPATH)
	assert.False(t, buildContext.UseAllFiles)

	buildContext.BuildTags[0] = "changed"
	assert.Equal(t, "purego", context.BuildTags[0], "the build tags are copied")
}
