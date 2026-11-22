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
	"piko.sh/asmast/ast"
)

const (
	// initialSlabSize sets the number of nodes in the first chunk.
	initialSlabSize = 8

	// initialOperandSlabSize is the first chunk size of the operand slice slab.
	initialOperandSlabSize = 16

	// maximumSmallNodeSlab limits the number of larger nodes per chunk.
	maximumSmallNodeSlab = 32

	// maximumCompactNodeSlab limits the number of compact nodes per chunk.
	maximumCompactNodeSlab = 64

	// maximumOperandSlab limits the number of operand slots per chunk.
	maximumOperandSlab = 128

	// slabGrowthFactor doubles each chunk until it reaches its maximum size.
	slabGrowthFactor = 2
)

var (
	// emptyOperands is a shared empty, zero-capacity slice for zero-operand statements.
	emptyOperands = []ast.Operand{}
)

// slab allocates values in bounded chunks to limit how much memory one retained node
// keeps alive.
type slab[T any] struct {
	// chunk holds the unused tail of the current backing array.
	chunk []T

	// nextSize is the size of the next chunk to allocate.
	nextSize int

	// maximumSize caps chunk growth for this node type.
	maximumSize int
}

// newSlab builds an empty slab with progressive chunk growth up to maximumSize.
//
// Takes maximumSize (int) which caps the chunk length.
//
// Returns slab[T] which starts empty and allocates on first use.
func newSlab[T any](maximumSize int) slab[T] {
	return slab[T]{
		chunk:       nil,
		nextSize:    initialSlabSize,
		maximumSize: maximumSize,
	}
}

// next returns a pointer to the next zero-initialised slot in the slab.
//
// Returns *T which points to the newly allocated slot.
func (s *slab[T]) next() *T {
	if len(s.chunk) == 0 {
		size := s.nextSize
		if size <= 0 {
			size = initialSlabSize
		}
		s.chunk = make([]T, size)
		s.nextSize = min(size*slabGrowthFactor, s.maximumSize)
	}
	slot := &s.chunk[0]
	s.chunk = s.chunk[1:]
	return slot
}

// nodeArena owns the per-parse slabs for the highest-volume AST node types.
type nodeArena struct {
	// operandChunk holds unused operand slice slots.
	operandChunk []ast.Operand

	// instructions allocates ast.Instruction nodes.
	instructions slab[ast.Instruction]

	// labels allocates ast.Label nodes.
	labels slab[ast.Label]

	// registers allocates ast.Register nodes.
	registers slab[ast.Register]

	// extendedRegisters allocates ast.ExtendedRegister nodes.
	extendedRegisters slab[ast.ExtendedRegister]

	// memories allocates ast.Memory nodes.
	memories slab[ast.Memory]

	// references allocates ast.RegisterReference nodes for memory and shift operands.
	references slab[ast.RegisterReference]

	// immediates allocates ast.Immediate nodes.
	immediates slab[ast.Immediate]

	// labelReferences allocates ast.LabelReference nodes.
	labelReferences slab[ast.LabelReference]

	// branchOffsets allocates ast.BranchOffset nodes.
	branchOffsets slab[ast.BranchOffset]

	// badOperands allocates ast.BadOperand nodes.
	badOperands slab[ast.BadOperand]

	// symbols allocates ast.Symbol nodes.
	symbols slab[ast.Symbol]

	// integers allocates ast.IntegerLiteral nodes.
	integers slab[ast.IntegerLiteral]

	// binaryExpressions allocates ast.BinaryExpression nodes.
	binaryExpressions slab[ast.BinaryExpression]

	// unaryExpressions allocates ast.UnaryExpression nodes.
	unaryExpressions slab[ast.UnaryExpression]

	// parens allocates ast.ParenExpression nodes.
	parens slab[ast.ParenExpression]

	// texts allocates ast.Text pseudo-instructions.
	texts slab[ast.Text]

	// frameSizes allocates ast.FrameSize operands.
	frameSizes slab[ast.FrameSize]

	// dataStatements allocates ast.Data pseudo-instructions.
	dataStatements slab[ast.Data]

	// dataAddresses allocates ast.DataAddress operands.
	dataAddresses slab[ast.DataAddress]

	// globls allocates ast.Globl pseudo-instructions.
	globls slab[ast.Globl]

	// operandNextSize is the size of the next operand chunk to allocate.
	operandNextSize int
}

// newNodeArena builds an empty arena whose slabs allocate lazily on first use.
//
// Returns nodeArena which is ready for one parse run.
func newNodeArena() nodeArena {
	return nodeArena{
		operandChunk:      nil,
		instructions:      newSlab[ast.Instruction](maximumSmallNodeSlab),
		labels:            newSlab[ast.Label](maximumSmallNodeSlab),
		registers:         newSlab[ast.Register](maximumCompactNodeSlab),
		extendedRegisters: newSlab[ast.ExtendedRegister](maximumSmallNodeSlab),
		memories:          newSlab[ast.Memory](maximumSmallNodeSlab),
		references:        newSlab[ast.RegisterReference](maximumCompactNodeSlab),
		immediates:        newSlab[ast.Immediate](maximumCompactNodeSlab),
		labelReferences:   newSlab[ast.LabelReference](maximumSmallNodeSlab),
		branchOffsets:     newSlab[ast.BranchOffset](maximumCompactNodeSlab),
		badOperands:       newSlab[ast.BadOperand](maximumCompactNodeSlab),
		symbols:           newSlab[ast.Symbol](maximumSmallNodeSlab),
		integers:          newSlab[ast.IntegerLiteral](maximumCompactNodeSlab),
		binaryExpressions: newSlab[ast.BinaryExpression](maximumSmallNodeSlab),
		unaryExpressions:  newSlab[ast.UnaryExpression](maximumSmallNodeSlab),
		parens:            newSlab[ast.ParenExpression](maximumCompactNodeSlab),
		texts:             newSlab[ast.Text](maximumSmallNodeSlab),
		frameSizes:        newSlab[ast.FrameSize](maximumCompactNodeSlab),
		dataStatements:    newSlab[ast.Data](maximumSmallNodeSlab),
		dataAddresses:     newSlab[ast.DataAddress](maximumSmallNodeSlab),
		globls:            newSlab[ast.Globl](maximumSmallNodeSlab),
		operandNextSize:   initialOperandSlabSize,
	}
}

// operands reserves a slice that cannot grow into neighbouring operands. Requests above
// maximumOperandSlab use a separate backing array.
//
// Takes count (int) which is the required capacity.
//
// Returns []ast.Operand which has length zero and capacity max(count, 0).
func (a *nodeArena) operands(count int) []ast.Operand {
	if count <= 0 {
		return emptyOperands
	}
	if count > maximumOperandSlab {
		return make([]ast.Operand, 0, count)
	}
	if len(a.operandChunk) < count {
		size := max(a.operandNextSize, count)
		a.operandChunk = make([]ast.Operand, size)
		a.operandNextSize = min(size*slabGrowthFactor, maximumOperandSlab)
	}
	slice := a.operandChunk[:0:count]
	a.operandChunk = a.operandChunk[count:]
	return slice
}

// registerReference copies reference into the slab and returns a pointer to it.
//
// Takes reference (ast.RegisterReference) which is the register reference to store.
//
// Returns *ast.RegisterReference which points to the stored copy.
func (a *nodeArena) registerReference(reference ast.RegisterReference) *ast.RegisterReference {
	slot := a.references.next()
	*slot = reference
	return slot
}
