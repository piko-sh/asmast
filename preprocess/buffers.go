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

package preprocess

import (
	"slices"
	"sync"

	"piko.sh/asmast/source"
	"piko.sh/asmast/token"
)

const (
	// tokenPageSize is the number of tokens per scratch page.
	tokenPageSize = 1024

	// maximumPooledPages caps the scratch pages returned to the pool by one run.
	maximumPooledPages = 32

	// maximumPooledSubstitution limits how many substitution tokens a reader retains.
	maximumPooledSubstitution = 2048

	// initialExpansionSlab is the first chunk size for source.Expansion frames.
	initialExpansionSlab = 8

	// maximumExpansionSlab limits the number of expansion frames per chunk.
	maximumExpansionSlab = 64

	// expansionGrowthFactor doubles expansion chunks until reaching maximumExpansionSlab.
	expansionGrowthFactor = 2

	// initialMacroSlab is the first chunk size for Macro definitions.
	initialMacroSlab = 8

	// maximumMacroSlab limits the number of macro definitions per chunk.
	maximumMacroSlab = 32

	// initialMacroTokenSlab is the first chunk size for stored macro body tokens.
	initialMacroTokenSlab = 16

	// maximumMacroTokenSlab limits the number of macro body tokens per chunk.
	maximumMacroTokenSlab = 128
)

// tokenPage is one fixed-size scratch page used while collecting preprocessed tokens.
type tokenPage [tokenPageSize]token.Token

var (
	// tokenPages holds fixed-size scratch pages used while collecting preprocessed tokens.
	tokenPages = sync.Pool{
		New: func() any {
			return new(tokenPage)
		},
	}

	// commandLineOneFile is the shared source file for default -D NAME definitions.
	commandLineOneFile = source.NewFile(commandLineName, []byte("1"))

	// commandLineOneBody is the shared immutable body for -D NAME (value "1").
	commandLineOneBody = []token.Token{{
		File:      commandLineOneFile,
		Expansion: nil,
		Text:      "1",
		Span:      source.Span{Start: 0, End: 1},
		Kind:      token.Integer,
	}}
)

// tokenBuffer collects preprocessed tokens in fixed-size pooled pages and materialises a
// single exact-sized slice once preprocessing finishes.
type tokenBuffer struct {
	// current is the active page being filled.
	current *tokenPage

	// pages holds every scratch page allocated for this run in order.
	pages []*tokenPage

	// used is the number of tokens written into current.
	used int

	// total is the total number of tokens recorded across all pages.
	total int
}

// append records one token into the paged buffer.
//
// Takes item (token.Token) which is the token to record.
func (b *tokenBuffer) append(item token.Token) {
	if b.current == nil || b.used == tokenPageSize {
		page, ok := tokenPages.Get().(*tokenPage)
		if !ok || page == nil {
			page = new(tokenPage)
		}
		b.pages = append(b.pages, page)
		b.current = page
		b.used = 0
	}
	b.current[b.used] = item
	b.used++
	b.total++
}

// finish copies every recorded token into a single exact-sized slice and returns up to
// maximumPooledPages cleared scratch pages to the pool.
//
// Returns []token.Token which holds the collected tokens.
func (b *tokenBuffer) finish() []token.Token {
	if b.total == 0 {
		return nil
	}
	result := make([]token.Token, b.total)
	offset := 0
	lastIndex := len(b.pages) - 1
	for index, page := range b.pages {
		count := tokenPageSize
		if index == lastIndex {
			count = b.used
		}
		copy(result[offset:offset+count], page[:count])
		offset += count
		if index < maximumPooledPages {
			clear(page[:count])
			tokenPages.Put(page)
		}
	}
	b.pages = nil
	b.current = nil
	b.used = 0
	b.total = 0
	return result
}

// newExpansion records a macro invocation and its enclosing expansion.
//
// Takes parent (*source.Expansion) which is the enclosing expansion, or nil.
// Takes macro (*Macro) which is the macro being expanded.
// Takes site (token.Token) which is the macro name token at the invocation.
//
// Returns *source.Expansion which is the newly initialised expansion frame.
func (p *preprocessor) newExpansion(parent *source.Expansion, macro *Macro, site token.Token) *source.Expansion {
	if len(p.expansionChunk) == 0 {
		size := p.expansionNextSize
		if size <= 0 {
			size = initialExpansionSlab
		}
		p.expansionChunk = make([]source.Expansion, size)
		p.expansionNextSize = min(size*expansionGrowthFactor, maximumExpansionSlab)
	}
	frame := &p.expansionChunk[0]
	p.expansionChunk = p.expansionChunk[1:]
	*frame = source.Expansion{
		Parent:       parent,
		Macro:        macro.Name,
		Site:         site.Location(),
		Definition:   macro.Definition,
		ReportedLine: 0,
	}
	return frame
}

// newMacro stores the macro definition without copying the parameter or body slices.
//
// Takes name (string) which is the macro name.
// Takes parameters ([]string) which is nil for an object-like macro.
// Takes body ([]token.Token) which holds the replacement tokens.
// Takes definition (source.Location) which is where the macro was defined.
//
// Returns *Macro which points to the stored macro definition.
func (p *preprocessor) newMacro(name string, parameters []string, body []token.Token, definition source.Location) *Macro {
	if len(p.macroChunk) == 0 {
		size := p.macroNextSize
		if size <= 0 {
			size = initialMacroSlab
		}
		p.macroChunk = make([]Macro, size)
		p.macroNextSize = min(size*expansionGrowthFactor, maximumMacroSlab)
	}
	macro := &p.macroChunk[0]
	p.macroChunk = p.macroChunk[1:]
	*macro = Macro{Name: name, Parameters: parameters, Body: body, Definition: definition}
	return macro
}

// copyMacroBody copies replacement tokens so the parser can reuse its scratch buffer.
//
// Takes tokens ([]token.Token) which holds the parsed body tokens.
//
// Returns []token.Token which holds an independent copy, or nil for empty input.
func (p *preprocessor) copyMacroBody(tokens []token.Token) []token.Token {
	if len(tokens) == 0 {
		return nil
	}
	if len(tokens) > maximumMacroTokenSlab {
		return slices.Clone(tokens)
	}
	if len(p.macroTokenChunk) < len(tokens) {
		size := max(p.macroTokenNextSize, len(tokens))
		p.macroTokenChunk = make([]token.Token, size)
		p.macroTokenNextSize = min(size*expansionGrowthFactor, maximumMacroTokenSlab)
	}
	copied := p.macroTokenChunk[:len(tokens):len(tokens)]
	copy(copied, tokens)
	p.macroTokenChunk = p.macroTokenChunk[len(tokens):]
	return copied
}

// acquireReader borrows tokens for replay with the supplied expansion frame.
//
// Takes frame (*source.Expansion) which is the invocation frame.
// Takes tokens ([]token.Token) which holds the replacement tokens to replay.
// Takes site (token.Token) which is the macro name at the invocation.
//
// Returns *sliceReader which replays the tokens.
func (p *preprocessor) acquireReader(frame *source.Expansion, tokens []token.Token, site token.Token) *sliceReader {
	end := token.EOFToken(site.Location())
	end.Expansion = frame
	if count := len(p.freeReaders); count > 0 {
		pooled := p.freeReaders[count-1]
		p.freeReaders[count-1] = nil
		p.freeReaders = p.freeReaders[:count-1]
		pooled.end = end
		pooled.tokens = tokens
		pooled.frame = frame
		pooled.position = 0
		return pooled
	}
	return &sliceReader{end: end, tokens: tokens, buffer: nil, frame: frame, position: 0}
}

// releaseReader recycles an exhausted reader and drops oversized buffers.
//
// Takes exhausted (*sliceReader) which is the reader to recycle.
func (p *preprocessor) releaseReader(exhausted *sliceReader) {
	exhausted.tokens = nil
	exhausted.frame = nil
	exhausted.end = token.Token{File: nil, Expansion: nil, Text: "", Span: source.Span{Start: 0, End: 0}, Kind: 0}
	exhausted.position = 0
	if cap(exhausted.buffer) > maximumPooledSubstitution {
		exhausted.buffer = nil
	} else {
		clear(exhausted.buffer)
		exhausted.buffer = exhausted.buffer[:0]
	}
	p.freeReaders = append(p.freeReaders, exhausted)
}
