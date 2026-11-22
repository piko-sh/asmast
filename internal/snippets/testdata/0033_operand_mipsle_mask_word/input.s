#include "textflag.h"

TEXT ·LowHalf(SB), NOSPLIT, $0-8
	MOVW x+0(FP), R1
	AND $65535, R1, R2
	MOVW R2, ret+4(FP)
	RET
