#include "textflag.h"

TEXT ·WordAddress(SB), NOSPLIT, $0-12
	MOVW base+0(FP), R0
	MOVW index+4(FP), R1
	ADD R1<<2, R0, R2
	MOVW R2, ret+8(FP)
	RET
