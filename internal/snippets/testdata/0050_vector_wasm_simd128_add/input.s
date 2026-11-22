#include "textflag.h"

TEXT ·Add4(SB), NOSPLIT, $0-24
	I64Load dst+0(FP)
	I32WrapI64
	I64Load a+8(FP)
	I32WrapI64
	V128Load $0
	I64Load b+16(FP)
	I32WrapI64
	V128Load $0
	I32x4Add
	V128Store $0
	RET
