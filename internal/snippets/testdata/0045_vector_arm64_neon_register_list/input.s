#include "textflag.h"

TEXT ·Copy32(SB), NOSPLIT, $0-16
	MOVD dst+0(FP), R0
	MOVD src+8(FP), R1
	VLD1 (R1), [V0.B16, V1.B16]
	VST1 [V0.B16, V1.B16], (R0)
	RET
