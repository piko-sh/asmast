#include "textflag.h"

TEXT ·Copy64(SB), NOSPLIT, $0-16
	MOVD dst+0(FP), R2
	MOVD src+8(FP), R3
	MOVD (R3), R4
	MOVD R4, (R2)
	RET
