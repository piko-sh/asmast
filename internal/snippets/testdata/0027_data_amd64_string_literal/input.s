#include "textflag.h"

DATA ·greeting+0(SB)/4, $"Hell"
DATA ·greeting+4(SB)/2, $"o!"
GLOBL ·greeting(SB), RODATA, $6

TEXT ·Greeting(SB), NOSPLIT, $0-8
	LEAQ ·greeting(SB), AX
	MOVQ AX, ret+0(FP)
	RET
