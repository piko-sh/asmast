#include "textflag.h"

TEXT ·Identity(SB), NOSPLIT|NOFRAME, $0-16
	MOVQ x+0(FP), AX
	MOVQ AX, ret+8(FP)
	RET
