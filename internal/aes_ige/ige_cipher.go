// Copyright (c) 2025 @AmarnathCJD

package ige

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

type Cipher struct {
	block              cipher.Block
	previousCiphertext [2]uint64
	previousPlaintext  [2]uint64
}

func NewCipher(key, iv []byte) (*Cipher, error) {
	if len(iv) != 2*aes.BlockSize {
		return nil, fmt.Errorf("IGE IV must be 32 bytes, got %d", len(iv))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("creating new cipher: %w", err)
	}
	c := &Cipher{block: block}
	c.previousCiphertext = [2]uint64{binary.LittleEndian.Uint64(iv[:8]), binary.LittleEndian.Uint64(iv[8:16])}
	c.previousPlaintext = [2]uint64{binary.LittleEndian.Uint64(iv[16:24]), binary.LittleEndian.Uint64(iv[24:])}
	return c, nil
}

// DoAES256IGEencrypt supports overlapping buffers.
// A Cipher retains its chaining state and must not be used concurrently.
func (c *Cipher) DoAES256IGEencrypt(in, out []byte) error {
	if err := isCorrectData(in); err != nil {
		return err
	}
	if len(out) < len(in) {
		return fmt.Errorf("IGE output is shorter than input")
	}
	copy(out, in)
	in = out[:len(in)]
	previousCiphertext, previousPlaintext := c.previousCiphertext, c.previousPlaintext
	for i := 0; i < len(in); i += aes.BlockSize {
		plain := [2]uint64{binary.LittleEndian.Uint64(in[i:]), binary.LittleEndian.Uint64(in[i+8:])}
		block := out[i : i+aes.BlockSize]
		binary.LittleEndian.PutUint64(block, plain[0]^previousCiphertext[0])
		binary.LittleEndian.PutUint64(block[8:], plain[1]^previousCiphertext[1])
		c.block.Encrypt(block, block)
		previousCiphertext = [2]uint64{binary.LittleEndian.Uint64(block) ^ previousPlaintext[0], binary.LittleEndian.Uint64(block[8:]) ^ previousPlaintext[1]}
		binary.LittleEndian.PutUint64(block, previousCiphertext[0])
		binary.LittleEndian.PutUint64(block[8:], previousCiphertext[1])
		previousPlaintext = plain
	}
	c.previousCiphertext, c.previousPlaintext = previousCiphertext, previousPlaintext
	return nil
}

// DoAES256IGEdecrypt supports overlapping buffers.
func (c *Cipher) DoAES256IGEdecrypt(in, out []byte) error {
	if err := isCorrectData(in); err != nil {
		return err
	}
	if len(out) < len(in) {
		return fmt.Errorf("IGE output is shorter than input")
	}
	copy(out, in)
	in = out[:len(in)]
	previousCiphertext, previousPlaintext := c.previousCiphertext, c.previousPlaintext
	for i := 0; i < len(in); i += aes.BlockSize {
		encrypted := [2]uint64{binary.LittleEndian.Uint64(in[i:]), binary.LittleEndian.Uint64(in[i+8:])}
		block := out[i : i+aes.BlockSize]
		binary.LittleEndian.PutUint64(block, encrypted[0]^previousPlaintext[0])
		binary.LittleEndian.PutUint64(block[8:], encrypted[1]^previousPlaintext[1])
		c.block.Decrypt(block, block)
		previousPlaintext = [2]uint64{binary.LittleEndian.Uint64(block) ^ previousCiphertext[0], binary.LittleEndian.Uint64(block[8:]) ^ previousCiphertext[1]}
		binary.LittleEndian.PutUint64(block, previousPlaintext[0])
		binary.LittleEndian.PutUint64(block[8:], previousPlaintext[1])
		previousCiphertext = encrypted
	}
	c.previousCiphertext, c.previousPlaintext = previousCiphertext, previousPlaintext
	return nil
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
