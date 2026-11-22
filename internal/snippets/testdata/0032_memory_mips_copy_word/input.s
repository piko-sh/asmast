#include "textflag.h"

TEXT ·CopyWord(SB), NOSPLIT, $0-8
	MOVW dst+0(FP), R1
	MOVW src+4(FP), R2
	MOVW (R2), R3
	MOVW R3, (R1)
	RET
