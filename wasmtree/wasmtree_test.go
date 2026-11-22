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

package wasmtree_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"piko.sh/asmast"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/resolve"
	"piko.sh/asmast/wasmtree"
)

func build(t *testing.T, source string) *wasmtree.Tree {
	t.Helper()
	file, err := asmast.ParseFile(t.Context(), "x_wasm.s", []byte(source))
	require.NoError(t, err)
	require.False(t, file.Diagnostics.HasErrors(), file.Diagnostics.String())
	trees := wasmtree.Build(file)
	require.Len(t, trees, 1)
	return trees[0]
}

func TestNestingAndLabelledBranches(t *testing.T) {
	t.Parallel()

	tree := build(t, `TEXT ·f(SB), 0, $0
outer:
	Block
inner:
		Loop
			Get R0
			BrIf inner
			Get R1
			BrIf outer
			Br $1
		End
	End
	RET
`)
	require.Empty(t, tree.Diagnostics)
	require.Len(t, tree.Root.Children, 1)
	outer := tree.Root.Children[0]
	assert.Equal(t, wasmtree.KindBlock, outer.Kind)
	assert.Equal(t, []string{"outer"}, outer.Labels)
	require.Len(t, outer.Children, 1)
	inner := outer.Children[0]
	assert.Equal(t, wasmtree.KindLoop, inner.Kind)
	assert.Equal(t, 2, inner.Depth)
	assert.Len(t, inner.Instructions, 5)

	require.Len(t, tree.Branches, 3)
	assert.Equal(t, 0, tree.Branches[0].Depth)
	assert.Same(t, inner, tree.Branches[0].Target)
	assert.Equal(t, 1, tree.Branches[1].Depth)
	assert.Same(t, outer, tree.Branches[1].Target)
	assert.Equal(t, 1, tree.Branches[2].Depth)
	assert.Same(t, outer, tree.Branches[2].Target)
}

func TestIfElse(t *testing.T) {
	t.Parallel()

	tree := build(t, "TEXT ·f(SB), 0, $0\n\tGet R0\n\tIf\n\tNop\n\tElse\n\tNop\n\tEnd\n\tRET\n")
	require.Empty(t, tree.Diagnostics)
	block := tree.Root.Children[0]
	assert.Equal(t, wasmtree.KindIf, block.Kind)
	assert.NotNil(t, block.Else)
	assert.NotNil(t, block.End)
}

func TestStructureDiagnostics(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		body    string
		message string
	}{
		{name: "unclosed", body: "\tBlock\n\tRET\n", message: "Block without End"},
		{name: "stray end", body: "\tEnd\n\tRET\n", message: "End without matching Block, Loop or If"},
		{name: "else outside if", body: "\tBlock\n\tElse\n\tEnd\n\tRET\n", message: "Else outside If"},
		{name: "label not at block", body: "here:\n\tNop\n\tBlock\n\tBr here\n\tEnd\n\tRET\n", message: "label not at block: here"},
		{name: "branch outside closed block", body: "done:\n\tBlock\n\tNop\n\tEnd\n\tBlock\n\tBr done\n\tEnd\n\tRET\n", message: "branch to label done outside its block"},
		{name: "label before end", body: "\tBlock\n\tBr trailing\ntrailing:\n\tEnd\n\tRET\n", message: "label not at block: trailing"},
		{name: "excess explicit branch depth", body: "\tBlock\n\tBr $5\n\tEnd\n\tRET\n", message: "branch depth 5 exceeds block nesting 1"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tree := build(t, "TEXT ·f(SB), 0, $0\n"+testCase.body)
			require.NotEmpty(t, tree.Diagnostics)
			assert.Contains(t, tree.Diagnostics[0].Message, testCase.message)
		})
	}
}

func TestNilSafetyAndIterativeWalk(t *testing.T) {
	t.Parallel()

	assert.Nil(t, wasmtree.Build(nil))
	empty := wasmtree.BuildFunction(nil, nil)
	require.NotNil(t, empty)
	assert.NotNil(t, empty.Root)

	wasmtree.Walk(nil, func(*wasmtree.Block) { assert.Fail(t, "must not be called") })
	wasmtree.Walk(empty.Root, nil)

	tree := build(t, "TEXT ·f(SB), 0, $0\n\tBlock\n\tLoop\n\tEnd\n\tEnd\n\tRET\n")
	var kinds []wasmtree.Kind
	wasmtree.Walk(tree.Root, func(block *wasmtree.Block) {
		kinds = append(kinds, block.Kind)
	})
	assert.Equal(t, []wasmtree.Kind{wasmtree.KindFunction, wasmtree.KindBlock, wasmtree.KindLoop}, kinds)
}

func TestDeeplyNestedBranchesResolveToTheirOutermostBlock(t *testing.T) {
	t.Parallel()

	const depth = 40000
	var builder strings.Builder
	builder.WriteString("TEXT ·f(SB), $0\nouter:\n\tBlock\n")
	builder.WriteString(strings.Repeat("\tBlock\n", depth))
	builder.WriteString(strings.Repeat("\tBr outer\n", depth))
	builder.WriteString(strings.Repeat("\tEnd\n", depth+1))
	builder.WriteString("\tRET\n")
	file, err := asmast.ParseFile(t.Context(), "x_wasm.s", []byte(builder.String()))
	require.NoError(t, err)
	trees := wasmtree.Build(file)
	require.Len(t, trees, 1)
	assert.Empty(t, trees[0].Diagnostics)
	require.Len(t, trees[0].Branches, depth)
	assert.Equal(t, depth, trees[0].Branches[0].Depth)
	assert.Equal(t, 1, trees[0].Branches[0].Target.Depth)
}

func TestNestingPastTheCapIsReportedOnce(t *testing.T) {
	t.Parallel()

	source := "TEXT ·f(SB), $0\n" + strings.Repeat("\tBlock\n", 5) + strings.Repeat("\tEnd\n", 5) + "\tRET\n"
	file, err := asmast.ParseFile(t.Context(), "x_wasm.s", []byte(source))
	require.NoError(t, err)
	trees := wasmtree.Build(file, wasmtree.WithMaximumNesting(3), nil)
	require.Len(t, trees, 1)
	require.Len(t, trees[0].Diagnostics, 1)
	assert.Equal(t, "block nesting exceeds 3 levels; raise it with wasmtree.WithMaximumNesting", trees[0].Diagnostics[0].Message)

	unlimited := wasmtree.Build(file, wasmtree.WithMaximumNesting(0))
	assert.Empty(t, unlimited[0].Diagnostics, "zero keeps the default")
}

func TestTypedNilStatementsAreSkipped(t *testing.T) {
	t.Parallel()

	file, err := asmast.ParseFile(t.Context(), "x_wasm.s", []byte("TEXT ·f(SB), 0, $0\n\tBlock\n\tEnd\n\tRET\n"))
	require.NoError(t, err)
	program := resolve.Resolve(file)
	require.Len(t, program.Functions, 1)
	function := *program.Functions[0]
	function.Body = append([]ast.Statement{(*ast.Instruction)(nil), (*ast.Label)(nil), nil}, function.Body...)
	tree := wasmtree.BuildFunction(file, &function)
	assert.Empty(t, tree.Diagnostics)
	require.Len(t, tree.Root.Children, 1)
	assert.Equal(t, wasmtree.KindBlock, tree.Root.Children[0].Kind)
}
