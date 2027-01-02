// Copyright (c) 2025 @AmarnathCJD

//go:build !amd64 || purego

package ige

import "crypto/aes"

type roundKeys struct{}

func (*roundKeys) expand([]byte) bool { return false }

func (*roundKeys) encrypt(_, _ *[aes.BlockSize]byte, _, _ []byte) { panic("ige: no assembly") }

func (*roundKeys) decrypt(_, _ *[aes.BlockSize]byte, _, _ []byte) { panic("ige: no assembly") }
