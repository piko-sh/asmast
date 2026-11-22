#include "textflag.h"

TEXT ·RoundTrip(SB), NOSPLIT, $8-16
	MOVD x+0(FP), R0
	MOVD R0, saved-8(SP)
	MOVD saved-8(SP), R1
	MOVD R1, ret+8(FP)
	RET
