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
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"piko.sh/asmast/arch"
	"piko.sh/asmast/ast"
	"piko.sh/asmast/token"
	"piko.sh/safeconv"
)

const (
	// closeParen ends a parenthesised part of an operand.
	closeParen = ")"

	// registerG is the name the Go toolchain gives the goroutine register.
	registerG = "g"

	// armListRegisters is the number of registers an ARM register list can name.
	armListRegisters = 16

	// armRegisterG is the number of g, R10, on ARM.
	armRegisterG = 10

	// arm64RegisterG is the number of g, R28, on ARM64.
	arm64RegisterG = 28

	// arm64RegisterZero is the number of ZR, R31, on ARM64.
	arm64RegisterZero = 31

	// vectorRegisterMask wraps ARM64 V and Z register numbers in a list.
	vectorRegisterMask = 31

	// predicateRegisterMask wraps ARM64 P register numbers in a list.
	predicateRegisterMask = 15

	// unknownOperand is the placeholder printed when an operand cannot be rendered.
	unknownOperand = "?"
)

var (
	// ErrNilTables is returned when GoDebug is called without architecture tables.
	ErrNilTables = errors.New("printer: architecture tables are required")
)

// goRenderer renders operands as obj.Dconv does.
type goRenderer struct {
	// err is the first table lookup failure.
	err error

	// tables supplies register names.
	tables *arch.Tables
}

// operand renders one operand.
//
// Takes operand (ast.Operand) which supplies the operand to render.
//
// Returns string which is the rendering.
func (r *goRenderer) operand(operand ast.Operand) string {
	if ast.IsNil(operand) {
		return unknownOperand
	}
	return r.concreteOperand(operand)
}

// concreteOperand renders an operand that is not nil.
//
// Takes operand (ast.Operand) which supplies the operand to render.
//
// Returns string which is the rendering, or "?" for an operand kind the Go toolchain has
// no form for.
func (r *goRenderer) concreteOperand(operand ast.Operand) string {
	switch typed := operand.(type) {
	case *ast.Register:
		return r.register(typed.Register)
	case *ast.Immediate:
		return r.immediate(typed)
	case *ast.FloatImmediate:
		return "$(" + FormatFloat(typed.Value) + closeParen
	case *ast.StringImmediate:
		return "$" + strconv.Quote(typed.Value)
	case *ast.Memory:
		return r.memory(typed)
	case *ast.LabelReference:
		return strconv.FormatInt(typed.OffsetValue, 10)
	case *ast.BranchOffset:
		return fmt.Sprintf("%d(PC)", typed.OffsetValue)
	case *ast.SpecialOperand:
		return typed.Canonical
	case *ast.RegisterPair:
		return fmt.Sprintf("(%s, %s)", r.register(typed.First.Register), r.register(typed.Second.Register))
	case *ast.ShiftedRegister:
		return r.shift(typed)
	case *ast.ExtendedRegister:
		return r.extended(typed)
	case *ast.RegisterList:
		return r.list(typed)
	case *ast.PredicateSelect:
		return fmt.Sprintf("[%s,$%d](%s.%s)", r.register(typed.Select.Register), typed.Index, r.register(typed.Predicate.Register), typed.Arrangement)
	case *ast.VectorLengthMultiple:
		return r.vectorLength(typed)
	case *ast.DataAddress:
		if typed.Memory == nil {
			return unknownOperand
		}
		return r.memory(typed.Memory) + "/" + strconv.Itoa(typed.Size)
	case *ast.FrameSize:
		if typed.HasArguments() {
			return fmt.Sprintf("$%d-%d", typed.Frame, typed.Arguments)
		}
		return fmt.Sprintf("$%d", typed.Frame)
	default:
		return unknownOperand
	}
}

// register renders a register number as obj.Rconv does.
//
// Takes register (int16) which is the register number.
//
// Returns string which is the name.
func (r *goRenderer) register(register int16) string {
	if register == 0 {
		return "NONE"
	}
	return r.tables.RegisterName(register)
}

// immediate prints integers as int64, wrapping values above MaxInt64.
//
// Takes immediate (*ast.Immediate) which is the operand.
//
// Returns string which is the rendering.
func (goRenderer) immediate(immediate *ast.Immediate) string {
	value := safeconv.Uint64ToInt64Reinterpret(immediate.Value)
	switch immediate.Prefix {
	case '$':
		return "$" + strconv.FormatInt(value, 10)
	case '*':
		return "*" + strconv.FormatInt(value, 10)
	default:
		return strconv.FormatInt(value, 10)
	}
}

// memory renders a memory or address operand as obj.Dconv's writeNameTo does.
//
// Takes memory (*ast.Memory) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) memory(memory *ast.Memory) string {
	if memory.Scalable || (memory.Index == nil && (memory.IndexModifier != "" || memory.IndexShift != 0)) {
		return r.scalableMemory(memory)
	}
	if r.scalableIndex(memory) {
		base := int16(0)
		if memory.Base != nil {
			base = memory.Base.Register
		}
		return fmt.Sprintf("(%s)(%s)", r.register(base), r.index(memory))
	}
	var builder strings.Builder
	noRegisters := memory.Base == nil && memory.Index == nil
	switch {
	case memory.Prefix == '$':
		builder.WriteByte('$')
	case memory.Prefix == '*' && noRegisters:
		builder.WriteByte('*')
	}
	if memory.Pseudo == "PC" && memory.Symbol != nil && memory.Prefix == 0 && noRegisters {
		return memory.Symbol.Qualified + "(SB)"
	}
	builder.WriteString(r.name(memory))
	if memory.Index != nil {
		if memory.Scale == 0 {
			fmt.Fprintf(&builder, "(%s)", r.index(memory))
		} else {
			fmt.Fprintf(&builder, "(%s*%d)", r.index(memory), memory.Scale)
		}
	}
	return builder.String()
}

// scalableIndex reports whether obj.Dconv prints an ARM64 memory operand in its SVE form
// because its base or index is a Z register.
//
// Takes memory (*ast.Memory) which is the operand.
//
// Returns bool which is true for the SVE form.
func (r *goRenderer) scalableIndex(memory *ast.Memory) bool {
	if r.tables.Family != arch.FamilyARM64 || memory.Scalable || memory.Index == nil || memory.Prefix == '$' {
		return false
	}
	isScalable := func(register int16) bool {
		return r.within(register, "REG_Z0", "REG_Z31")
	}
	return isScalable(memory.Index.Register) || (memory.Base != nil && isScalable(memory.Base.Register))
}

// name renders the symbol, offset and base of a memory operand.
//
// Takes memory (*ast.Memory) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) name(memory *ast.Memory) string {
	base := int16(0)
	if memory.Base != nil {
		base = memory.Base.Register
	}
	pseudo := memory.Pseudo
	if pseudo == "PC" || pseudo == "" {
		baseName := r.register(base)
		if memory.BaseArrangement != "" {
			baseName = r.vectorName(base, memory.BaseArrangement)
		}
		switch {
		case base == 0:
			return strconv.FormatInt(memory.OffsetValue, 10)
		case memory.OffsetValue == 0:
			return "(" + baseName + closeParen
		default:
			return fmt.Sprintf("%d(%s)", memory.OffsetValue, baseName)
		}
	}
	register := pseudo
	if base != 0 {
		register = r.register(base)
	}
	symbol := ""
	if memory.Symbol != nil {
		symbol = memory.Symbol.Qualified
		if memory.Symbol.Static && pseudo == "SB" {
			symbol += "<>"
		}
	}
	return symbol + offset(memory.OffsetValue) + "(" + register + closeParen
}

// index renders the index register of a memory operand, including an ARM64 extension.
//
// Takes memory (*ast.Memory) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) index(memory *ast.Memory) string {
	name := r.register(memory.Index.Register)
	switch memory.IndexExtension {
	case "":
		return name
	case "LSL":
		return fmt.Sprintf("R%d<<%d", r.number(memory.Index.Register), memory.IndexShift)
	default:
		if memory.IndexShift != 0 {
			return fmt.Sprintf("%s.%s<<%d", r.generalName(memory.Index.Register), memory.IndexExtension, memory.IndexShift)
		}
		return fmt.Sprintf("%s.%s", r.generalName(memory.Index.Register), memory.IndexExtension)
	}
}

// scalableMemory renders an ARM64 SVE memory operand.
//
// Takes memory (*ast.Memory) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) scalableMemory(memory *ast.Memory) string {
	modifier := ""
	if memory.IndexModifier != "" {
		modifier = "." + memory.IndexModifier
	}
	amount := ""
	if memory.IndexShift != 0 {
		amount = fmt.Sprintf("<<%d", memory.IndexShift)
	}
	baseRegister := int16(0)
	if memory.Base != nil {
		baseRegister = memory.Base.Register
	}
	if memory.Index == nil {
		base := r.vectorName(baseRegister, memory.BaseArrangement)
		return fmt.Sprintf("(%s%s%s)", base, modifier, amount)
	}
	index := r.vectorName(memory.Index.Register, memory.IndexArrangement)
	base := r.vectorName(baseRegister, memory.BaseArrangement)
	return fmt.Sprintf("(%s%s%s)(%s)", index, modifier, amount, base)
}

// vectorName renders a register with an optional SVE arrangement.
//
// Takes register (int16) which identifies the register in the target tables.
// Takes arrangement (string) which is the arrangement, possibly empty.
//
// Returns string which is the rendering.
func (r *goRenderer) vectorName(register int16, arrangement string) string {
	if arrangement == "" {
		return r.register(register)
	}
	return fmt.Sprintf("Z%d.%s", r.number(register), arrangement)
}

// shift renders a shifted register.
//
// Takes shift (*ast.ShiftedRegister) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) shift(shift *ast.ShiftedRegister) string {
	operator := shiftOperator(shift.Operator)
	if r.tables.Family == arch.FamilyARM64 {
		return fmt.Sprintf("%s%s%d", r.register(shift.Register.Register), operator, shift.CountValue&63)
	}
	var rendered string
	if shift.CountRegister != nil {
		rendered = fmt.Sprintf("R%d%sR%d", shift.Register.Register&15, operator, shift.CountRegister.Register&15)
	} else {
		rendered = fmt.Sprintf("R%d%s%d", shift.Register.Register&15, operator, shift.CountValue&31)
	}
	if shift.Base != nil {
		rendered += "(" + r.register(shift.Base.Register) + closeParen
	}
	return rendered
}

// extended renders an ARM64 or Loong64 extended register.
//
// Takes extended (*ast.ExtendedRegister) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) extended(extended *ast.ExtendedRegister) string {
	register := extended.Register.Register
	number := r.number(register)
	if r.tables.Family == arch.FamilyLoong64 {
		prefix := "V"
		if r.within(register, "REG_X0", "REG_X31") {
			prefix = "X"
		}
		rendered := fmt.Sprintf("%s%d.%s", prefix, number, extended.Extension)
		if extended.HasIndex {
			rendered += fmt.Sprintf("[%d]", extended.Index)
		}
		return rendered
	}
	switch {
	case r.within(register, "REG_V0", "REG_V31"):
		return r.vectorRegister(extended, number)
	case r.within(register, "REG_Z0", "REG_Z31"):
		if extended.Extension == "" {
			return fmt.Sprintf("Z%d[%d]", number, extended.Index)
		}
		return withIndex(fmt.Sprintf("Z%d.%s", number, extended.Extension), extended)
	case r.within(register, "REG_P0", "REG_PN15"):
		prefix := "P"
		if r.within(register, "REG_PN0", "REG_PN15") {
			prefix = "PN"
		}
		if extended.Extension == "" {
			return fmt.Sprintf("%s%d[%d]", prefix, number, extended.Index)
		}
		return fmt.Sprintf("%s%d.%s", prefix, number, extended.Extension)
	default:
		if extended.Shift != 0 {
			return fmt.Sprintf("%s.%s<<%d", r.generalName(register), extended.Extension, extended.Shift)
		}
		return fmt.Sprintf("%s.%s", r.generalName(register), extended.Extension)
	}
}

// within reports whether a register lies in a named constant range, recording the first
// lookup failure for GoDebug to return.
//
// Takes register (int16) which identifies the register in the target tables.
// Takes low (string) which names the first register of the range.
// Takes high (string) which names the last register of the range.
//
// Returns bool which is true inside the range.
func (r *goRenderer) within(register int16, low, high string) bool {
	inside, err := r.tables.Within(register, low, high)
	if err != nil && r.err == nil {
		r.err = err
	}
	return inside
}

// vectorRegister renders a NEON register with an arrangement or lane.
//
// Takes extended (*ast.ExtendedRegister) which is the operand.
// Takes number (int) which is the register number.
//
// Returns string which is the rendering.
func (goRenderer) vectorRegister(extended *ast.ExtendedRegister, number int) string {
	switch extended.Extension {
	case "B", "H", "S", "D":
		if !extended.HasIndex {
			return "NONE"
		}
		return fmt.Sprintf("V%d.%s[%d]", number, extended.Extension, extended.Index)
	default:
		return fmt.Sprintf("V%d.%s", number, extended.Extension)
	}
}

// list renders a register list.
//
// Takes list (*ast.RegisterList) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) list(list *ast.RegisterList) string {
	switch r.tables.Family {
	case arch.FamilyAMD64, arch.FamilyI386:
		if len(list.Items) == 1 && list.Items[0].High != nil {
			return fmt.Sprintf("[%s-%s]", r.register(list.Items[0].Low.Register), r.register(list.Items[0].High.Register))
		}
	case arch.FamilyARM:
		return r.armList(list)
	case arch.FamilyARM64:
		return r.arm64List(list)
	default:
	}
	return unknownOperand
}

// armList lists ARM registers in ascending order and prints R10 as g. An empty mask
// prints as "]", as obj's rlconv does.
//
// Takes list (*ast.RegisterList) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) armList(list *ast.RegisterList) string {
	var bits uint16
	for _, item := range list.Items {
		low := r.armNumber(item.Low)
		high := low
		if item.High != nil {
			high = r.armNumber(*item.High)
		}
		if high < low {
			low, high = high, low
		}
		for current := max(low, 0); current <= high && current < armListRegisters; current++ {
			bits |= 1 << current
		}
	}
	names := make([]string, 0, len(list.Items))
	for current := range armListRegisters {
		if bits&(1<<current) == 0 {
			continue
		}
		if current == armRegisterG {
			names = append(names, registerG)
		} else {
			names = append(names, fmt.Sprintf("R%d", current))
		}
	}
	if len(names) == 0 {
		return "]"
	}
	return "[" + strings.Join(names, ",") + "]"
}

// armNumber returns the number of an ARM list register.
//
// Takes reference (ast.RegisterReference) which is the register.
//
// Returns int which is its number.
func (r *goRenderer) armNumber(reference ast.RegisterReference) int {
	if reference.Name == registerG {
		return armRegisterG
	}
	return int(reference.Register - r.tables.Registers["R0"])
}

// arm64List renders ARM64 lists with P registers wrapping at 16 and V and Z at 32.
//
// Takes list (*ast.RegisterList) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) arm64List(list *ast.RegisterList) string {
	if len(list.Items) == 0 {
		return "[]"
	}
	first := list.Items[0]
	if first.Low.Name == "" {
		return unknownOperand
	}
	prefix := first.Low.Name[:1]
	mask := vectorRegisterMask
	if prefix == "P" {
		mask = predicateRegisterMask
	}
	firstNumber := r.number(first.Low.Register)
	if first.High != nil {
		size := int(first.High.Register-first.Low.Register) + 1
		return fmt.Sprintf("[%s%d.%s-%s%d.%s]", prefix, firstNumber, first.Arrangement, prefix, (firstNumber+size-1)&mask, first.Arrangement)
	}
	parts := make([]string, 0, len(list.Items))
	for index := range list.Items {
		parts = append(parts, fmt.Sprintf("%s%d.%s", prefix, (firstNumber+index)&mask, first.Arrangement))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// vectorLength renders an SVE multiplier, preserving the magnitude of MinInt64.
//
// Takes multiple (*ast.VectorLengthMultiple) which is the operand.
//
// Returns string which is the rendering.
func (r *goRenderer) vectorLength(multiple *ast.VectorLengthMultiple) string {
	inner := r.operand(multiple.Operand)
	if memory, ok := multiple.Operand.(*ast.Memory); ok && memory.Base != nil {
		inner = r.register(memory.Base.Register)
	}
	if multiple.Multiplier < 0 {
		magnitude := ^safeconv.Int64ToUint64Reinterpret(multiple.Multiplier) + 1
		return fmt.Sprintf("(-VL*%d)(%s)", magnitude, inner)
	}
	return fmt.Sprintf("(VL*%d)(%s)", multiple.Multiplier, inner)
}

// number returns a register's number within its class, parsed from its printed name.
//
// Takes register (int16) which identifies the register in the target tables.
//
// Returns int which is the number.
func (r *goRenderer) number(register int16) int {
	name := r.register(register)
	digits := strings.TrimLeft(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	number, err := strconv.Atoi(digits)
	if err != nil {
		if name == registerG {
			return arm64RegisterG
		}
		if name == "ZR" {
			return arm64RegisterZero
		}
		return 0
	}
	return number
}

// generalName renders an ARM64 general register as the extension printer does.
//
// Takes register (int16) which identifies the register in the target tables.
//
// Returns string which is the name.
func (r *goRenderer) generalName(register int16) string {
	name := r.register(register)
	if name == registerG {
		return "R28"
	}
	return name
}

// GoDebug renders an operand in the Go assembler's debug format. DATA targets use source
// syntax because obj.Dconv has no representation for them.
//
// Takes tables (*arch.Tables) which supplies register names.
// Takes operand (ast.Operand) which supplies the operand to render.
//
// Returns string which is "?" for nil tables or a nil or unsupported operand.
// Returns error which is ErrNilTables for nil tables or the first failed lookup.
func GoDebug(tables *arch.Tables, operand ast.Operand) (string, error) {
	if tables == nil {
		return unknownOperand, ErrNilTables
	}
	renderer := &goRenderer{tables: tables, err: nil}
	rendered := renderer.operand(operand)
	return rendered, renderer.err
}

// FormatFloat uses %.17g and appends ".0" to finite results without a point or exponent.
//
// Takes value (float64) which holds the number to format.
//
// Returns string which is the formatted value.
func FormatFloat(value float64) string {
	text := fmt.Sprintf("%.17g", value)
	if !math.IsNaN(value) && !math.IsInf(value, 0) && !strings.ContainsAny(text, ".e") {
		text += ".0"
	}
	return text
}

// shiftOperator returns the text of a shift operator.
//
// Takes operator (token.Kind) which selects the shift operation.
//
// Returns string which is its text.
func shiftOperator(operator token.Kind) string {
	switch operator {
	case token.LeftShift:
		return "<<"
	case token.RightShift:
		return ">>"
	case token.ArithmeticShift:
		return "->"
	default:
		return "@>"
	}
}

// withIndex appends a lane index when there is one.
//
// Takes rendered (string) which is the rendering so far.
// Takes extended (*ast.ExtendedRegister) which is the operand.
//
// Returns string which is the rendering.
func withIndex(rendered string, extended *ast.ExtendedRegister) string {
	if extended.HasIndex {
		return rendered + fmt.Sprintf("[%d]", extended.Index)
	}
	return rendered
}

// offset renders a symbol offset as obj's offConv does.
//
// Takes value (int64) which is the offset.
//
// Returns string which is the rendering, empty for zero.
func offset(value int64) string {
	if value == 0 {
		return ""
	}
	return fmt.Sprintf("%+d", value)
}
