// Copyright (c) 2025 @AmarnathCJD

//go:build !purego

package ige

import "crypto/aes"

// roundKeys holds the 15 AES-256 encryption round keys followed by the 15
// decryption round keys, both in the order the rounds consume them.
type roundKeys [2 * 15 * aes.BlockSize]byte

var hasAES = cpuidAES()

// maxAsmBlocks bounds one assembly call to 64 KiB. Assembly cannot be
// preempted, so a longer run would delay garbage collection.
const maxAsmBlocks = 4096

func cpuidAES() bool

//go:noescape
func expandKeyAsm(key *[32]byte, keys *roundKeys)

// The block kernels require blocks > 0. dst must not start inside src.
//
//go:noescape
func encryptBlocksAsm(keys *roundKeys, prevOut, prevIn *[aes.BlockSize]byte, dst, src *byte, blocks int)

//go:noescape
func decryptBlocksAsm(keys *roundKeys, prevOut, prevIn *[aes.BlockSize]byte, dst, src *byte, blocks int)

func (k *roundKeys) expand(key []byte) bool {
	if !hasAES || len(key) != 32 {
		return false
	}
	expandKeyAsm((*[32]byte)(key), k)
	return true
}

func (k *roundKeys) encrypt(prevOut, prevIn *[aes.BlockSize]byte, out, in []byte) {
	for len(in) > 0 {
		n := min(len(in)/aes.BlockSize, maxAsmBlocks)
		encryptBlocksAsm(k, prevOut, prevIn, &out[0], &in[0], n)
		in, out = in[n*aes.BlockSize:], out[n*aes.BlockSize:]
	}
}

func (k *roundKeys) decrypt(prevOut, prevIn *[aes.BlockSize]byte, out, in []byte) {
	for len(in) > 0 {
		n := min(len(in)/aes.BlockSize, maxAsmBlocks)
		decryptBlocksAsm(k, prevOut, prevIn, &out[0], &in[0], n)
		in, out = in[n*aes.BlockSize:], out[n*aes.BlockSize:]
	}
}
