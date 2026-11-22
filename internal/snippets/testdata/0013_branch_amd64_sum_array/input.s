#include "textflag.h"

TEXT ·Sum(SB), NOSPLIT, $0-24
	MOVQ base+0(FP), SI
	MOVQ count+8(FP), CX
	XORQ AX, AX
	TESTQ CX, CX
	JE done
loop:
	ADDQ (SI), AX
	ADDQ $8, SI
	DECQ CX
	JNE loop
done:
	MOVQ AX, ret+16(FP)
	RET
