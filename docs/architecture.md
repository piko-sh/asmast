# Parsing Go assembly

## Choose a target

The parser recognises `386`, `amd64`, `arm`, `arm64`, `loong64`, `mips`, `mipsle`,
`mips64`, `mips64le`, `ppc64`, `ppc64le`, `riscv64`, `s390x` and `wasm`.

A target supplied by `WithArchitecture` takes precedence. Otherwise the parser
uses the GOARCH set by `WithContext` or `WithGOARCH`. When GOARCH is empty,
the parser looks for a suffix such as `_arm64.s` or `_arm64_test.s`. If no
target can be determined, parsing returns `ErrNoArchitecture`.

Use `WithContext` before individual overrides. The option replaces the entire
build context, including the OS and architecture. The default OS is Linux.
Use `WithPackagePath` to qualify local symbols and select the package's rules
for ABI selectors.

## Reproduce a build

The preprocessor defines macros for the target. Add macros with `WithDefines`
using `NAME` or `NAME=VALUE`. Use `WithoutEnvironmentDefines` if you want to
supply the entire set yourself.

For an include, asmast tries the name as written, then the source directory,
then the directories passed to `WithIncludeDirectories` in order. The default
search path ends with a virtual directory for `go_asm.h` and the bundled Go
headers. Use `WithoutDefaultIncludes` to omit those two search directories.

A macro takes parameters only when the opening parenthesis touches its name.
For example, `#define INC(x) ADDQ $1, x` defines a function-like macro.
With a space before `(x)`, the parentheses become part of the replacement text.
Macro expansion can also consume the expansion limit inside a disabled branch.

## Trace a diagnostic

Use `file.Location(node)` to locate a statement or operand. For a token produced
by a macro, choose the location that fits the task.

- `tok.Location()` points to the spelling of the token.
- `tok.Site()` points to the outermost invocation, including its arguments.
- `tok.Expansion` records the intervening expansions.

Call `Start()` on a location for the physical position or `Logical()` to apply
`#line` directives. Check a diagnostic's `Related` locations as well. The parser
can report an undefined label at the next `TEXT` or at the end of the file,
with the jump as a related location.

## Work with incomplete files

Strict parsing stops when a statement starts with a token other than an identifier.
For an editor, use `WithTolerant()` to resume at the next line in that case.
Tolerant mode reports parser problems as warnings and retains operands of unknown
instructions. Preprocessing errors still stop preprocessing. If strict parsing
stops before a fatal preprocessing error, asmast omits that error.

A newline ends a statement. A block comment that spans lines contributes no
newline token, so text on opposite sides can become one statement. End the
last instruction with a newline to avoid an unexpected end of file.

## Limit untrusted input

`ParseFile` copies the supplied bytes. Its default opener reads regular files
under the source directory and the include directories. A bare name such as
`x_amd64.s` makes the working directory a search root. Choose the name and
directories accordingly. File system and volume roots are ignored.

`ParseFS` reads the input and external headers through the supplied file system
by default. It checks for regular files before opening them, so prefer `ParseFile`
on Unix when another process can replace headers with a named pipe during parsing.

| Option | Default | What counts |
| --- | ---: | --- |
| `WithMaximumFileSize` | 64 MiB | Each input file or header separately |
| `WithMaximumTotalIncludeBytes` | 256 MiB | All included bytes combined |
| `WithMaximumTokens` | 1,048,576 | Tokens after preprocessing |
| `WithMaximumTokenReads` | 16,777,216 | Tokens and comments, including skipped code |
| `WithMaximumScanWarnings` | 1,024 | Scanner warnings per file |
| `WithMaximumExpressionDepth` | 10,000 | Nested expression terms |

Zero selects the default for each option. Negative limits and expression depths
above 100,000 return `ErrInvalidOption`. The macro expansion limit is fixed at 100.

An oversized main file returns `ErrInputTooLarge`. Exceeding an include or token
limit stops preprocessing with a diagnostic. Token reads include macro expansions,
so a small input can exhaust the read limit. Excessive expression depth produces
a diagnostic on the expression. Once the scanner reaches its warning limit,
one notice replaces the remaining warnings.

Preprocessing checks for cancellation periodically and around includes. A custom
opener must handle cancellation itself to interrupt a blocked read.
