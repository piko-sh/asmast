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

package parser

import (
	"strconv"
	"unicode/utf8"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
	"piko.sh/safeconv"
)

// expression combines terms with +, -, | and ^ using uint64 arithmetic.
//
// Returns ast.Expression which is the expression.
// Returns uint64 which is its value.
func (p *parser) expression() (ast.Expression, uint64) {
	start := p.inputPosition
	left, value := p.term()
	for {
		operator := p.peek()
		switch operator {
		case '+', '-', '|', '^':
		default:
			return left, value
		}
		p.next()
		right, rightValue := p.term()
		switch operator {
		case '+':
			value += rightValue
		case '-':
			value -= rightValue
		case '|':
			value |= rightValue
		case '^':
			value ^= rightValue
		default:
		}
		left = p.binary(left, right, start, operator)
	}
}

// term evaluates products, quotients, remainders, shifts and bitwise AND.
//
// A left shift ends the term. A right shift takes a whole term as its count, so right
// shifts associate to the right.
//
// Returns ast.Expression which is the expression.
// Returns uint64 which is its value.
func (p *parser) term() (ast.Expression, uint64) {
	if !p.descend() {
		return &ast.BadExpression{Range: p.rangeFrom(p.inputPosition)}, 0
	}
	defer p.ascend()
	start := p.inputPosition
	left, value := p.factor()
	for {
		operator := p.peek()
		switch operator {
		case '*', '&':
			p.next()
			right, rightValue := p.factor()
			if operator == '*' {
				value *= rightValue
			} else {
				value &= rightValue
			}
			left = p.binary(left, right, start, operator)
		case '/', '%':
			p.next()
			var right ast.Expression
			right, value = p.divide(value, operator)
			left = p.binary(left, right, start, operator)
		case token.LeftShift:
			p.next()
			right, shift := p.factor()
			if highBitSet(shift) {
				p.errorf("negative left shift count")
			}
			return p.binary(left, right, start, operator), value << shift
		case token.RightShift:
			p.next()
			var right ast.Expression
			right, value = p.shiftRight(value)
			left = p.binary(left, right, start, operator)
		default:
			return left, value
		}
	}
}

// divide evaluates division or remainder.
//
// Division checks the high bit of the dividend before parsing the divisor. Remainder
// checks that bit afterward.
//
// Takes value (uint64) which is the dividend.
// Takes operator (token.Kind) which is '/' or '%'.
//
// Returns ast.Expression which is the divisor's expression.
// Returns uint64 which is the result, or the dividend for a zero divisor.
func (p *parser) divide(value uint64, operator token.Kind) (ast.Expression, uint64) {
	if operator == '/' && highBitSet(value) {
		p.errorf("divide of value with high bit set")
	}
	right, divisor := p.factor()
	if operator == '%' && highBitSet(value) {
		p.errorf("modulo of value with high bit set")
	}
	switch {
	case divisor == 0 && operator == '/':
		p.errorf("division by zero")
	case divisor == 0:
		p.errorf("modulo by zero")
	case operator == '/':
		value /= divisor
	default:
		value %= divisor
	}
	return right, value
}

// shiftRight evaluates a right shift even when the count or operand has its high bit set.
// The count check takes precedence.
//
// Takes value (uint64) which is the value to shift.
//
// Returns ast.Expression which is the count's expression.
// Returns uint64 which is the shifted value.
func (p *parser) shiftRight(value uint64) (ast.Expression, uint64) {
	right, shift := p.term()
	if highBitSet(shift) {
		p.errorf("negative right shift count")
	}
	if highBitSet(value) {
		p.errorf("right shift of value with high bit set")
	}
	return right, value >> shift
}

// binary builds a binary expression node.
//
// Takes left (ast.Expression) which is the left operand.
// Takes right (ast.Expression) which is the right operand.
// Takes start (int) which is the input position where the expression began.
// Takes operator (token.Kind) which joins the two subexpressions.
//
// Returns ast.Expression which is the node.
func (p *parser) binary(left, right ast.Expression, start int, operator token.Kind) ast.Expression {
	node := p.arena.binaryExpressions.next()
	*node = ast.BinaryExpression{Left: left, Right: right, Range: p.rangeFrom(start), Operator: operator}
	return node
}

// factor evaluates a literal, unary operation or parenthesised expression.
//
// Returns ast.Expression which is the expression.
// Returns uint64 which is its value.
func (p *parser) factor() (ast.Expression, uint64) {
	if !p.descend() {
		return &ast.BadExpression{Range: p.rangeFrom(p.inputPosition)}, 0
	}
	defer p.ascend()
	start := p.inputPosition
	current := p.next()
	switch current.Kind {
	case token.Integer:
		value := p.atoi(current.Value())
		node := p.arena.integers.next()
		*node = ast.IntegerLiteral{Text: current.Text, Range: p.rangeFrom(start), Value: value}
		return node, value
	case token.Char:
		unquoted, err := strconv.Unquote(current.Value())
		if err != nil {
			p.errorf(plainFormat, err)
		}
		character, width := utf8.DecodeRuneInString(unquoted)
		if width == 1 && character == utf8.RuneError {
			p.errorf("illegal UTF-8 encoding for character constant")
		}
		code := safeconv.Int64ToUint64(int64(character))
		return &ast.CharLiteral{Text: current.Text, Range: p.rangeFrom(start), Value: code}, code
	case '+', '-', '~':
		operand, value := p.factor()
		switch current.Kind {
		case '-':
			value = -value
		case '~':
			value = ^value
		default:
		}
		node := p.arena.unaryExpressions.next()
		*node = ast.UnaryExpression{Operand: operand, Range: p.rangeFrom(start), Operator: current.Kind}
		return node, value
	case '(':
		inner, value := p.expression()
		if p.next().Kind != ')' {
			p.errorf("missing closing paren")
		}
		node := p.arena.parens.next()
		*node = ast.ParenExpression{Inner: inner, Range: p.rangeFrom(start)}
		return node, value
	default:
	}
	p.errorf("unexpected %s evaluating expression", current.String())
	return &ast.BadExpression{Range: p.rangeFrom(start)}, 0
}

// floatExpression evaluates a floating-point literal with optional signs and parentheses.
//
// Returns ast.Expression which is the expression.
// Returns float64 which is its value.
func (p *parser) floatExpression() (ast.Expression, float64) {
	if !p.descend() {
		return &ast.BadExpression{Range: p.rangeFrom(p.inputPosition)}, 0
	}
	defer p.ascend()
	start := p.inputPosition
	current := p.next()
	switch current.Kind {
	case '(':
		inner, value := p.floatExpression()
		if p.next().Kind != ')' {
			p.errorf("missing closing paren")
		}
		node := p.arena.parens.next()
		*node = ast.ParenExpression{Inner: inner, Range: p.rangeFrom(start)}
		return node, value
	case '+', '-':
		operand, value := p.floatExpression()
		node := p.arena.unaryExpressions.next()
		*node = ast.UnaryExpression{Operand: operand, Range: p.rangeFrom(start), Operator: current.Kind}
		if current.Kind == '-' {
			value = -value
		}
		return node, value
	case token.Float:
		value := p.atof(current.Value())
		return &ast.FloatLiteral{Text: current.Text, Range: p.rangeFrom(start), Value: value}, value
	default:
	}
	p.errorf("unexpected %s evaluating float expression", current.String())
	return &ast.BadExpression{Range: p.rangeFrom(start)}, 0
}

// positiveAtoi parses an int64 and reports invalid or negative numbers.
//
// Takes text (string) which is the literal.
//
// Returns int64 which retains the ParseInt result even on error.
func (p *parser) positiveAtoi(text string) int64 {
	value, err := strconv.ParseInt(text, 0, 64)
	if err != nil {
		p.errorf(plainFormat, err)
	}
	if value < 0 {
		p.errorf("%s overflows int64", text)
	}
	return value
}

// atoi parses an unsigned integer in Go syntax.
//
// Takes text (string) which is the literal.
//
// Returns uint64 which retains the ParseUint result even on error.
func (p *parser) atoi(text string) uint64 {
	value, err := strconv.ParseUint(text, 0, 64)
	if err != nil {
		p.errorf(plainFormat, err)
	}
	return value
}

// atof parses a floating-point literal.
//
// Takes text (string) which is the literal.
//
// Returns float64 which retains the ParseFloat result even on error.
func (p *parser) atof(text string) float64 {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		p.errorf(plainFormat, err)
	}
	return value
}

// rangeFrom returns the token range from an input position to the current one.
//
// Takes start (int) which is the input position where the node began.
//
// Returns ast.Range which covers the node's tokens.
func (p *parser) rangeFrom(start int) ast.Range {
	if start >= len(p.input) {
		end := p.endIndex()
		return ast.Range{Start: end, End: end}
	}
	end := min(p.inputPosition, len(p.input))
	if end <= start {
		return ast.Range{Start: p.input[start], End: p.input[start]}
	}
	return ast.Range{Start: p.input[start], End: p.input[end-1] + 1}
}

// endIndex returns the token index just past the operand.
//
// Returns int which is the index.
func (p *parser) endIndex() int {
	if len(p.input) == 0 {
		return 0
	}
	return p.input[len(p.input)-1] + 1
}

// next consumes the next operand token or returns EOF.
//
// Returns token.Token which is the token.
func (p *parser) next() token.Token {
	if !p.more() {
		return eofToken
	}
	current := p.tokens[p.input[p.inputPosition]]
	p.inputPosition++
	return current
}

// back rewinds one token or reports an error at the start of the operand.
func (p *parser) back() {
	if p.inputPosition == 0 {
		p.errorf("internal error: backing up before BOL")
		return
	}
	p.inputPosition--
}

// peek reads the next token kind without advancing.
//
// Returns token.Kind which is EOF when no tokens remain.
func (p *parser) peek() token.Kind {
	if p.more() {
		return p.tokens[p.input[p.inputPosition]].Kind
	}
	return token.EOF
}

// more reports whether operand tokens remain.
//
// Returns bool which is true while tokens remain.
func (p *parser) more() bool {
	return p.inputPosition < len(p.input)
}

// get consumes the expected token. On a mismatch, get reports and skips the unexpected
// token before consuming the next one.
//
// Takes expected (token.Kind) which is the required kind.
//
// Returns token.Token which is the next token.
func (p *parser) get(expected token.Kind) token.Token {
	if p.peek() != expected {
		p.expect(expected, expected.GoString())
	}
	return p.next()
}

// expectOperandEnd reports unexpected tokens after an operand.
func (p *parser) expectOperandEnd() {
	p.expect(token.EOF, "end of operand")
}

// expect reports and consumes the next token only when its kind differs from expected.
//
// Takes expected (token.Kind) which is the required kind.
// Takes message (string) which describes the expected token.
func (p *parser) expect(expected token.Kind, message string) {
	if p.peek() != expected {
		p.errorf("expected %s, found %s", message, p.next().String())
	}
}

// have searches the remaining operand tokens for a kind.
//
// Takes kind (token.Kind) which is the kind to look for.
//
// Returns bool which is true when found.
func (p *parser) have(kind token.Kind) bool {
	for index := p.inputPosition; index < len(p.input); index++ {
		if p.tokens[p.input[index]].Kind == kind {
			return true
		}
	}
	return false
}

// at checks whether the next tokens match a sequence of kinds.
//
// Takes kinds (...token.Kind) which lists the expected kinds.
//
// Returns bool which is true when they match.
func (p *parser) at(kinds ...token.Kind) bool {
	return p.kindsAt(p.inputPosition, kinds...)
}

// kindsAt reports whether the operand tokens starting at position have the given kinds.
//
// Takes position (int) which is the input position to start at.
// Takes kinds (...token.Kind) which lists the expected kinds.
//
// Returns bool which is true when they match.
func (p *parser) kindsAt(position int, kinds ...token.Kind) bool {
	if len(p.input)-position < len(kinds) {
		return false
	}
	for offset, kind := range kinds {
		if p.tokens[p.input[position+offset]].Kind != kind {
			return false
		}
	}
	return true
}

// inputToken returns the operand token at an input position.
//
// Takes position (int) which is the input position.
//
// Returns token.Token which is the token.
func (p *parser) inputToken(position int) token.Token {
	return p.tokens[p.input[position]]
}

// lastIndex returns the token index of the most recently consumed operand token.
//
// Returns int which is the index.
func (p *parser) lastIndex() int {
	if p.inputPosition == 0 || len(p.input) == 0 {
		return p.endIndex()
	}
	return p.input[min(p.inputPosition, len(p.input))-1]
}

// descend enters one nesting level or reports an error at the depth limit.
//
// Returns bool which is false when the maximum is exceeded.
func (p *parser) descend() bool {
	p.depth++
	if p.depth > p.maximumDepth {
		p.depth--
		if p.maximumDepth >= MaximumDepthCeiling {
			p.errorf("expression nesting exceeds %d levels, the most any parse allows", p.maximumDepth)
			return false
		}
		p.errorf("expression nesting exceeds %d levels; raise it with asmast.WithMaximumExpressionDepth, up to %d", p.maximumDepth, MaximumDepthCeiling)
		return false
	}
	return true
}

// ascend leaves one level of expression nesting.
func (p *parser) ascend() {
	p.depth--
}

// highBitSet reports whether value would be negative as an int64.
//
// Takes value (uint64) which holds the unsigned bits to test.
//
// Returns bool which is true when the top bit is set.
func highBitSet(value uint64) bool {
	return value>>highBit != 0
}

// zeroSpan returns an empty span.
//
// Returns source.Span which is empty.
func zeroSpan() source.Span {
	return source.Span{Start: 0, End: 0}
}
