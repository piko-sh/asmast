#include "textflag.h"

TEXT ·MaskedAdd(SB), NOSPLIT, $0-26
	MOVQ dst+0(FP), DI
	MOVQ a+8(FP), SI
	MOVQ b+16(FP), DX
	KMOVW mask+24(FP), K1
	VMOVDQU32 (SI), Z0
	VPADDD (DX), Z0, K1, Z0
	VMOVDQU32 Z0, (DI)
	VZEROUPPER
	RET
