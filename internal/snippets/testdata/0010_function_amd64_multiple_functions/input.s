#include "textflag.h"

TEXT ·Increment(SB), NOSPLIT, $0-16
	MOVQ x+0(FP), AX
	INCQ AX
	MOVQ AX, ret+8(FP)
	RET

TEXT ·Decrement(SB), NOSPLIT, $0-16
	MOVQ x+0(FP), AX
	DECQ AX
	MOVQ AX, ret+8(FP)
	RET
