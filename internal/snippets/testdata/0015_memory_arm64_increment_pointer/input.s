#include "textflag.h"

TEXT ·IncrementAt(SB), NOSPLIT, $0-8
	MOVD ptr+0(FP), R0
	MOVD (R0), R1
	ADD $1, R1
	MOVD R1, (R0)
	RET
