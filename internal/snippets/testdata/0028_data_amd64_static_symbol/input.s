#include "textflag.h"

DATA mask<>+0(SB)/8, $255
GLOBL mask<>(SB), RODATA, $8

TEXT ·LowByte(SB), NOSPLIT, $0-16
	MOVQ x+0(FP), AX
	ANDQ mask<>(SB), AX
	MOVQ AX, ret+8(FP)
	RET
