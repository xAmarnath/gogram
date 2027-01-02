// Copyright (c) 2025 @AmarnathCJD

//go:build !purego

#include "textflag.h"

// func cpuidAES() bool
TEXT ·cpuidAES(SB), NOSPLIT, $0-1
	MOVL $1, AX
	XORL CX, CX
	CPUID
	SHRL $25, CX
	ANDL $1, CX
	MOVB CX, ret+0(FP)
	RET

// PREFIX_XOR folds a round key word by word: w[i] ^= w[i-1] ^ ... ^ w[0].
#define PREFIX_XOR(k) \
	MOVAPS k, X4   \
	PSLLDQ $4, X4  \
	PXOR   X4, k   \
	PSLLDQ $4, X4  \
	PXOR   X4, k   \
	PSLLDQ $4, X4  \
	PXOR   X4, k

// EXPAND_EVEN derives an even round key in X1 and stores it with its decryption form.
#define EXPAND_EVEN(rcon, enc, dec) \
	AESKEYGENASSIST $rcon, X2, X3 \
	PSHUFD $0xff, X3, X3 \
	PREFIX_XOR(X1)       \
	PXOR   X3, X1        \
	MOVUPS X1, enc(DI)   \
	AESIMC X1, X3        \
	MOVUPS X3, dec(DI)

// EXPAND_ODD derives an odd round key in X2 and stores it with its decryption form.
#define EXPAND_ODD(enc, dec) \
	AESKEYGENASSIST $0, X1, X3 \
	PSHUFD $0xaa, X3, X3 \
	PREFIX_XOR(X2)       \
	PXOR   X3, X2        \
	MOVUPS X2, enc(DI)   \
	AESIMC X2, X3        \
	MOVUPS X3, dec(DI)

// func expandKeyAsm(key *[32]byte, keys *roundKeys)
//
// keys holds the 15 encryption round keys, then the 15 round keys of the
// equivalent inverse cipher in the order AESDEC consumes them.
TEXT ·expandKeyAsm(SB), NOSPLIT, $0-16
	MOVQ   key+0(FP), SI
	MOVQ   keys+8(FP), DI
	MOVUPS (SI), X1
	MOVUPS 16(SI), X2
	MOVUPS X1, 0(DI)
	MOVUPS X1, 464(DI)
	MOVUPS X2, 16(DI)
	AESIMC X2, X3
	MOVUPS X3, 448(DI)
	EXPAND_EVEN(0x01, 32, 432)
	EXPAND_ODD(48, 416)
	EXPAND_EVEN(0x02, 64, 400)
	EXPAND_ODD(80, 384)
	EXPAND_EVEN(0x04, 96, 368)
	EXPAND_ODD(112, 352)
	EXPAND_EVEN(0x08, 128, 336)
	EXPAND_ODD(144, 320)
	EXPAND_EVEN(0x10, 160, 304)
	EXPAND_ODD(176, 288)
	EXPAND_EVEN(0x20, 192, 272)
	EXPAND_ODD(208, 256)
	AESKEYGENASSIST $0x40, X2, X3
	PSHUFD $0xff, X3, X3
	PREFIX_XOR(X1)
	PXOR   X3, X1
	MOVUPS X1, 224(DI)
	MOVUPS X1, 240(DI)
	RET

// IGE_LOOP runs out = F(in ^ feedback) ^ previousIn over the input, where F is
// the block function. The input block is loaded before the output block is
// stored, so dst may equal src. Both XORs are folded into round keys to keep the
// dependency chain between blocks at 14 rounds and one XOR.
//
// AX: round keys, SI: src, DI: dst, CX: blocks.
// X0: feedback (previous output), X1: previous input.
#define IGE_LOOP(ROUND, LAST) \
	MOVUPS (AX), X4      \
	MOVUPS 16(AX), X5    \
	MOVUPS 32(AX), X6    \
	MOVUPS 48(AX), X7    \
	MOVUPS 64(AX), X8    \
	MOVUPS 80(AX), X9    \
	MOVUPS 96(AX), X10   \
	MOVUPS 112(AX), X11  \
	MOVUPS 128(AX), X12  \
	MOVUPS 144(AX), X13  \
	MOVUPS 160(AX), X14  \
	MOVUPS 176(AX), X15  \
loop:                    \
	MOVUPS (SI), X2      \
	MOVAPS X2, X3        \
	PXOR   X4, X3        \
	PXOR   X3, X0        \
	ROUND  X5, X0        \
	ROUND  X6, X0        \
	ROUND  X7, X0        \
	ROUND  X8, X0        \
	ROUND  X9, X0        \
	ROUND  X10, X0       \
	ROUND  X11, X0       \
	ROUND  X12, X0       \
	ROUND  X13, X0       \
	ROUND  X14, X0       \
	ROUND  X15, X0       \
	MOVUPS 192(AX), X3   \
	ROUND  X3, X0        \
	MOVUPS 208(AX), X3   \
	ROUND  X3, X0        \
	MOVUPS 224(AX), X3   \
	PXOR   X1, X3        \
	LAST   X3, X0        \
	MOVUPS X0, (DI)      \
	MOVAPS X2, X1        \
	ADDQ   $16, SI       \
	ADDQ   $16, DI       \
	DECQ   CX            \
	JNZ    loop

// func encryptBlocksAsm(keys *roundKeys, prevOut, prevIn *[16]byte, dst, src *byte, blocks int)
TEXT ·encryptBlocksAsm(SB), NOSPLIT, $0-48
	MOVQ   keys+0(FP), AX
	MOVQ   prevOut+8(FP), R8
	MOVQ   prevIn+16(FP), R9
	MOVQ   dst+24(FP), DI
	MOVQ   src+32(FP), SI
	MOVQ   blocks+40(FP), CX
	MOVUPS (R8), X0
	MOVUPS (R9), X1
	IGE_LOOP(AESENC, AESENCLAST)
	MOVUPS X0, (R8)
	MOVUPS X1, (R9)
	RET

// func decryptBlocksAsm(keys *roundKeys, prevOut, prevIn *[16]byte, dst, src *byte, blocks int)
TEXT ·decryptBlocksAsm(SB), NOSPLIT, $0-48
	MOVQ   keys+0(FP), AX
	ADDQ   $240, AX
	MOVQ   prevOut+8(FP), R8
	MOVQ   prevIn+16(FP), R9
	MOVQ   dst+24(FP), DI
	MOVQ   src+32(FP), SI
	MOVQ   blocks+40(FP), CX
	MOVUPS (R8), X0
	MOVUPS (R9), X1
	IGE_LOOP(AESDEC, AESDECLAST)
	MOVUPS X0, (R8)
	MOVUPS X1, (R9)
	RET
