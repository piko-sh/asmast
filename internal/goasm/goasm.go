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

package goasm

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	// wrapFormat wraps a cause in one of the package's sentinel errors.
	wrapFormat = "%w: %w"

	// detectTimeout bounds `go env`.
	detectTimeout = 2 * time.Minute

	// filePermissions is used for written files.
	filePermissions = 0o600

	// directoryPermissions is used for created cache directories.
	directoryPermissions = 0o700

	// cacheKeyLength is the number of hex digits of the build cache key.
	cacheKeyLength = 16

	// stderrTailBytes caps the standard error kept from a subprocess for its error message.
	stderrTailBytes = 8 << 10
)

var (
	// errNoToolchain is returned when no usable Go toolchain source tree is found.
	errNoToolchain = errors.New("goasm: no Go toolchain source tree")

	// errDetectTimeout is the cause when `go env` takes too long.
	errDetectTimeout = errors.New("goasm: go env timed out")

	// errBuild is returned when an overlay program fails to build.
	errBuild = errors.New("goasm: overlay build failed")

	// buildSlot holds one token while an overlay build runs, serialising builds within the
	// process while letting a waiting caller give up when its ctx ends.
	buildSlot = make(chan struct{}, 1)

	// templates holds the overlay source files compiled against the toolchain.
	//
	//go:embed templates/*.txt
	templates embed.FS
)

// Toolchain describes the Go toolchain whose cmd/asm is used.
type Toolchain struct {
	// GoCommand is the path of the go command.
	GoCommand string

	// GOROOT is the toolchain's root directory.
	GOROOT string

	// Version is the toolchain's version, such as go1.27.0.
	Version string
}

var (
	// detectMutex guards detected.
	detectMutex sync.Mutex

	// detected is the cached toolchain, set once detection succeeds.
	detected *Toolchain

	// fallbackCacheOnce creates the fallback cache at most once.
	fallbackCacheOnce sync.Once

	// fallbackCacheDirectory holds the temporary cache path. The cache survives process exit
	// so an oracle can restart from the cached binary.
	fallbackCacheDirectory string

	// fallbackCacheError holds any error creating fallbackCacheDirectory.
	fallbackCacheError error
)

// build compiles an overlay program and returns the path of the binary. Builds are cached
// in the user cache directory, keyed by toolchain version and template content.
//
// Takes name (string) which names the program.
// Takes files ([]overlayFile) which lists the overlay files.
// Takes mainPackage (string) which is the import path of the main package.
//
// Returns string which is the binary path.
// Returns error when the build fails.
func (t Toolchain) build(ctx context.Context, name string, files []overlayFile, mainPackage string) (string, error) {
	key, contents, err := t.overlayKey(files)
	if err != nil {
		return "", err
	}
	select {
	case buildSlot <- struct{}{}:
	case <-ctx.Done():
		return "", fmt.Errorf(wrapFormat, errBuild, context.Cause(ctx))
	}
	defer func() { <-buildSlot }()
	cacheDirectory, err := resolveCacheDirectory()
	if err != nil {
		return "", fmt.Errorf(wrapFormat, errBuild, err)
	}
	directory := filepath.Join(cacheDirectory, "asmast", name+"-"+sanitiseName(t.Version)+"-"+key)
	binaryName := name
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binary := filepath.Join(directory, binaryName)
	if _, statError := os.Stat(binary); statError == nil {
		return binary, nil
	}
	if err := t.compileOverlay(ctx, directory, binary, binaryName, files, contents, mainPackage); err != nil {
		return "", err
	}
	return binary, nil
}

// overlayKey reads the embedded templates and computes the cache key.
//
// Takes files ([]overlayFile) which lists the overlay files.
//
// Returns string which is the hex cache key.
// Returns [][]byte which holds the template contents.
// Returns error when a template cannot be read.
func (t Toolchain) overlayKey(files []overlayFile) (string, [][]byte, error) {
	hash := sha256.New()
	_, _ = hash.Write([]byte(t.Version + "\x00" + t.GOROOT + "\x00" + runtime.GOOS + "\x00" + runtime.GOARCH + "\x00"))
	contents := make([][]byte, len(files))
	for index, file := range files {
		content, err := templates.ReadFile("templates/" + file.template)
		if err != nil {
			return "", nil, fmt.Errorf(wrapFormat, errBuild, err)
		}
		contents[index] = content
		_, _ = hash.Write([]byte(file.target + "\x00"))
		_, _ = hash.Write(content)
		_, _ = hash.Write([]byte("\x00"))
	}
	return hex.EncodeToString(hash.Sum(nil))[:cacheKeyLength], contents, nil
}

// compileOverlay builds an overlay binary inside a temporary work directory and moves it
// atomically into place.
//
// Takes directory (string) which holds the cached binary.
// Takes binary (string) which is the destination path.
// Takes binaryName (string) which names the executable.
// Takes files ([]overlayFile) which lists the overlay files.
// Takes contents ([][]byte) which holds each file's content.
// Takes mainPackage (string) which is the import path of the main package.
//
// Returns error when compilation, renaming or removing the temporary files fails.
func (t Toolchain) compileOverlay(
	ctx context.Context,
	directory, binary, binaryName string,
	files []overlayFile,
	contents [][]byte,
	mainPackage string,
) (err error) {
	if err := os.MkdirAll(directory, directoryPermissions); err != nil {
		return fmt.Errorf(wrapFormat, errBuild, err)
	}
	workDirectory, err := os.MkdirTemp(directory, "build-*")
	if err != nil {
		return fmt.Errorf(wrapFormat, errBuild, err)
	}
	defer func() {
		if removeError := os.RemoveAll(workDirectory); removeError != nil {
			err = errors.Join(err, fmt.Errorf(wrapFormat, errBuild, removeError))
		}
	}()
	overlayPath, err := t.writeOverlay(workDirectory, files, contents)
	if err != nil {
		return err
	}
	temporaryFile, err := os.CreateTemp(directory, binaryName+".*.tmp")
	if err != nil {
		return fmt.Errorf(wrapFormat, errBuild, err)
	}
	temporary := temporaryFile.Name()
	renamed := false
	defer func() {
		if renamed {
			return
		}
		if removeError := os.Remove(temporary); removeError != nil && !errors.Is(removeError, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf(wrapFormat, errBuild, removeError))
		}
	}()
	if err := temporaryFile.Close(); err != nil {
		return fmt.Errorf(wrapFormat, errBuild, err)
	}
	command := Command(ctx, t.GoCommand, "build", "-buildvcs=false", "-overlay="+overlayPath, "-o", temporary, mainPackage)
	command.Dir = workDirectory
	stderr := NewTail(stderrTailBytes)
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%w: %w: %s", errBuild, err, stderr)
	}
	if err := os.Rename(temporary, binary); err != nil {
		return fmt.Errorf(wrapFormat, errBuild, err)
	}
	renamed = true
	return nil
}

// writeOverlay writes the overlay files and the overlay JSON into a build directory.
//
// Takes directory (string) which is the build directory.
// Takes files ([]overlayFile) which lists the overlay files.
// Takes contents ([][]byte) which holds each file's content.
//
// Returns string which is the overlay JSON's path.
// Returns error when a file cannot be written.
func (t Toolchain) writeOverlay(directory string, files []overlayFile, contents [][]byte) (string, error) {
	if err := os.MkdirAll(directory, directoryPermissions); err != nil {
		return "", fmt.Errorf(wrapFormat, errBuild, err)
	}
	replace := make(map[string]string, len(files))
	for index, file := range files {
		local := filepath.Join(directory, fmt.Sprintf("%d-%s", index, filepath.Base(file.target)))
		if err := os.WriteFile(local, contents[index], filePermissions); err != nil {
			return "", fmt.Errorf(wrapFormat, errBuild, err)
		}
		replace[filepath.Join(t.GOROOT, "src", file.target)] = local
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return "", fmt.Errorf(wrapFormat, errBuild, err)
	}
	overlayPath := filepath.Join(directory, "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, filePermissions); err != nil {
		return "", fmt.Errorf(wrapFormat, errBuild, err)
	}
	return overlayPath, nil
}

// overlayFile maps a template to a path inside GOROOT/src.
type overlayFile struct {
	// template is the embedded template name.
	template string

	// target is the path relative to GOROOT/src.
	target string
}

// Detect finds the go command on PATH and checks that its source tree is present. A
// successful detection is cached for the life of the process.
//
// Returns Toolchain which describes the toolchain.
// Returns error when there is no go command or no cmd/asm source.
//
// Concurrency: Concurrent calls are safe and may repeat the initial detection.
func Detect(ctx context.Context) (Toolchain, error) {
	detectMutex.Lock()
	cached := detected
	detectMutex.Unlock()
	if cached != nil {
		return *cached, nil
	}
	toolchain, err := detect(ctx)
	if err != nil {
		return Toolchain{GoCommand: "", GOROOT: "", Version: ""}, err
	}
	detectMutex.Lock()
	detected = &toolchain
	detectMutex.Unlock()
	return toolchain, nil
}

// Command prepares a toolchain subprocess with Environment defaults and a bounded wait
// for output pipes after exit. Cancellation kills the subprocess.
//
// Takes program (string) which is the program's path.
// Takes arguments (...string) which are its arguments.
//
// Returns *exec.Cmd which is ready to run.
func Command(ctx context.Context, program string, arguments ...string) *exec.Cmd {
	//nolint:gosec // Callers supply the detected go command or a local build.
	command := exec.CommandContext(ctx, program, arguments...)
	command.WaitDelay = processWaitDelay
	command.Env = Environment()
	return command
}

// Environment uses the local toolchain, disables workspaces and cgo, and resets build
// flags, experiments and target settings before applying overrides.
//
// Takes settings (...string) which are KEY=value entries applied last, such as GOOS and
// GOARCH for a cross build.
//
// Returns []string which is the environment.
func Environment(settings ...string) []string {
	environment := append(os.Environ(),
		"GOENV=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=", "GOOS=", "GOARCH=",
		"CGO_ENABLED=0", "GOEXPERIMENT=", "GO386=", "GOAMD64=", "GOARM=", "GOARM64=",
		"GOMIPS=", "GOMIPS64=", "GOPPC64=", "GORISCV64=",
	)
	return append(environment, settings...)
}

// detect asks the go command on PATH for its root and version.
//
// Returns Toolchain which describes the toolchain.
// Returns error which wraps errNoToolchain when detection fails.
func detect(ctx context.Context) (Toolchain, error) {
	var none Toolchain
	goCommand, err := exec.LookPath("go")
	if err != nil {
		return none, fmt.Errorf(wrapFormat, errNoToolchain, err)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, detectTimeout, errDetectTimeout)
	defer cancel()
	output, err := Command(ctx, goCommand, "env", "-json", "GOROOT", "GOVERSION").Output()
	if err != nil {
		return none, fmt.Errorf("%w: go env: %w", errNoToolchain, errors.Join(err, context.Cause(ctx)))
	}
	var environment struct {
		GOROOT    string `json:"GOROOT"`
		GOVERSION string `json:"GOVERSION"`
	}
	if err := json.Unmarshal(output, &environment); err != nil {
		return none, fmt.Errorf("%w: parse go env: %w", errNoToolchain, err)
	}
	if environment.GOROOT == "" || environment.GOVERSION == "" {
		return none, fmt.Errorf("%w: incomplete go env output %q", errNoToolchain, output)
	}
	if _, statError := os.Stat(filepath.Join(environment.GOROOT, "src", "cmd", "asm", "internal", "asm", "parse.go")); statError != nil {
		return none, fmt.Errorf(wrapFormat, errNoToolchain, statError)
	}
	return Toolchain{GoCommand: goCommand, GOROOT: environment.GOROOT, Version: environment.GOVERSION}, nil
}

// resolveCacheDirectory falls back to a shared private temporary directory when
// os.UserCacheDir fails.
//
// Returns string which is the cache root directory.
// Returns error when neither directory is available.
func resolveCacheDirectory() (string, error) {
	if directory, err := os.UserCacheDir(); err == nil {
		return directory, nil
	}
	fallbackCacheOnce.Do(func() {
		fallbackCacheDirectory, fallbackCacheError = os.MkdirTemp("", "asmast-cache-*")
	})
	return fallbackCacheDirectory, fallbackCacheError
}

// sanitiseName replaces path separators and spaces so a version string is a safe
// directory component.
//
// Takes value (string) which is the version string.
//
// Returns string which is safe as a single directory name component.
func sanitiseName(value string) string {
	return strings.Map(func(character rune) rune {
		switch {
		case character >= 'a' && character <= 'z',
			character >= 'A' && character <= 'Z',
			character >= '0' && character <= '9',
			character == '.', character == '-', character == '_':
			return character
		default:
			return '_'
		}
	}, value)
}
