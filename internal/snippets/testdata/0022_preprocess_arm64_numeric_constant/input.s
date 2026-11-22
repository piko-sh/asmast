#include "textflag.h"

#define SECOND 8

TEXT ·Second(SB), NOSPLIT, $0-16
	MOVD ptr+0(FP), R0
	MOVD SECOND(R0), R1
	MOVD R1, ret+8(FP)
	RET
