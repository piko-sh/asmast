#include "textflag.h"

TEXT ·Dispatch(SB), NOSPLIT, $0-0
	LEAQ handler<>(SB), AX
	CALL AX
	RET

TEXT handler<>(SB), NOSPLIT, $0-0
	RET
