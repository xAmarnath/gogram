// Copyright (c) 2025 @AmarnathCJD

package ige

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"unsafe"
)

// Cipher is AES in infinite garble extension mode:
//
//	c[i] = E(p[i] ^ c[i-1]) ^ p[i-1]
//	p[i] = D(c[i] ^ p[i-1]) ^ c[i-1]
//
// Both directions are out[i] = F(in[i] ^ out[i-1]) ^ in[i-1], so they share
// their kernels and differ in the block function F and the roles of the state.
type Cipher struct {
	useAsm             bool // keys holds the schedule, otherwise block does
	block              cipher.Block
	keys               roundKeys
	previousCiphertext [aes.BlockSize]byte
	previousPlaintext  [aes.BlockSize]byte
}

func NewCipher(key, iv []byte) (*Cipher, error) {
	c := new(Cipher)
	if err := c.init(key, iv); err != nil {
		return nil, err
	}
	return c, nil
}

// init lets callers keep a one-message Cipher on the stack.
func (c *Cipher) init(key, iv []byte) error {
	if len(iv) != 2*aes.BlockSize {
		return fmt.Errorf("IGE IV must be 32 bytes, got %d", len(iv))
	}
	c.block, c.useAsm = nil, c.keys.expand(key)
	if !c.useAsm {
		block, err := aes.NewCipher(key)
		if err != nil {
			return fmt.Errorf("creating new cipher: %w", err)
		}
		c.block = block
	}
	copy(c.previousCiphertext[:], iv[:aes.BlockSize])
	copy(c.previousPlaintext[:], iv[aes.BlockSize:])
	return nil
}

// DoAES256IGEencrypt supports overlapping buffers.
// A Cipher retains its chaining state and must not be used concurrently.
func (c *Cipher) DoAES256IGEencrypt(in, out []byte) error {
	in, out, err := prepareBuffers(in, out)
	if err != nil {
		return err
	}
	if c.useAsm {
		c.keys.encrypt(&c.previousCiphertext, &c.previousPlaintext, out, in)
	} else {
		cryptBlocks(c.block, false, &c.previousCiphertext, &c.previousPlaintext, out, in)
	}
	return nil
}

// DoAES256IGEdecrypt supports overlapping buffers.
func (c *Cipher) DoAES256IGEdecrypt(in, out []byte) error {
	in, out, err := prepareBuffers(in, out)
	if err != nil {
		return err
	}
	if c.useAsm {
		c.keys.decrypt(&c.previousPlaintext, &c.previousCiphertext, out, in)
	} else {
		cryptBlocks(c.block, true, &c.previousPlaintext, &c.previousCiphertext, out, in)
	}
	return nil
}

// prepareBuffers checks the lengths and trims out to match in. The kernels walk
// forward and load each input block before storing its output, which is unsafe
// only if out starts inside in. In that case the input is moved to out first.
func prepareBuffers(in, out []byte) (_, _ []byte, _ error) {
	if err := isCorrectData(in); err != nil {
		return nil, nil, err
	}
	if len(out) < len(in) {
		return nil, nil, fmt.Errorf("IGE output is shorter than input")
	}
	out = out[:len(in)]
	start, end := uintptr(unsafe.Pointer(&in[0])), uintptr(unsafe.Pointer(&in[len(in)-1]))
	if o := uintptr(unsafe.Pointer(&out[0])); o > start && o <= end {
		copy(out, in)
		in = out
	}
	return in, out, nil
}

// cryptBlocks is the portable kernel. It moves whole blocks so that the 16-byte
// load in the AES code never has to merge two smaller stores.
func cryptBlocks(block cipher.Block, decrypt bool, previousOut, previousIn *[aes.BlockSize]byte, out, in []byte) {
	feedback, last := previousOut[:], *previousIn
	for len(in) >= aes.BlockSize {
		current := [aes.BlockSize]byte(in[:aes.BlockSize])
		dst := out[:aes.BlockSize]
		subtle.XORBytes(dst, current[:], feedback)
		if decrypt {
			block.Decrypt(dst, dst)
		} else {
			block.Encrypt(dst, dst)
		}
		subtle.XORBytes(dst, dst, last[:])
		feedback, last = dst, current
		in, out = in[aes.BlockSize:], out[aes.BlockSize:]
	}
	copy(previousOut[:], feedback)
	*previousIn = last
}

func isCorrectData(data []byte) error {
	if len(data) < aes.BlockSize {
		return ErrDataTooSmall
	}
	if len(data)%aes.BlockSize != 0 {
		return ErrDataNotDivisible
	}
	return nil
}

// --------------------------------------------------------------------------------------------------

func aesKeys(msgKey, authKey []byte, decode bool) (aesKey, aesIv [32]byte) {
	var x int
	if decode {
		x = 8
	} else {
		x = 0
	}

	// https://core.telegram.org/mtproto/description#defining-aes-key-and-initialization-vector
	var input [52]byte
	copy(input[:16], msgKey)
	copy(input[16:], authKey[x:x+36])
	a := sha256.Sum256(input[:])
	copy(input[:36], authKey[40+x:76+x])
	copy(input[36:], msgKey)
	b := sha256.Sum256(input[:])
	copy(aesKey[:8], a[:8])
	copy(aesKey[8:24], b[8:24])
	copy(aesKey[24:], a[24:])
	copy(aesIv[:8], b[:8])
	copy(aesIv[8:24], a[8:24])
	copy(aesIv[24:], b[24:])
	return aesKey, aesIv
}
