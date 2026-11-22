#include "textflag.h"

#define CLEAR(reg) XORQ reg, reg

TEXT ·Clear(SB), NOSPLIT, $0-8
	CLEAR(AX)
	MOVQ AX, ret+0(FP)
	RET
