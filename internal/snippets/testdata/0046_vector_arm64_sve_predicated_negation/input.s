#include "textflag.h"

TEXT ·NegateChunk(SB), NOSPLIT, $0-16
	MOVD base+0(FP), R0
	MOVD count+8(FP), R1
	MOVD $0, R2
	PWHILELO R1, R2, P0.S
	ZLD1W (R2<<2)(R0), P0.Z, [Z0.S]
	ZNEG Z0.S, P0.M, Z0.S
	ZST1W [Z0.S], P0, (R2<<2)(R0)
	RET
