#include "textflag.h"

TEXT ·LoadAt(SB), NOSPLIT, $0-24
	MOVD base+0(FP), R3
	MOVD offset+8(FP), R4
	MOVD (R3)(R4), R5
	MOVD R5, ret+16(FP)
	RET
