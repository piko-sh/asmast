#include "textflag.h"

TEXT ·Pattern(SB), NOSPLIT, $0-8
	MOVV $0x123456789abcdef0, R1
	MOVV R1, ret+0(FP)
	RET
