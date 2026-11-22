#include "textflag.h"

TEXT ·Multiply(SB), NOSPLIT, $0-24
	MOV a+0(FP), X10
	MOV b+8(FP), X11
	MUL X10, X11, X12
	MOV X12, ret+16(FP)
	RET
