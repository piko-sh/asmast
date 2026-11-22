#include "textflag.h"

TEXT ·Subtract(SB), NOSPLIT, $0-24
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	SUB R1, R0, R2
	MOVD R2, ret+16(FP)
	RET
