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

package ast

import (
	"iter"
)

const (
	// walkStackCapacity sets the initial number of frames in the traversal stack.
	walkStackCapacity = 16
)

// childFrame tracks a node's direct children and the next child to visit.
type childFrame struct {
	// inline holds the children of an operand or expression.
	inline [2]Node

	// statements are a file's statements, read in place.
	statements []Statement

	// operands are a statement's operands, read in place.
	operands []Operand

	// inlineCount is how many entries of inline are set.
	inlineCount int

	// index is the position of the next child to take.
	index int
}

// next takes the next child that is not nil.
//
// Returns Node which is the child.
// Returns bool which is false when no children remain.
func (f *childFrame) next() (Node, bool) {
	for {
		var child Node
		switch {
		case f.index < len(f.statements):
			child = f.statements[f.index]
		case f.index < len(f.operands):
			child = f.operands[f.index]
		case f.index < f.inlineCount:
			child = f.inline[f.index]
		default:
			return nil, false
		}
		f.index++
		if !IsNil(child) {
			return child, true
		}
	}
}

// empty checks whether the frame contains any child slots.
//
// Returns bool which is true only when the frame has no slots, even for nil children.
func (f *childFrame) empty() bool {
	return len(f.statements) == 0 && len(f.operands) == 0 && f.inlineCount == 0
}

// Children yields the direct child nodes of node in source order.
//
// Takes node (Node) which is the parent.
//
// Returns iter.Seq[Node] which yields the children.
func Children(node Node) iter.Seq[Node] {
	return func(yield func(Node) bool) {
		frame := childrenOf(node)
		for child, ok := frame.next(); ok; child, ok = frame.next() {
			if !yield(child) {
				return
			}
		}
	}
}

// Walk visits non-nil nodes in depth-first order without recursion. A nil visitor or root
// ends the walk immediately.
//
// Takes node (Node) which starts the traversal.
// Takes visit (func(Node) bool) which skips a node's descendants by returning false.
func Walk(node Node, visit func(Node) bool) {
	if visit == nil || IsNil(node) || !visit(node) {
		return
	}
	var initial [walkStackCapacity]childFrame
	stack := append(initial[:0], childrenOf(node))
	for len(stack) > 0 {
		child, ok := stack[len(stack)-1].next()
		if !ok {
			stack = stack[:len(stack)-1]
			continue
		}
		if !visit(child) {
			continue
		}
		if frame := childrenOf(child); !frame.empty() {
			stack = append(stack, frame)
		}
	}
}

// Preorder yields each non-nil node before its descendants without recursion.
//
// Takes node (Node) which starts the traversal.
//
// Returns iter.Seq[Node] which visits nodes in depth-first order.
func Preorder(node Node) iter.Seq[Node] {
	return func(yield func(Node) bool) {
		stopped := false
		Walk(node, func(current Node) bool {
			if stopped || !yield(current) {
				stopped = true
				return false
			}
			return true
		})
	}
}

// childrenOf collects the direct children of a node.
//
// Takes node (Node) which is the parent.
//
// Returns childFrame which skips nil children during iteration.
func childrenOf(node Node) childFrame {
	var frame childFrame
	if IsNil(node) {
		return frame
	}
	switch typed := node.(type) {
	case *File:
		frame.statements = typed.Statements
	case Statement:
		frame.operands = OperandsOf(typed)
	case Operand:
		frame.inlineCount = operandChildren(typed, &frame.inline)
	case Expression:
		frame.inlineCount = expressionChildren(typed, &frame.inline)
	}
	return frame
}

// operandChildren stores the direct children of operand, including nil entries.
//
// Takes operand (Operand) which must be a non-nil parent.
// Takes out (*[2]Node) which receives the children.
//
// Returns int which counts the entries written to out.
func operandChildren(operand Operand, out *[2]Node) int {
	switch typed := operand.(type) {
	case *ShiftedRegister:
		out[0] = typed.Count
	case *Immediate:
		out[0] = typed.Expression
	case *FloatImmediate:
		out[0] = typed.Expression
	case *Memory:
		out[0], out[1] = typed.Symbol, typed.Offset
		return len(out)
	case *LabelReference:
		out[0] = typed.Offset
	case *BranchOffset:
		out[0] = typed.Offset
	case *VectorLengthMultiple:
		out[0] = typed.Operand
	case *DataAddress:
		out[0] = typed.Memory
	default:
		return 0
	}
	return 1
}

// expressionChildren stores the direct children of expression, including nil entries.
//
// Takes expression (Expression) which must be a non-nil parent.
// Takes out (*[2]Node) which receives the children.
//
// Returns int which counts the entries written to out.
func expressionChildren(expression Expression, out *[2]Node) int {
	switch typed := expression.(type) {
	case *UnaryExpression:
		out[0] = typed.Operand
	case *BinaryExpression:
		out[0], out[1] = typed.Left, typed.Right
		return len(out)
	case *ParenExpression:
		out[0] = typed.Inner
	default:
		return 0
	}
	return 1
}
