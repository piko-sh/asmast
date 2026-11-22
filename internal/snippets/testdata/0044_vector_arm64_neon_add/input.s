#include "textflag.h"

TEXT ·Add4(SB), NOSPLIT, $0-24
	MOVD dst+0(FP), R0
	MOVD a+8(FP), R1
	MOVD b+16(FP), R2
	VLD1 (R1), [V0.S4]
	VLD1 (R2), [V1.S4]
	VADD V0.S4, V1.S4, V2.S4
	VST1 [V2.S4], (R0)
	RET
