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
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"piko.sh/asmast/internal/include"
)

const (
	// defineMinimumFields is the minimum number of whitespace-separated tokens in a "#define
	// NAME VALUE" line.
	defineMinimumFields = 3
)

// textFlagEntry pairs a textflag.h constant name with its bit value.
type textFlagEntry struct {
	// name is the constant name, such as "NOSPLIT".
	name string

	// value is the numeric value.
	value int64
}

// textFlagSet holds the flags textflag.h defines.
type textFlagSet struct {
	// byName maps flag names to values.
	byName map[string]int64

	// sorted holds the flag entries sorted by value then name.
	sorted []textFlagEntry
}

var (
	// errTextFlags marks failures to read or scan the bundled textflag.h.
	errTextFlags = errors.New("resolve: reading textflag.h")

	// textFlagTable parses the bundled textflag.h once.
	textFlagTable = sync.OnceValues(func() (textFlagSet, error) {
		return loadTextFlags(include.Read)
	})
)

// TextFlags returns a copy of the TEXT and GLOBL flags defined by the bundled textflag.h,
// such as NOSPLIT=4 and NOFRAME=512.
//
// Returns map[string]int64 which maps names to values.
// Returns error which reports a failure to read or scan textflag.h.
func TextFlags() (map[string]int64, error) {
	flags, err := textFlagTable()
	if err != nil {
		return nil, err
	}
	return maps.Clone(flags.byName), nil
}

// textFlagsLookup returns one flag value without copying the map.
//
// Takes name (string) which is the flag name.
//
// Returns int64 which is the flag bit.
// Returns bool which is true when found, and false when the name is unknown or the table
// failed to load.
func textFlagsLookup(name string) (int64, bool) {
	flags, err := textFlagTable()
	if err != nil {
		return 0, false
	}
	value, ok := flags.byName[name]
	return value, ok
}

// flagNames decodes a flags value into textflag.h names, in bit order.
//
// Takes value (int64) which is the flags value.
//
// Returns []string which lists the set flags, or nil if none match or the table fails to
// load.
func flagNames(value int64) []string {
	flags, err := textFlagTable()
	if err != nil {
		return nil
	}
	var names []string
	for _, current := range flags.sorted {
		if value&current.value != 0 {
			names = append(names, current.name)
		}
	}
	return names
}

// loadTextFlags reads and parses textflag.h.
//
// Takes read (func(string) ([]byte, error)) which reads a bundled header.
//
// Returns textFlagSet which holds the flags.
// Returns error which wraps errTextFlags when the header cannot be read or scanned.
func loadTextFlags(read func(string) ([]byte, error)) (textFlagSet, error) {
	var none textFlagSet
	content, err := read("textflag.h")
	if err != nil {
		return none, fmt.Errorf("%w: %w", errTextFlags, err)
	}
	byName, err := parseTextFlags(content)
	if err != nil {
		return none, err
	}
	return textFlagSet{byName: byName, sorted: sortTextFlags(byName)}, nil
}

// parseTextFlags extracts #define NAME VALUE entries from textflag.h.
//
// Takes content ([]byte) which is the header content.
//
// Returns map[string]int64 which maps flag names to values.
// Returns error which wraps errTextFlags when the content cannot be scanned.
func parseTextFlags(content []byte) (map[string]int64, error) {
	parsed := map[string]int64{}
	lines := bufio.NewScanner(bytes.NewReader(content))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < defineMinimumFields || fields[0] != "#define" {
			continue
		}
		if value, err := strconv.ParseInt(fields[2], 0, 64); err == nil {
			parsed[fields[1]] = value
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", errTextFlags, err)
	}
	return parsed, nil
}

// sortTextFlags orders flag entries by value ascending, then name ascending.
//
// Takes flags (map[string]int64) which holds the parsed flags.
//
// Returns []textFlagEntry which contains the sorted flags.
func sortTextFlags(flags map[string]int64) []textFlagEntry {
	entries := make([]textFlagEntry, 0, len(flags))
	for name, bit := range flags {
		entries = append(entries, textFlagEntry{name: name, value: bit})
	}
	slices.SortFunc(entries, func(left, right textFlagEntry) int {
		return cmp.Or(cmp.Compare(left.value, right.value), cmp.Compare(left.name, right.name))
	})
	return entries
}
