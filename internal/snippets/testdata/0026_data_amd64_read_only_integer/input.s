#include "textflag.h"

DATA ·limit+0(SB)/8, $1024
GLOBL ·limit(SB), RODATA|NOPTR, $8

TEXT ·Limit(SB), NOSPLIT, $0-8
	MOVQ ·limit(SB), AX
	MOVQ AX, ret+0(FP)
	RET
