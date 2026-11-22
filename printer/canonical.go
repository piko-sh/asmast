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

package printer

import (
	"bytes"
	"cmp"
	"slices"
	"strings"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/scanner"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const (
	// tab separates a statement's indent, word, operands and trailing comment.
	tab = "\t"

	// joinedTokens is the token count, including EOF, of two tokens that still scan as two
	// when joined.
	joinedTokens = 3

	// neverJoins holds the characters the scanner never combines with a neighbour, so a
	// token boundary at one of them needs no space.
	neverJoins = "()[],$"

	// maximumSpacingPairs limits the number of token pairs cached per Format call.
	maximumSpacingPairs = 4096
)

// tokenPair is the spelling of two adjacent tokens.
type tokenPair struct {
	// left is the first token's spelling.
	left string

	// right is the second token's spelling.
	right string
}

// spacingCache stores spacing decisions for one Format call. A nil cache disables
// storage.
type spacingCache map[tokenPair]bool

// needsSpace reports whether joining adjacent tokens would change how they scan.
//
// Takes left (token.Token) which is the first token.
// Takes right (token.Token) which is the second token.
//
// Returns bool which is true when a space is needed.
func (c spacingCache) needsSpace(left, right token.Token) bool {
	leftText := sourceText(left)
	rightText := sourceText(right)
	if leftText == "" || rightText == "" ||
		strings.ContainsRune(neverJoins, rune(leftText[len(leftText)-1])) ||
		strings.ContainsRune(neverJoins, rune(rightText[0])) {
		return false
	}
	pair := tokenPair{left: leftText, right: rightText}
	if answer, found := c[pair]; found {
		return answer
	}
	answer := scansApart(leftText, rightText)
	if c != nil && len(c) < maximumSpacingPairs {
		c[pair] = answer
	}
	return answer
}

// Statement renders one statement without a trailing newline.
//
// Labels, TEXT, DATA and GLOBL start at the left margin. Other instructions start with a
// tab.
//
// Takes file (*ast.File) which holds the statement's tokens.
// Takes statement (ast.Statement) which supplies the statement tokens.
//
// Returns string which is the rendered text, or empty for a nil statement.
func Statement(file *ast.File, statement ast.Statement) string {
	return renderStatement(file, statement, nil)
}

// Operand joins tokens with spaces only where needed to preserve token boundaries. For
// expanded macros, Operand uses the original invocation when available.
//
// Takes file (*ast.File) which holds the operand's tokens.
// Takes operand (ast.Operand) which supplies the operand tokens.
//
// Returns string which is the rendering.
func Operand(file *ast.File, operand ast.Operand) string {
	return renderOperand(file, operand, nil)
}

// Format rewrites single-line statements and keeps trailing comments.
//
// Macro invocations within operands retain their source spelling. Lines with directives,
// block comments, diagnostics or disabled code keep their layout.
//
// Format trims trailing whitespace and converts CRLF to LF. A missing final newline stays
// missing because adding one can complete a statement the assembler would reject.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns []byte which holds the formatted source, or nil if file or its source is nil.
func Format(file *ast.File) []byte {
	if file == nil || file.Source == nil {
		return nil
	}
	content := file.Source.Text(source.Span{Start: 0, End: file.Source.Size()})
	byLine := statementsByLine(file)
	comments := trailingCommentsByLine(file)
	lineCount := file.Source.LineCount()
	spacing := spacingCache{}
	var output bytes.Buffer
	output.Grow(len(content))
	for line := 1; line <= lineCount; line++ {
		start := file.Source.LineStart(line)
		end := file.Source.LineStart(line + 1)
		if statements := byLine[line]; len(statements) > 0 {
			_, _ = output.WriteString(formatLine(file, statements, comments[line], spacing))
		} else {
			_, _ = output.WriteString(strings.TrimRight(content[start:end], " \t\r\n"))
		}
		if line < lineCount || strings.HasSuffix(content, "\n") {
			_ = output.WriteByte('\n')
		}
	}
	return output.Bytes()
}

// renderStatement renders one statement in canonical form, as Statement describes.
//
// Takes file (*ast.File) which holds the statement's tokens.
// Takes statement (ast.Statement) which supplies the statement tokens.
// Takes spacing (spacingCache) which caches spacing decisions unless nil.
//
// Returns string which is the rendered text, or empty for a nil statement.
func renderStatement(file *ast.File, statement ast.Statement, spacing spacingCache) string {
	if ast.IsNil(statement) {
		return ""
	}
	if label, ok := statement.(*ast.Label); ok {
		return label.Name + ":"
	}
	word := ast.Word(statement)
	if instruction, ok := statement.(*ast.Instruction); ok && len(instruction.Suffixes) > 0 {
		word += "." + strings.Join(instruction.Suffixes, ".")
	}
	operands := ast.OperandsOf(statement)
	texts := make([]string, 0, len(operands))
	for _, operand := range operands {
		texts = append(texts, renderOperand(file, operand, spacing))
	}
	indent := tab
	switch statement.(type) {
	case *ast.Text, *ast.Data, *ast.Globl:
		indent = ""
	}
	if len(texts) == 0 {
		return indent + word
	}
	return indent + word + tab + strings.Join(texts, ", ")
}

// renderOperand renders an operand in canonical form, as Operand describes.
//
// Takes file (*ast.File) which holds the operand's tokens.
// Takes operand (ast.Operand) which supplies the operand tokens.
// Takes spacing (spacingCache) which caches spacing decisions unless nil.
//
// Returns string which is the rendering.
func renderOperand(file *ast.File, operand ast.Operand, spacing spacingCache) string {
	tokens := file.TokensOf(operand)
	for _, current := range tokens {
		if current.Expansion != nil {
			return siteText(tokens, spacing)
		}
	}
	return joinTokens(tokens, spacing)
}

// siteText extracts the source between the first and last invocation sites. If the sites
// cannot form a span, siteText joins the token spellings instead.
//
// siteText panics when tokens is empty.
//
// Takes tokens ([]token.Token) which holds the operand tokens.
// Takes spacing (spacingCache) which caches spacing decisions unless nil.
//
// Returns string which is the spelling.
func siteText(tokens []token.Token, spacing spacingCache) string {
	first := tokens[0].Site()
	last := tokens[len(tokens)-1].Site()
	if first.File == nil || first.File != last.File || last.Span.End < first.Span.Start {
		return joinTokens(tokens, spacing)
	}
	return strings.TrimSpace(first.File.Text(source.Span{Start: first.Span.Start, End: last.Span.End}))
}

// joinTokens joins token texts, inserting spaces only where needed to keep the same
// tokens when scanned again.
//
// Takes tokens ([]token.Token) which holds the operand tokens.
// Takes spacing (spacingCache) which caches spacing decisions unless nil.
//
// Returns string which is the joined text.
func joinTokens(tokens []token.Token, spacing spacingCache) string {
	var builder strings.Builder
	for index, current := range tokens {
		if index > 0 && spacing.needsSpace(tokens[index-1], current) {
			builder.WriteByte(' ')
		}
		builder.WriteString(sourceText(current))
	}
	return builder.String()
}

// sourceText returns a token's spelling in its file.
//
// Takes current (token.Token) which is the token.
//
// Returns string which is the spelling.
func sourceText(current token.Token) string {
	if current.File != nil && current.Expansion == nil {
		return current.File.Text(current.Span)
	}
	return current.Text
}

// scansApart reports whether two spellings scan as other tokens when joined.
//
// Takes leftText (string) which is the first token's spelling.
// Takes rightText (string) which is the second token's spelling.
//
// Returns bool which is true when a space is needed between them.
func scansApart(leftText, rightText string) bool {
	result := scanner.ScanFile(source.NewFile("", []byte(leftText+rightText)))
	if len(result.Tokens) != joinedTokens {
		return true
	}
	return result.Tokens[0].Text != leftText || result.Tokens[1].Text != rightText
}

// formatLine renders the statements of one line with an optional trailing comment.
//
// Takes file (*ast.File) which holds the statements.
// Takes statements ([]ast.Statement) which are the line's statements.
// Takes comment (string) which is the trailing comment, possibly empty.
// Takes spacing (spacingCache) which remembers token spacing.
//
// Returns string which is the rendered line.
func formatLine(file *ast.File, statements []ast.Statement, comment string, spacing spacingCache) string {
	var lines []string
	var current []string
	flush := func() {
		if len(current) > 0 {
			lines = append(lines, strings.Join(current, "; "))
			current = nil
		}
	}
	for _, statement := range statements {
		rendered := renderStatement(file, statement, spacing)
		if _, isLabel := statement.(*ast.Label); isLabel {
			flush()
			lines = append(lines, rendered)
			continue
		}
		if len(current) > 0 {
			rendered = strings.TrimLeft(rendered, tab)
		}
		current = append(current, rendered)
	}
	flush()
	if comment != "" {
		lines[len(lines)-1] += tab + comment
	}
	return strings.Join(lines, "\n")
}

// statementsByLine groups rewritable statements by line in source order.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns map[int][]ast.Statement which maps blocked lines to nil.
func statementsByLine(file *ast.File) map[int][]ast.Statement {
	byLine := map[int][]ast.Statement{}
	blocked := map[int]bool{}
	for _, statement := range file.Statements {
		tokens := file.TokensOf(statement)
		if len(tokens) == 0 {
			continue
		}
		line, ok := singleLine(file, statement, tokens)
		if !ok {
			for _, current := range tokens {
				blockLines(file, current.Site(), blocked)
			}
			continue
		}
		byLine[line] = append(byLine[line], statement)
	}
	blockVerbatimLines(file, blocked)
	for line := range blocked {
		byLine[line] = nil
	}
	for line, statements := range byLine {
		slices.SortStableFunc(statements, func(left, right ast.Statement) int {
			return cmp.Compare(left.TokenRange().Start, right.TokenRange().Start)
		})
		byLine[line] = statements
	}
	return byLine
}

// blockVerbatimLines protects directives, build constraints, disabled regions, block
// comments and lines with diagnostics from rewriting.
//
// Takes file (*ast.File) which is the parsed file.
// Takes blocked (map[int]bool) which receives the blocked lines.
func blockVerbatimLines(file *ast.File, blocked map[int]bool) {
	for _, current := range file.Tokens {
		if current.File == file.Source && current.Expansion == nil && (current.Kind == '#' || current.Kind == token.BuildComment) {
			blocked[current.Location().Start().Line] = true
		}
	}
	for _, directive := range file.Directives {
		blockLines(file, directive.Location, blocked)
	}
	for _, region := range file.Disabled {
		blockLines(file, region, blocked)
	}
	for _, comment := range file.Comments {
		if comment.Block {
			blockLines(file, comment.Location(), blocked)
		}
	}
	for _, diagnostic := range file.Diagnostics {
		if diagnostic.Location.File == file.Source {
			blockLines(file, diagnostic.Location, blocked)
		}
	}
}

// blockLines marks every line a location spans in the top-level file. A span that ends
// just after a newline does not reach the next line.
//
// Takes file (*ast.File) which is the parsed file.
// Takes location (source.Location) which identifies the source span to mark.
// Takes blocked (map[int]bool) which receives the blocked lines.
func blockLines(file *ast.File, location source.Location, blocked map[int]bool) {
	if location.File != file.Source {
		return
	}
	last := location.End()
	if location.Span.End > location.Span.Start && last.Column == 1 {
		last.Line--
	}
	for line := location.Start().Line; line <= last.Line; line++ {
		blocked[line] = true
	}
}

// singleLine finds the source line of a statement whose first token lies outside a macro
// expansion. A macro may supply tokens to only one operand.
//
// singleLine panics when tokens is empty.
//
// Takes file (*ast.File) which is the parsed file.
// Takes statement (ast.Statement) which is the statement whose tokens are placed.
// Takes tokens ([]token.Token) which are the statement's tokens.
//
// Returns int which is the line.
// Returns bool which is false when the statement cannot be rewritten.
func singleLine(file *ast.File, statement ast.Statement, tokens []token.Token) (int, bool) {
	if tokens[0].Expansion != nil {
		return 0, false
	}
	if spansMultipleOperands(file, statement) {
		return 0, false
	}
	line := 0
	for _, current := range tokens {
		site := current.Site()
		if site.File != file.Source {
			return 0, false
		}
		if line == 0 {
			line = site.Start().Line
		}
		if site.Start().Line != line || site.End().Line != line {
			return 0, false
		}
	}
	return line, true
}

// spansMultipleOperands reports whether any macro expansion supplies tokens to more than
// one operand of statement, in which case rendering each operand from its macro site
// would duplicate the invocation text.
//
// Takes file (*ast.File) which holds the token stream.
// Takes statement (ast.Statement) which is the statement to inspect.
//
// Returns bool which is true when two operands share a macro invocation site.
func spansMultipleOperands(file *ast.File, statement ast.Statement) bool {
	operands := ast.OperandsOf(statement)
	if len(operands) < 2 {
		return false
	}
	seen := map[source.Location]bool{}
	for _, operand := range operands {
		sites := operandMacroSites(file, operand)
		for site := range sites {
			if seen[site] {
				return true
			}
		}
		for site := range sites {
			seen[site] = true
		}
	}
	return false
}

// operandMacroSites returns the distinct macro invocation sites that contributed tokens
// to operand.
//
// Takes file (*ast.File) which holds the token stream.
// Takes operand (ast.Operand) which is the operand to inspect.
//
// Returns map[source.Location]bool which records the sites, or nil if there are none.
func operandMacroSites(file *ast.File, operand ast.Operand) map[source.Location]bool {
	var sites map[source.Location]bool
	for _, current := range file.TokensOf(operand) {
		if current.Expansion == nil {
			continue
		}
		if sites == nil {
			sites = map[source.Location]bool{}
		}
		sites[current.Site()] = true
	}
	return sites
}

// trailingCommentsByLine indexes the first non-block comment on each line of the
// top-level file.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns map[int]string which maps line numbers to comment text.
func trailingCommentsByLine(file *ast.File) map[int]string {
	comments := make(map[int]string, len(file.Comments))
	for _, comment := range file.Comments {
		if comment.File != file.Source || comment.Block {
			continue
		}
		line := comment.Location().Start().Line
		if _, exists := comments[line]; !exists {
			comments[line] = comment.Text
		}
	}
	return comments
}
