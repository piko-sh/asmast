#include "textflag.h"

TEXT ·SumDiff(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), AX
	MOVQ AX, BX
	ADDQ b+8(FP), AX
	SUBQ b+8(FP), BX
	MOVQ AX, sum+16(FP)
	MOVQ BX, diff+24(FP)
	RET
