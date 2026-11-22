#include "textflag.h"

TEXT ·SumTo(SB), NOSPLIT, $0-16
	MOVD n+0(FP), R0
	MOVD $0, R1
	CBZ R0, done
loop:
	ADD R0, R1
	SUB $1, R0
	CBNZ R0, loop
done:
	MOVD R1, ret+8(FP)
	RET
