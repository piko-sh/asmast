#include "textflag.h"

TEXT ·Add4(SB), NOSPLIT, $0-24
	MOVV dst+0(FP), R4
	MOVV a+8(FP), R5
	MOVV b+16(FP), R6
	VMOVQ (R5), V1
	VMOVQ (R6), V2
	VADDW V1, V2, V3
	VMOVQ V3, (R4)
	RET
