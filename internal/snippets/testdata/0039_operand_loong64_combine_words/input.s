#include "textflag.h"

TEXT ·Join(SB), NOSPLIT, $0-16
	MOVWU hi+0(FP), R4
	MOVWU lo+4(FP), R5
	SLLV $32, R4, R4
	OR R4, R5, R6
	MOVV R6, ret+8(FP)
	RET
