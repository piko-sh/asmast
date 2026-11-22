#include "textflag.h"

TEXT ·Add4(SB), NOSPLIT, $0-24
	MOVQ dst+0(FP), DI
	MOVQ a+8(FP), SI
	MOVQ b+16(FP), DX
	MOVOU (SI), X0
	MOVOU (DX), X1
	PADDL X1, X0
	MOVOU X0, (DI)
	RET
