#include "textflag.h"

TEXT ·FindZero(SB), NOSPLIT, $0-24
	MOVQ base+0(FP), SI
	MOVQ size+8(FP), CX
	XORQ AX, AX
loop:
	CMPQ AX, CX
	JE done
	CMPB (SI)(AX*1), $0
	JE done
	INCQ AX
	JMP loop
done:
	MOVQ AX, ret+16(FP)
	RET
