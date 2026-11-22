#include "textflag.h"

TEXT ·Add64(SB), NOSPLIT, $0-24
	MOVV a+0(FP), R1
	MOVV b+8(FP), R2
	ADDVU R1, R2, R3
	MOVV R3, ret+16(FP)
	RET
