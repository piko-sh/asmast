label3:
	SQRTD R6, R31, R23, R(23)
	TEXT F10, M18, FCR(31)
	JMP label3
TEXT ·f1(SB), 4, 16
GLOBL ·table(SB), RODATA, $8
