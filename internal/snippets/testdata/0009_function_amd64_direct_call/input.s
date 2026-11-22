#include "textflag.h"

TEXT ·Run(SB), NOSPLIT, $0-0
	CALL ·Hook(SB)
	RET

TEXT ·Hook(SB), NOSPLIT, $0-0
	RET
