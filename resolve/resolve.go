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

package resolve

import (
	"strings"

	"piko.sh/asmast/ast"
)

// Symbol is a resolved symbol name.
type Symbol struct {
	// Name is the symbol as written, after substitution of the middle dot (U+00B7) and the
	// division slash (U+2215).
	Name string

	// Qualified is the symbol as the linker sees it, with the package prefix.
	Qualified string

	// ABI is the ABI selector, "" for the default ABI0.
	ABI string

	// Static is true for a file-local symbol written name<>.
	Static bool
}

// PackagePath returns the import path part of a qualified symbol, such as "runtime" for
// "runtime.memmove", or "" when the symbol has no package part.
//
// Returns string which is the package path.
func (s Symbol) PackagePath() string {
	lastSlash := -1
	bracketDepth := 0
	for index := range len(s.Qualified) {
		switch s.Qualified[index] {
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '/':
			if bracketDepth == 0 {
				lastSlash = index
			}
		}
	}
	tail := s.Qualified[lastSlash+1:]
	dot := strings.IndexByte(tail, '.')
	if dot <= 0 {
		return ""
	}
	return s.Qualified[:lastSlash+1+dot]
}

// LocalName returns the name without its package part, such as "memmove".
//
// Returns string which is the local name.
func (s Symbol) LocalName() string {
	if path := s.PackagePath(); path != "" {
		return s.Qualified[len(path)+1:]
	}
	return s.Qualified
}

// FrameReference is a reference to an argument or result through FP, such as a+8(FP).
type FrameReference struct {
	// Operand is the memory operand.
	Operand *ast.Memory

	// Statement contains the operand.
	Statement ast.Statement

	// Name is the argument name written before the offset.
	Name string

	// Offset is the byte offset from FP.
	Offset int64
}

// SymbolReference is a use of a symbol through SB in a statement.
type SymbolReference struct {
	// Operand is the operand naming the symbol.
	Operand ast.Operand

	// Statement contains the operand.
	Statement ast.Statement

	// Symbol is the referenced symbol.
	Symbol Symbol

	// Address is true when the symbol's address is taken, as in $sym(SB).
	Address bool
}

// Function is one TEXT symbol and its body.
type Function struct {
	// Text is the TEXT statement.
	Text *ast.Text

	// Labels maps each label defined in the function to its statement.
	Labels map[string]*ast.Label

	// Symbol is the function's symbol.
	Symbol Symbol

	// FlagNames lists the names of the set flags, such as NOSPLIT, in bit order.
	FlagNames []string

	// Body holds function statements, excluding DATA, GLOBL and labels for the next TEXT.
	Body []ast.Statement

	// FrameReferences holds the references to arguments and results through FP.
	FrameReferences []FrameReference

	// References holds the uses of symbols through SB.
	References []SymbolReference

	// Flags is the value of the flags operand.
	Flags int64

	// FrameSize is the local frame size, which may be negative to mean "no frame".
	FrameSize int64

	// ArgumentSize is the argument and result size, or ast.ArgumentSizeUnknown.
	ArgumentSize int64
}

// newFunction starts a function at a TEXT statement.
//
// Takes text (*ast.Text) which is the TEXT statement.
//
// Returns *Function which is the new function.
func newFunction(text *ast.Text) *Function {
	function := &Function{
		Text:            text,
		Labels:          map[string]*ast.Label{},
		Symbol:          symbolOf(text.Symbol),
		FlagNames:       flagNames(text.FlagsValue),
		Body:            nil,
		FrameReferences: nil,
		References:      nil,
		Flags:           text.FlagsValue,
		FrameSize:       0,
		ArgumentSize:    ast.ArgumentSizeUnknown,
	}
	if text.Frame != nil {
		function.FrameSize = text.Frame.Frame
		function.ArgumentSize = text.Frame.Arguments
	}
	return function
}

// HasFlag reports whether the named TEXT flag is set.
//
// Takes name (string) which is the flag name from textflag.h.
//
// Returns bool which is false if the flag is unset, unknown or unavailable because
// textflag.h failed to load.
func (f *Function) HasFlag(name string) bool {
	value, ok := textFlagsLookup(name)
	return ok && f.Flags&value != 0
}

// Instructions returns the machine instructions of the body in order.
//
// Returns []*ast.Instruction which points to the original instructions.
func (f *Function) Instructions() []*ast.Instruction {
	var instructions []*ast.Instruction
	for _, statement := range f.Body {
		if instruction, ok := statement.(*ast.Instruction); ok {
			instructions = append(instructions, instruction)
		}
	}
	return instructions
}

// add appends a statement to the function's body and indexes it.
//
// Takes statement (ast.Statement) which belongs to the current function.
func (f *Function) add(statement ast.Statement) {
	f.Body = append(f.Body, statement)
	if label, ok := statement.(*ast.Label); ok {
		f.Labels[label.Name] = label
		return
	}
	for _, operand := range ast.OperandsOf(statement) {
		f.index(statement, operand)
	}
}

// index records the frame and symbol references of an operand.
//
// Takes statement (ast.Statement) which holds the operand.
// Takes operand (ast.Operand) which may contain frame or symbol references.
func (f *Function) index(statement ast.Statement, operand ast.Operand) {
	if multiple, ok := operand.(*ast.VectorLengthMultiple); ok {
		operand = multiple.Operand
	}
	if address, ok := operand.(*ast.DataAddress); ok && address.Memory != nil {
		operand = address.Memory
	}
	memory, ok := operand.(*ast.Memory)
	if !ok || memory.Symbol == nil {
		return
	}
	switch memory.Pseudo {
	case "FP":
		f.FrameReferences = append(f.FrameReferences, FrameReference{Operand: memory, Statement: statement, Name: memory.Symbol.Name, Offset: memory.OffsetValue})
	case "SB":
		f.References = append(f.References, SymbolReference{Operand: memory, Statement: statement, Symbol: symbolOf(memory), Address: memory.Prefix == '$'})
	}
}

// DataSymbol groups a GLOBL declaration with its DATA initialisers.
type DataSymbol struct {
	// Globl is the GLOBL statement, nil when the file has DATA without GLOBL.
	Globl *ast.Globl

	// Symbol names the data being initialised.
	Symbol Symbol

	// FlagNames lists the names of the set flags.
	FlagNames []string

	// Data holds the DATA statements in order.
	Data []*ast.Data

	// Size is the size from GLOBL, zero without one.
	Size int64

	// Flags is the GLOBL flags value.
	Flags int64
}

// HasFlag reports whether the named GLOBL flag is set.
//
// Takes name (string) which is the flag name, such as RODATA.
//
// Returns bool which is false if the flag is unset, unknown or unavailable because
// textflag.h failed to load.
func (d *DataSymbol) HasFlag(name string) bool {
	value, ok := textFlagsLookup(name)
	return ok && d.Flags&value != 0
}

// Program is a resolved file.
type Program struct {
	// File is the parsed file.
	File *ast.File

	// Functions holds the functions in order.
	Functions []*Function

	// Data holds the data symbols in order of first appearance.
	Data []*DataSymbol

	// BadTexts holds the TEXT statements that failed to parse. The statements after one, up
	// to the next TEXT, belong to no function.
	BadTexts []*ast.BadStatement
}

// Function finds the first function matching a qualified or written name.
//
// Takes name (string) which is the name to look up.
//
// Returns *Function which is the function, or nil.
func (p *Program) Function(name string) *Function {
	for _, function := range p.Functions {
		if function.Symbol.Qualified == name || function.Symbol.Name == name {
			return function
		}
	}
	return nil
}

// addData records a GLOBL or DATA statement against its symbol.
//
// Takes data (map[string]*DataSymbol) which indexes the symbols by name.
// Takes statement (ast.Statement) which can be a GLOBL or DATA statement.
func (p *Program) addData(data map[string]*DataSymbol, statement ast.Statement) {
	switch typed := statement.(type) {
	case *ast.Globl:
		entry := p.dataSymbol(data, typed.Symbol)
		entry.Globl = typed
		entry.Size = typed.SizeValue
		entry.Flags = typed.FlagsValue
		entry.FlagNames = flagNames(typed.FlagsValue)
	case *ast.Data:
		if typed.Target != nil {
			entry := p.dataSymbol(data, typed.Target.Memory)
			entry.Data = append(entry.Data, typed)
		}
	}
}

// dataSymbol returns the entry for a data symbol, creating it on first use.
//
// Takes data (map[string]*DataSymbol) which indexes the entries.
// Takes memory (*ast.Memory) which names the symbol.
//
// Returns *DataSymbol which is the entry.
func (p *Program) dataSymbol(data map[string]*DataSymbol, memory *ast.Memory) *DataSymbol {
	symbol := symbolOf(memory)
	key := symbol.Qualified
	if symbol.Static {
		key += "<>"
	}
	if entry, ok := data[key]; ok {
		return entry
	}
	entry := &DataSymbol{Globl: nil, Symbol: symbol, FlagNames: nil, Data: nil, Size: 0, Flags: 0}
	data[key] = entry
	p.Data = append(p.Data, entry)
	return entry
}

// resolver accumulates functions and data symbols for one Resolve call.
type resolver struct {
	// program is the Program being constructed.
	program *Program

	// data indexes DataSymbol entries by symbol key.
	data map[string]*DataSymbol

	// current is the active Function, or nil before the first TEXT or after a bad TEXT.
	current *Function

	// pendingLabels holds labels seen before the next statement or TEXT.
	pendingLabels []*ast.Label
}

// statement incorporates one statement into the program.
//
// Takes statement (ast.Statement) which is the statement to process.
func (r *resolver) statement(statement ast.Statement) {
	switch typed := statement.(type) {
	case *ast.Text:
		r.startFunction(typed)
	case *ast.BadStatement:
		if typed.Mnemonic == "TEXT" {
			r.program.BadTexts = append(r.program.BadTexts, typed)
			r.current = nil
			r.pendingLabels = r.pendingLabels[:0]
			return
		}
		r.addToCurrent(statement)
	case *ast.Globl, *ast.Data:
		r.flushPending()
		r.program.addData(r.data, statement)
	case *ast.Label:
		r.pendingLabels = append(r.pendingLabels, typed)
	default:
		r.addToCurrent(statement)
	}
}

// startFunction begins a new function at text and attaches any pending labels to it.
//
// Takes text (*ast.Text) which is the TEXT statement.
func (r *resolver) startFunction(text *ast.Text) {
	r.current = newFunction(text)
	r.program.Functions = append(r.program.Functions, r.current)
	for _, label := range r.pendingLabels {
		r.current.Labels[label.Name] = label
	}
	r.pendingLabels = r.pendingLabels[:0]
}

// addToCurrent flushes pending labels and adds statement to the active function.
//
// Takes statement (ast.Statement) which is the statement to add.
func (r *resolver) addToCurrent(statement ast.Statement) {
	if r.current == nil {
		return
	}
	r.flushPending()
	r.current.add(statement)
}

// flushPending appends buffered labels to the active function.
func (r *resolver) flushPending() {
	if r.current == nil || len(r.pendingLabels) == 0 {
		return
	}
	for _, label := range r.pendingLabels {
		r.current.add(label)
	}
	r.pendingLabels = r.pendingLabels[:0]
}

// Resolve groups a file's statements into functions and data symbols.
//
// Takes file (*ast.File) which is the parsed file.
//
// Returns *Program which shares syntax nodes with file and is empty for nil input.
func Resolve(file *ast.File) *Program {
	program := &Program{File: file, Functions: nil, Data: nil, BadTexts: nil}
	if file == nil {
		return program
	}
	state := &resolver{program: program, data: map[string]*DataSymbol{}, current: nil, pendingLabels: nil}
	for _, statement := range file.Statements {
		state.statement(statement)
	}
	state.flushPending()
	return program
}

// symbolOf extracts the symbol of a memory operand.
//
// Takes memory (*ast.Memory) which is the operand, possibly nil.
//
// Returns Symbol which is the symbol, empty when there is none.
func symbolOf(memory *ast.Memory) Symbol {
	if memory == nil || memory.Symbol == nil {
		return Symbol{Name: "", Qualified: "", ABI: "", Static: false}
	}
	return Symbol{Name: memory.Symbol.Name, Qualified: memory.Symbol.Qualified, ABI: memory.Symbol.ABI, Static: memory.Symbol.Static}
}
