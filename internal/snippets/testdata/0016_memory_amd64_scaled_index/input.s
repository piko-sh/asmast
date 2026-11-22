#include "textflag.h"

TEXT ·At(SB), NOSPLIT, $0-24
	MOVQ base+0(FP), BX
	MOVQ index+8(FP), CX
	MOVQ (BX)(CX*8), AX
	MOVQ AX, ret+16(FP)
	RET
