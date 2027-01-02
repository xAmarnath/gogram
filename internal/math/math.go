// Copyright (c) 2025 @AmarnathCJD
package math

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"fmt"
	"math/big"
	"math/bits"

	ige "github.com/xAmarnath/gogram/v2/internal/aes_ige"
)

// DoRSAPad implements the RSA_PAD scheme used by modern Telegram DCs (all CDN
// DCs, and required for MTProto 2.0 handshakes). Spec:
// https://core.telegram.org/mtproto/auth_key
func DoRSAPad(data []byte, key *rsa.PublicKey) ([]byte, error) {
	if key == nil || key.N == nil || key.N.Sign() <= 0 || key.N.BitLen() != 2048 || key.N.Bit(0) == 0 || key.E < 3 || key.E%2 == 0 {
		return nil, fmt.Errorf("DoRSAPad: invalid RSA key")
	}
	if len(data) > 144 {
		return nil, fmt.Errorf("DoRSAPad: data too long (%d > 144)", len(data))
	}

	dataWithPadding := make([]byte, 192)
	copy(dataWithPadding, data)
	if _, err := rand.Read(dataWithPadding[len(data):]); err != nil {
		return nil, fmt.Errorf("DoRSAPad: rand for padding: %w", err)
	}

	dataPadReversed := make([]byte, 192)
	for i, b := range dataWithPadding {
		dataPadReversed[192-1-i] = b
	}

	for range 20 {
		tempKey := make([]byte, 32)
		if _, err := rand.Read(tempKey); err != nil {
			return nil, fmt.Errorf("DoRSAPad: rand for temp_key: %w", err)
		}

		h := sha256.New()
		h.Write(tempKey)
		h.Write(dataWithPadding)
		dataWithHash := make([]byte, 0, 224)
		dataWithHash = append(dataWithHash, dataPadReversed...)
		dataWithHash = append(dataWithHash, h.Sum(nil)...)

		iv := make([]byte, 32)
		cipher, err := ige.NewCipher(tempKey, iv)
		if err != nil {
			return nil, fmt.Errorf("DoRSAPad: aes cipher: %w", err)
		}
		aesEncrypted := make([]byte, 224)
		if err := cipher.DoAES256IGEencrypt(dataWithHash, aesEncrypted); err != nil {
			return nil, fmt.Errorf("DoRSAPad: aes encrypt: %w", err)
		}

		aesHash := sha256.Sum256(aesEncrypted)
		tempKeyXor := make([]byte, 32)
		for i := range tempKeyXor {
			tempKeyXor[i] = tempKey[i] ^ aesHash[i]
		}

		keyAesEncrypted := make([]byte, 0, 256)
		keyAesEncrypted = append(keyAesEncrypted, tempKeyXor...)
		keyAesEncrypted = append(keyAesEncrypted, aesEncrypted...)

		z := big.NewInt(0).SetBytes(keyAesEncrypted)
		if z.Cmp(key.N) >= 0 {
			continue
		}

		exponent := big.NewInt(int64(key.E))
		c := big.NewInt(0).Exp(z, exponent, key.N)
		res := make([]byte, 256)
		cBytes := c.Bytes()
		copy(res[256-len(cBytes):], cBytes)
		return res, nil
	}
	return nil, fmt.Errorf("DoRSAPad: exhausted retries generating key_aes_encrypted < N")
}

func MakeGAB(g int32, g_a, dh_prime *big.Int) (b, g_b, g_ab *big.Int) {
	randmax := big.NewInt(0).SetBit(big.NewInt(0), 2048, 1)
	b = big.NewInt(0)
	randBytes := make([]byte, 256)
	rand.Read(randBytes)
	b.SetBytes(randBytes)
	b.Mod(b, randmax)
	g_b = big.NewInt(0).Exp(big.NewInt(int64(g)), b, dh_prime)
	g_ab = big.NewInt(0).Exp(g_a, b, dh_prime)

	return
}

func ValidateDHParams(g int32, g_a, dh_prime *big.Int) error {
	if dh_prime == nil || g_a == nil {
		return fmt.Errorf("dh: nil parameter")
	}
	if dh_prime.BitLen() != 2048 {
		return fmt.Errorf("dh: dh_prime is not 2048 bits (got %d)", dh_prime.BitLen())
	}
	if !ige.IsSafePrime(dh_prime, g) {
		return fmt.Errorf("dh: unsafe prime or generator")
	}

	two := big.NewInt(2)
	upper := new(big.Int).Sub(dh_prime, two)
	if g_a.Cmp(two) < 0 || g_a.Cmp(upper) > 0 {
		return fmt.Errorf("dh: g_a out of range [2, dh_prime-2]")
	}

	lowerSafe := new(big.Int).SetBit(big.NewInt(0), 1984, 1)
	upperSafe := new(big.Int).Sub(dh_prime, lowerSafe)
	if g_a.Cmp(lowerSafe) <= 0 || g_a.Cmp(upperSafe) >= 0 {
		return fmt.Errorf("dh: g_a outside recommended range [2^1984, dh_prime-2^1984]")
	}
	return nil
}

func ValidateGB(g_b, dh_prime *big.Int) error {
	if !ige.IsSafePublic(g_b, dh_prime) {
		return fmt.Errorf("dh: unsafe g_b")
	}
	return nil
}

func XOR(dst, src []byte) {
	for i := range dst {
		dst[i] ^= src[i]
	}
}

// Factorize splits the composite, at most 64-bit PQ used by MTProto.
// Invalid input or an exhausted search returns nil factors.
func Factorize(pq *big.Int) (*big.Int, *big.Int) {
	if pq == nil || pq.Cmp(big.NewInt(4)) < 0 || pq.BitLen() > 64 || pq.ProbablyPrime(16) {
		return nil, nil
	}
	p, q := factorizeU64(pq.Uint64())
	if p <= 1 || q <= 1 {
		return nil, nil
	}
	return new(big.Int).SetUint64(p), new(big.Int).SetUint64(q)
}

// gcd64 computes GCD(a, b) for uint64.
func gcd64(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// montgomery multiplies modulo an odd n without division. Operands and results
// are below n and carry a factor of 2^64 mod n.
type montgomery struct{ n, inv uint64 } // inv = n^-1 mod 2^64

func newMontgomery(n uint64) montgomery {
	inv := n // correct to 3 bits; each Newton step doubles that
	for range 5 {
		inv *= 2 - n*inv
	}
	return montgomery{n, inv}
}

func (m montgomery) mul(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	q, _ := bits.Mul64(lo*m.inv, m.n)
	r, borrow := bits.Sub64(hi, q, 0)
	return r + m.n&-borrow
}

func (m montgomery) add(a, b uint64) uint64 {
	r, borrow := bits.Sub64(a, m.n-b, 0)
	return r + m.n&-borrow
}

// factorizeU64 splits n with Pollard's rho.
// Returns (p, q) with p <= q, or (0, 0) on failure (extremely unlikely for 62-bit n).
func factorizeU64(n uint64) (uint64, uint64) {
	if n%2 == 0 {
		return 2, n / 2
	}
	if n < 3 {
		return 1, n
	}
	m := newMontgomery(n)
	one := -n % n // 2^64 mod n represents 1
	c := one
	for range 31 {
		if g := m.rho(m.add(one, one), c); g != 1 && g != n {
			return min(g, n/g), max(g, n/g)
		}
		c = m.add(c, one)
	}
	return 0, 0
}

// rho runs Brent's cycle search on y -> y*y + c and returns a divisor of n.
// The result is 1 if the step limit is reached and n if all factors met at once.
func (m montgomery) rho(y, c uint64) uint64 {
	const batch, maxSteps = 512, 1 << 20
	step := func(y uint64) uint64 { return m.add(m.mul(y, y), c) }
	diff := func(x, y uint64) uint64 { return max(x, y) - min(x, y) }

	product := uint64(1)
	for r := 1; r < maxSteps; r *= 2 {
		x := y
		for range r {
			y = step(y)
		}
		for k := 0; k < r; k += batch {
			start := y
			for range min(batch, r-k) {
				y = step(y)
				product = m.mul(product, diff(x, y))
			}
			g := gcd64(product, m.n)
			if g == m.n {
				// Every factor was met inside this batch. Replay it to split them.
				for g = 1; g == 1; {
					start = step(start)
					g = gcd64(diff(x, start), m.n)
				}
			}
			if g != 1 {
				return g
			}
		}
	}
	return 1
}
