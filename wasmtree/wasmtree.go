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

package wasmtree

import (
	"fmt"
	"slices"

	"piko.sh/asmast/ast"
	"piko.sh/asmast/diag"
	"piko.sh/asmast/resolve"
	"piko.sh/asmast/source"
	"piko.sh/safeconv"
)

const (
	// CodeStructure is the code of every structure diagnostic.
	CodeStructure diag.Code = "ASM700"

	// DefaultMaximumNesting limits block depth within each function by default.
	DefaultMaximumNesting = 1 << 16
)

// Kind classifies a block.
type Kind uint8

const (
	// KindFunction is the function body, the root of a tree.
	KindFunction Kind = iota

	// KindBlock is a Block, whose branch target is its end.
	KindBlock

	// KindLoop is a Loop, whose branch target is its start.
	KindLoop

	// KindIf is an If, with an optional Else.
	KindIf

	// KindTryTable is a TryTable exception-handling block.
	KindTryTable
)

var (
	// kindNames names each kind, indexed by Kind.
	kindNames = [...]string{
		KindFunction: "function",
		KindBlock:    "Block",
		KindLoop:     "Loop",
		KindIf:       "If",
		KindTryTable: "TryTable",
	}
)

// Option configures Build and BuildFunction.
type Option func(*settings)

// String names the kind.
//
// Returns string which names the kind or shows an unknown kind as kind(n).
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

// Block is one structured block.
type Block struct {
	// Start points to the opening Block, Loop, If or TryTable and is nil for the function
	// body.
	Start *ast.Instruction

	// Else is the Else instruction of an If, nil when there is none.
	Else *ast.Instruction

	// End points to the matching End and is nil for the function body or an unclosed block.
	End *ast.Instruction

	// Parent is the enclosing block, nil for the function body.
	Parent *Block

	// Labels holds the labels attached to Start.
	Labels []string

	// Children holds the nested blocks in order.
	Children []*Block

	// Instructions holds the instructions directly inside the block, excluding those of
	// nested blocks and the structural instructions themselves.
	Instructions []*ast.Instruction

	// Depth counts enclosing blocks from zero at the function body.
	Depth int

	// Kind classifies the block.
	Kind Kind
}

// Branch describes one target operand of Br, BrIf or BrTable.
type Branch struct {
	// Instruction is the branch instruction.
	Instruction *ast.Instruction

	// Target points to the destination block and is nil for the function body or an
	// unresolved target.
	Target *Block

	// Label is the label operand, "" for an explicit depth.
	Label string

	// Depth counts levels outward from the current block or holds -1 for an unresolved
	// target.
	Depth int
}

// Tree is the block structure of one function.
type Tree struct {
	// Function is the resolved function.
	Function *resolve.Function

	// Root is the function body.
	Root *Block

	// Branches lists target operands in source order, including unresolved targets.
	Branches []Branch

	// Diagnostics holds structure problems.
	Diagnostics diag.List
}

// settings holds the build configuration.
type settings struct {
	// maximumNesting caps block nesting within one function.
	maximumNesting int
}

// builder tracks open blocks and branch targets for one function.
type builder struct {
	// file is the parsed file.
	file *ast.File

	// tree is the tree being built.
	tree *Tree

	// current is the innermost open block.
	current *Block

	// enclosing lists open blocks from the function body to the current block.
	enclosing []*Block

	// labelBlocks maps labels to the blocks they mark.
	labelBlocks map[string]*Block

	// pendingLabels holds labels waiting for the next instruction.
	pendingLabels []string

	// unresolved lists labelled branch indexes to check for missing targets.
	unresolved []int

	// maximumNesting caps the depth of open blocks.
	maximumNesting int

	// stopped prevents further processing after the nesting limit is exceeded.
	stopped bool
}

// statement adds one statement to the tree.
//
// Takes statement (ast.Statement) which comes next in the function body.
func (b *builder) statement(statement ast.Statement) {
	if ast.IsNil(statement) {
		return
	}
	if label, ok := statement.(*ast.Label); ok {
		b.pendingLabels = append(b.pendingLabels, label.Name)
		return
	}
	instruction, ok := statement.(*ast.Instruction)
	if !ok {
		b.markNonBlockLabels(b.pendingLabels)
		b.pendingLabels = nil
		return
	}
	labels := b.pendingLabels
	b.pendingLabels = nil
	switch instruction.Canonical {
	case "Block", "Loop", "If", "TryTable":
		b.open(instruction, labels)
	case "Else":
		b.markNonBlockLabels(labels)
		b.elseClause(instruction)
	case "End":
		b.markNonBlockLabels(labels)
		b.end(instruction)
	default:
		b.current.Instructions = append(b.current.Instructions, instruction)
		b.markNonBlockLabels(labels)
		b.branch(instruction)
	}
}

// markNonBlockLabels records labels attached to statements that do not open a block.
//
// Takes labels ([]string) which are the pending labels.
func (b *builder) markNonBlockLabels(labels []string) {
	for _, label := range labels {
		b.labelBlocks[label] = nil
	}
}

// open starts a nested block.
//
// Takes instruction (*ast.Instruction) which is the Block, Loop, If or TryTable.
// Takes labels ([]string) which are the labels attached to it.
func (b *builder) open(instruction *ast.Instruction, labels []string) {
	kind := KindBlock
	switch instruction.Canonical {
	case "Loop":
		kind = KindLoop
	case "If":
		kind = KindIf
	case "TryTable":
		kind = KindTryTable
	}
	if b.current.Depth >= b.maximumNesting {
		b.report(instruction, fmt.Sprintf("block nesting exceeds %d levels; raise it with wasmtree.WithMaximumNesting", b.maximumNesting))
		b.stopped = true
		return
	}
	block := &Block{Start: instruction, Else: nil, End: nil, Parent: b.current, Labels: labels, Children: nil, Instructions: nil, Depth: b.current.Depth + 1, Kind: kind}
	b.current.Children = append(b.current.Children, block)
	b.current = block
	b.enclosing = append(b.enclosing, block)
	for _, label := range labels {
		b.labelBlocks[label] = block
	}
}

// elseClause records an Else in the innermost If.
//
// Takes instruction (*ast.Instruction) which is the Else.
func (b *builder) elseClause(instruction *ast.Instruction) {
	switch {
	case b.current.Kind != KindIf:
		b.report(instruction, "Else outside If")
	case b.current.Else != nil:
		b.report(instruction, "second Else in If")
	default:
		b.current.Else = instruction
	}
}

// end closes the innermost block.
//
// Takes instruction (*ast.Instruction) which is the End.
func (b *builder) end(instruction *ast.Instruction) {
	if b.current.Parent == nil {
		b.report(instruction, "End without matching Block, Loop or If")
		return
	}
	b.current.End = instruction
	b.current = b.current.Parent
	b.enclosing = b.enclosing[:len(b.enclosing)-1]
}

// branch records each label or depth operand of Br, BrIf or BrTable. Depth diagnostics
// interpret unsigned operands as signed 64-bit integers to match the Go assembler.
//
// Takes instruction (*ast.Instruction) which supplies the branch targets.
func (b *builder) branch(instruction *ast.Instruction) {
	switch instruction.Canonical {
	case "Br", "BrIf", "BrTable":
	default:
		return
	}
	for _, operand := range instruction.Operands {
		switch typed := operand.(type) {
		case *ast.LabelReference:
			b.tree.Branches = append(b.tree.Branches, Branch{Instruction: instruction, Target: nil, Label: typed.Name, Depth: -1})
			b.unresolved = append(b.unresolved, len(b.tree.Branches)-1)
			b.resolveOpen(len(b.tree.Branches) - 1)
		case *ast.Immediate:
			if typed.Value > safeconv.IntToUint64(b.current.Depth) {
				b.report(instruction, fmt.Sprintf("branch depth %d exceeds block nesting %d", safeconv.Uint64ToInt64Reinterpret(typed.Value), b.current.Depth))
				b.tree.Branches = append(b.tree.Branches, Branch{Instruction: instruction, Target: nil, Label: "", Depth: -1})
				continue
			}
			depth := safeconv.Uint64ToInt(typed.Value)
			b.tree.Branches = append(b.tree.Branches, Branch{Instruction: instruction, Target: b.ancestor(depth), Label: "", Depth: depth})
		}
	}
}

// resolveOpen sets the target and depth when the label names an open block.
//
// Takes index (int) which is the branch index.
func (b *builder) resolveOpen(index int) {
	branch := &b.tree.Branches[index]
	target, known := b.labelBlocks[branch.Label]
	if !known || target == nil || target.End != nil {
		return
	}
	branch.Target = target
	branch.Depth = b.current.Depth - target.Depth
}

// ancestor finds an enclosing block by relative depth.
//
// Takes depth (int) which is the number of levels to go up, at most the current depth.
//
// Returns *Block which is nil for the function body or an invalid depth.
func (b *builder) ancestor(depth int) *Block {
	index := len(b.enclosing) - 1 - depth
	if index < 0 || index >= len(b.enclosing) || b.enclosing[index].Kind == KindFunction {
		return nil
	}
	return b.enclosing[index]
}

// finish reports unclosed blocks and unresolved labels unless the nesting limit
// interrupted the build.
func (b *builder) finish() {
	b.markNonBlockLabels(b.pendingLabels)
	b.pendingLabels = nil
	if b.stopped {
		return
	}
	for open := b.current; open.Parent != nil; open = open.Parent {
		b.report(open.Start, fmt.Sprintf("%s without End", open.Kind))
	}
	for _, index := range b.unresolved {
		branch := b.tree.Branches[index]
		if branch.Target != nil {
			continue
		}
		target, known := b.labelBlocks[branch.Label]
		switch {
		case !known:
			b.report(branch.Instruction, fmt.Sprintf("branch to unknown label %s", branch.Label))
		case target == nil:
			b.report(branch.Instruction, fmt.Sprintf("label not at block: %s", branch.Label))
		default:
			b.report(branch.Instruction, fmt.Sprintf("branch to label %s outside its block", branch.Label))
		}
	}
}

// report records a structure diagnostic.
//
// Takes node (ast.Node) which is where the problem is.
// Takes message (string) which describes it.
func (b *builder) report(node ast.Node, message string) {
	location := source.Location{File: nil, Span: source.Span{Start: 0, End: 0}}
	if node != nil {
		location = b.file.Location(node)
	}
	b.tree.Diagnostics = append(b.tree.Diagnostics, diag.Diagnostic{
		Location: location,
		Code:     CodeStructure,
		Message:  message,
		Related:  nil,
		Severity: diag.SeverityError,
		Stage:    diag.StageStructure,
	})
}

// WithMaximumNesting limits block depth per function. Exceeding the limit adds a
// diagnostic and stops the build for that function.
//
// Takes maximum (int) which sets the limit when positive and leaves it unchanged
// otherwise.
//
// Returns Option which applies the cap.
func WithMaximumNesting(maximum int) Option {
	return func(current *settings) {
		if maximum > 0 {
			current.maximumNesting = maximum
		}
	}
}

// Build constructs a block tree for each function in a wasm file.
//
// Takes file (*ast.File) which is the parsed file.
// Takes options (...Option) which set the nesting cap.
//
// Returns []*Tree which lists the trees in function order or is nil for a nil file.
func Build(file *ast.File, options ...Option) []*Tree {
	if file == nil {
		return nil
	}
	program := resolve.Resolve(file)
	trees := make([]*Tree, 0, len(program.Functions))
	for _, function := range program.Functions {
		trees = append(trees, BuildFunction(file, function, options...))
	}
	return trees
}

// BuildFunction constructs a tree that shares instruction nodes with the function.
//
// Takes file (*ast.File) which is the parsed file.
// Takes function (*resolve.Function) which supplies the body to analyse.
// Takes options (...Option) which set the nesting cap.
//
// Returns *Tree which holds the blocks and diagnostics or just an empty root for a nil
// function.
func BuildFunction(file *ast.File, function *resolve.Function, options ...Option) *Tree {
	root := &Block{Start: nil, Else: nil, End: nil, Parent: nil, Labels: nil, Children: nil, Instructions: nil, Depth: 0, Kind: KindFunction}
	if function == nil {
		return &Tree{Function: nil, Root: root, Branches: nil, Diagnostics: nil}
	}
	current := settings{maximumNesting: DefaultMaximumNesting}
	for _, option := range options {
		if option != nil {
			option(&current)
		}
	}
	state := &builder{
		file:           file,
		tree:           &Tree{Function: function, Root: root, Branches: nil, Diagnostics: nil},
		current:        root,
		enclosing:      []*Block{root},
		labelBlocks:    map[string]*Block{},
		pendingLabels:  nil,
		unresolved:     nil,
		maximumNesting: current.maximumNesting,
		stopped:        false,
	}
	for _, statement := range function.Body {
		if state.stopped {
			break
		}
		state.statement(statement)
	}
	state.finish()
	return state.tree
}

// Walk visits blocks in depth-first order, parents before children. A nil block or
// visitor ends the walk immediately.
//
// Takes block (*Block) which is the root of the walk.
// Takes visit (func(*Block)) which is called for each block.
func Walk(block *Block, visit func(*Block)) {
	if block == nil || visit == nil {
		return
	}
	stack := []*Block{block}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == nil {
			continue
		}
		visit(current)
		for _, child := range slices.Backward(current.Children) {
			stack = append(stack, child)
		}
	}
}
