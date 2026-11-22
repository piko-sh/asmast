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

package asmast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/goenv"
)

type corpusFile struct {
	name    string
	goarch  string
	content []byte
}

func gorootCorpus(b *testing.B) ([]corpusFile, int) {
	b.Helper()
	output, err := exec.CommandContext(b.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		b.Skip("no go command")
	}
	root := filepath.Join(strings.TrimSpace(string(output)), "src")
	var files []corpusFile
	total := 0
	walkError := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkError error) error {
		if walkError != nil || entry.IsDir() || !strings.HasSuffix(path, ".s") || strings.Contains(path, "testdata") {
			return walkError
		}
		goarch := goenv.ArchitectureOf(path)
		if goarch == "" {
			return nil
		}
		content, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		files = append(files, corpusFile{name: path, goarch: goarch, content: content})
		total += len(content)
		return nil
	})
	if walkError != nil || len(files) == 0 {
		b.Skip("no GOROOT sources")
	}
	return files, total
}

func BenchmarkParseGOROOT(b *testing.B) {
	files, total := gorootCorpus(b)
	b.SetBytes(int64(total))
	b.ReportAllocs()
	for b.Loop() {
		for _, file := range files {
			_, err := asmast.ParseFile(b.Context(), file.name, file.content, asmast.WithGOARCH(file.goarch))
			require.NoError(b, err, file.name)
		}
	}
	b.ReportMetric(float64(len(files)), "files/op")
}
