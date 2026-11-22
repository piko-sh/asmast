#include "textflag.h"

#define SWAP(src, reg) \
	MOVQ src, reg; \
	BSWAPQ reg

TEXT ·SwapBytes(SB), NOSPLIT, $0-16
	SWAP(x+0(FP), AX)
	MOVQ AX, ret+8(FP)
	RET
