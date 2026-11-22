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

package arch

import (
	"slices"
)

const (
	// constFrameFixed names the reserved space below the local variables in a frame.
	constFrameFixed = "FRAME_FIXED"

	// constNoFrame names the TEXT frame size that selects NOFRAME.
	constNoFrame = "NOFRAME_VALUE"

	// constStackSmall names the frame below which a leaf may skip the stack check.
	constStackSmall = "STACK_SMALL"

	// constStackBig names the frame above which the stack check compares differently.
	constStackBig = "STACK_BIG"

	// constNosplitBase names the base stack allowance for a NOSPLIT call chain.
	constNosplitBase = "STACK_NOSPLIT_BASE"

	// constAutoNosplit names the flag for skipping stack checks in small leaf frames.
	constAutoNosplit = "AUTO_NOSPLIT_LEAF"

	// constFramePointer names the flag for architectures with a frame pointer.
	constFramePointer = "FRAME_POINTER"

	// arm64FramePointerReserve is the extra 8 bytes the Go linker reserves below SP on arm64
	// for the saved frame pointer (cmd/link/internal/ld/stackcheck.go).
	arm64FramePointerReserve = 8
)

// Role names a register the toolchain gives a fixed job on an architecture.
type Role string

const (
	// RoleSP is the hardware stack pointer.
	RoleSP Role = "ROLE_SP"

	// RoleG is the register that holds the current goroutine.
	RoleG Role = "ROLE_G"

	// RoleTmp is the scratch register the assembler uses to expand instructions.
	RoleTmp Role = "ROLE_TMP"

	// RoleTmp2 is a second scratch register, on s390x.
	RoleTmp2 Role = "ROLE_TMP2"

	// RoleLink is the link register that holds the return address, on architectures that
	// have one.
	RoleLink Role = "ROLE_LINK"

	// RoleContext is the closure context register.
	RoleContext Role = "ROLE_CTXT"

	// RoleFramePointer is the frame pointer the toolchain maintains, on amd64 and arm64.
	RoleFramePointer Role = "ROLE_FP"
)

// RoleRegister returns the name the assembler prints for the register that has a role.
//
// Takes role (Role) which identifies the register by its purpose.
//
// Returns string which is the register's printed name.
// Returns bool which reports whether the role resolves to a printed name.
func (t *Tables) RoleRegister(role Role) (string, bool) {
	number, err := t.Constant(string(role))
	if err != nil {
		return "", false
	}
	name, ok := t.RegisterNames[number]
	return name, ok
}

// RoleNames lists all aliases and the printed name for the register with the given role.
//
// Takes role (Role) which identifies the register by its purpose.
//
// Returns []string which lists the names in sorted order, or nil if none are known.
func (t *Tables) RoleNames(role Role) []string {
	number, err := t.Constant(string(role))
	if err != nil {
		return nil
	}
	var names []string
	for name, register := range t.Registers {
		if register == number {
			names = append(names, name)
		}
	}
	if printed, found := t.RegisterNames[number]; found && !slices.Contains(names, printed) {
		names = append(names, printed)
	}
	slices.Sort(names)
	return names
}

// FixedFrameSize returns the bytes the toolchain reserves at the bottom of every frame,
// such as the saved link register.
//
// Returns int64 which gives the size in bytes, or zero if absent.
func (t *Tables) FixedFrameSize() int64 {
	value, _ := t.frameConstant(constFrameFixed)
	return value
}

// NoFrameValue returns the TEXT frame size that means NOFRAME on the architecture.
//
// Returns int64 which is the value.
// Returns bool which is false when no frame size selects NOFRAME.
func (t *Tables) NoFrameValue() (int64, bool) {
	return t.frameConstant(constNoFrame)
}

// StackSmall returns the frame size below which a leaf may skip the stack check.
//
// Returns int64 which gives the threshold in bytes, or zero if absent.
func (t *Tables) StackSmall() int64 {
	value, _ := t.frameConstant(constStackSmall)
	return value
}

// StackBig returns the frame size above which the prologue compares against the guard
// differently.
//
// Returns int64 which gives the threshold in bytes, or zero if absent.
func (t *Tables) StackBig() int64 {
	value, _ := t.frameConstant(constStackBig)
	return value
}

// AutoNosplitLeaf reports whether the assembler omits the stack check of a leaf whose
// frame is below StackSmall.
//
// Returns bool which is true on amd64, arm64, loong64, ppc64 and s390x.
func (t *Tables) AutoNosplitLeaf() bool {
	value, _ := t.frameConstant(constAutoNosplit)
	return value == 1
}

// FramePointer reports whether the toolchain maintains a frame pointer.
//
// Returns bool which is true on amd64 and arm64.
func (t *Tables) FramePointer() bool {
	value, _ := t.frameConstant(constFramePointer)
	return value == 1
}

// NosplitLimit computes the stack space available to a chain of NOSPLIT functions.
//
// AIX, OpenBSD and race builds each add one base allowance to the usual limit. The limit
// excludes one pointer for the call on targets without a link register and eight bytes
// for the saved frame pointer on arm64.
//
// Takes goos (string) which names the target operating system.
// Takes race (bool) which enables the extra allowance for the race detector.
//
// Returns int64 which gives the limit in bytes, or zero for nil tables.
func (t *Tables) NosplitLimit(goos string, race bool) int64 {
	if t == nil {
		return 0
	}
	multiplier := int64(1)
	if goos == "aix" || goos == "openbsd" {
		multiplier++
	}
	if race {
		multiplier++
	}
	callSize := int64(0)
	if _, hasLink := t.Constants[string(RoleLink)]; !hasLink {
		callSize = int64(t.PointerSize)
	}
	limit := t.Constants[constNosplitBase]*multiplier - callSize
	if t.Family == FamilyARM64 {
		limit -= arm64FramePointerReserve
	}
	return limit
}

// frameConstant returns a named frame constant, which may lie outside int16.
//
// Takes name (string) which is the constant name.
//
// Returns int64 which is the value, zero when absent.
// Returns bool which is false when the tables are nil or lack the constant.
func (t *Tables) frameConstant(name string) (int64, bool) {
	if t == nil {
		return 0, false
	}
	value, ok := t.Constants[name]
	return value, ok
}
