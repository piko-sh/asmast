#include "textflag.h"

TEXT ·Countdown(SB), NOSPLIT, $0-8
	MOVQ count+0(FP), CX
	TESTQ CX, CX
	JE done
	PCALIGN $16
loop:
	DECQ CX
	JNE loop
done:
	RET
