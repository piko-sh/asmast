<div align="center">

# asmast

**Find functions, instructions and source locations in Go assembly.**

asmast parses Go assembly into a syntax tree for all 14 Go architectures.
Use it from Go or inspect files from the command line.

[![Go version][go-badge]](https://go.dev/)
[![Licence][licence-badge]](LICENSE)

[Getting started](#getting-started) |
[Usage](#usage) |
[Documentation](#documentation)

</div>

[go-badge]: https://img.shields.io/badge/Go-1.27-00ADD8?style=flat&logo=go
[licence-badge]: https://img.shields.io/badge/Licence-Apache%202.0-blue.svg

---

A code browser can list the functions in a file, show each function's stack frame
and jump to the source of an instruction. When a macro supplies the instruction,
asmast keeps both the definition and the call site. The tree also retains comments,
directives and code excluded by conditional compilation.

asmast checks assembly syntax, including operands, suffixes and labels. A file
that parses cleanly can still fail to assemble. Use `go tool asm` to check whether
the target accepts a particular combination of instructions and operands.

## Getting started

Use Go 1.27 or later. To install the command from a checkout, run
`go install ./cmd/asmast` in the repository root. Make sure your Go binary
directory is on `PATH`.

Save this function as `add_amd64.s` in a scratch directory.

```asm
#include "textflag.h"

TEXT ·Add(SB), NOSPLIT, $0-24
    MOVQ a+0(FP), AX
    ADDQ b+8(FP), AX
    MOVQ AX, ret+16(FP)
    RET
```

Run these commands in the same directory.

```sh
asmast check add_amd64.s
asmast functions -p example.com/add add_amd64.s
```

The file name selects amd64. The bundled `textflag.h` defines `NOSPLIT`, and
`-p` supplies the package path for the local symbol `·Add`. The report lists
`example.com/add.Add` with a zero-byte frame, 24 bytes of arguments and results,
and four instructions.

## Usage

### Parse a file in Go

Add the library to your Go module with `go get piko.sh/asmast`. Save the following
program as `main.go` and run `go run main.go` with `add_amd64.s` in the working
directory.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"piko.sh/asmast"
	"piko.sh/asmast/resolve"
)

func main() {
	file, err := asmast.ParseFS(context.Background(), os.DirFS("."), "add_amd64.s",
		asmast.WithPackagePath("example.com/add"))
	if err != nil {
		log.Fatal(err)
	}
	if file.Diagnostics.HasErrors() {
		log.Fatal(file.Diagnostics)
	}
	for _, fn := range resolve.Resolve(file).Functions {
		fmt.Println(fn.Symbol.Qualified, fn.FrameSize, fn.ArgumentSize)
	}
}
```

The program prints `example.com/add.Add 0 24`. Check both results when parsing.
An invalid option, a failed input read or cancellation returns an error.
Syntax errors appear in `file.Diagnostics` alongside the partial tree.

Use `asmast.ParseFile` when you already have the source bytes. If the file name
lacks a target suffix, pass `asmast.WithGOARCH("amd64")` or another target.
For files that include compiler-generated constants, pass the contents of
`go_asm.h` to `asmast.WithGoAsmHeader`. The bundled fallback is empty.

### Inspect and format files

| Command | Result |
| --- | --- |
| `asmast parse -json add_amd64.s` | Print statements and operands as JSON. |
| `asmast tokens add_amd64.s` | Show tokens after macro expansion. |
| `asmast check -arch arm64 file.s` | Exit unsuccessfully on errors. |
| `asmast fmt add_amd64.s` | Print the formatted source. Add `-w` to rewrite the file. |

Use `-D NAME=VALUE` to define a macro and `-I dir` to add an include directory.
Both flags can be repeated. The default target OS is Linux. Use `-goos` to change it.

## Documentation

- [Parsing guide](docs/architecture.md) covers targets, source locations, error
  recovery and resource limits.
- [Go API](https://pkg.go.dev/piko.sh/asmast) lists the parsing options and packages.
