#include "textflag.h"

TEXT ·LowTen(SB), NOSPLIT, $0-16
	MOV x+0(FP), X10
	AND $((1<<10)-1), X10, X11
	MOV X11, ret+8(FP)
	RET
