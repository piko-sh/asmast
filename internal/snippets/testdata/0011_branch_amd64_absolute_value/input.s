#include "textflag.h"

TEXT ·Abs(SB), NOSPLIT, $0-16
	MOVQ x+0(FP), AX
	TESTQ AX, AX
	JGE done
	NEGQ AX
done:
	MOVQ AX, ret+8(FP)
	RET
