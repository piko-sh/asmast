#include "textflag.h"

TEXT ·IsZero(SB), NOSPLIT, $0-16
	MOVD x+0(FP), R0
	Get R0
	I64Eqz
	If
		MOVD $1, R1
	Else
		MOVD $0, R1
	End
	MOVD R1, ret+8(FP)
	RET
