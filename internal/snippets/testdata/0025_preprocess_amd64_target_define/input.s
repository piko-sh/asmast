#include "textflag.h"

TEXT ·WordSize(SB), NOSPLIT, $0-8
#ifdef GOARCH_amd64
	MOVQ $8, ret+0(FP)
#else
	MOVQ $4, ret+0(FP)
#endif
	RET
