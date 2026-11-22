#include "textflag.h"

TEXT ·Max(SB), NOSPLIT, $0-24
	MOVD a+0(FP), R3
	MOVD b+8(FP), R4
	CMP R3, R4
	BGE done
	MOVD R4, R3
done:
	MOVD R3, ret+16(FP)
	RET
