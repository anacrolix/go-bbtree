//go:build amd64 && !purego

#include "textflag.h"

// The inline-key arrays are 48 words, 96 bytes: three YMM or six XMM
// registers. Slots past a node's keys hold 0xFFFF, which is never less than
// the word searched for, so both routines compare every slot.

// func countAVX2(a *[48]uint16, w uint16) int
//
// Counts the words less than w as 48 minus those not less: x >= w exactly
// when max(x, w) == x, and AVX2 has an unsigned 16-bit max but no unsigned
// compare. Each equal word sets two bits of its register's byte mask.
TEXT ·countAVX2(SB), NOSPLIT, $0-24
	MOVQ a+0(FP), AX
	VPBROADCASTW w+8(FP), Y0
	VPMAXUW (AX), Y0, Y1
	VPCMPEQW (AX), Y1, Y1
	VPMAXUW 32(AX), Y0, Y2
	VPCMPEQW 32(AX), Y2, Y2
	VPMAXUW 64(AX), Y0, Y3
	VPCMPEQW 64(AX), Y3, Y3
	VPMOVMSKB Y1, BX
	VPMOVMSKB Y2, CX
	VPMOVMSKB Y3, DX
	VZEROUPPER
	SHLQ $32, CX
	ORQ CX, BX
	POPCNTQ BX, BX
	POPCNTL DX, DX
	ADDQ DX, BX
	SHRQ $1, BX
	MOVQ $48, AX
	SUBQ BX, AX
	MOVQ AX, ret+16(FP)
	RET

// func countSSE2(a *[48]uint16, w uint16) int
//
// SSE2 has only a signed 16-bit compare, so both sides have their top bit
// flipped first. Each compare leaves -1 in a lane where x < w; adding the
// six results gives each lane's count, negated.
TEXT ·countSSE2(SB), NOSPLIT, $0-24
	MOVQ a+0(FP), AX
	MOVWLZX w+8(FP), BX
	XORL $0x8000, BX
	MOVD BX, X0
	PSHUFLW $0, X0, X0
	PSHUFD $0, X0, X0          // w ^ 0x8000 in every lane
	MOVL $0x80008000, BX
	MOVD BX, X7
	PSHUFD $0, X7, X7          // 0x8000 in every lane
	PXOR X6, X6                // per-lane counts, negated
	XORQ CX, CX
loop:
	MOVOU (AX)(CX*1), X1
	PXOR X7, X1
	MOVO X0, X2
	PCMPGTW X1, X2             // w > x
	PADDW X2, X6
	ADDQ $16, CX
	CMPQ CX, $96
	JNE loop
	// Sum the eight lanes, each at most 6.
	PXOR X1, X1
	PSUBW X6, X1               // the counts, positive
	MOVL $0x00010001, BX
	MOVD BX, X2
	PSHUFD $0, X2, X2
	PMADDWL X2, X1             // four dword sums
	PSHUFD $0x4E, X1, X2
	PADDL X2, X1
	PSHUFD $0xE5, X1, X2
	PADDL X2, X1
	MOVD X1, AX
	MOVL AX, AX                // the low dword is the sum
	MOVQ AX, ret+16(FP)
	RET

// func cpuid(eax, ecx uint32) (a, b, c, d uint32)
TEXT ·cpuid(SB), NOSPLIT, $0-24
	MOVL eax+0(FP), AX
	MOVL ecx+4(FP), CX
	CPUID
	MOVL AX, a+8(FP)
	MOVL BX, b+12(FP)
	MOVL CX, c+16(FP)
	MOVL DX, d+20(FP)
	RET

// func xgetbv() (eax, edx uint32)
TEXT ·xgetbv(SB), NOSPLIT, $0-8
	XORL CX, CX
	XGETBV
	MOVL AX, eax+0(FP)
	MOVL DX, edx+4(FP)
	RET
