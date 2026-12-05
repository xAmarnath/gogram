package utils

import (
	"crypto/rand"
	"sync"
)

type paddingEntropy struct {
	data [4096]byte
	next int
}

var paddingPool = sync.Pool{New: func() any { return &paddingEntropy{next: 4096} }}

// ReadRandomPadding consumes each CSPRNG byte once and never lends pooled storage.
func ReadRandomPadding(dst []byte) error {
	if len(dst) == 0 {
		return nil
	}
	if len(dst) > 4096 {
		_, err := rand.Read(dst)
		return err
	}
	p := paddingPool.Get().(*paddingEntropy)
	err := p.fill(dst)
	paddingPool.Put(p)
	return err
}

func (p *paddingEntropy) fill(dst []byte) error {
	for len(dst) > 0 {
		if p.next == len(p.data) {
			if _, err := rand.Read(p.data[:]); err != nil {
				clear(p.data[:])
				return err
			}
			p.next = 0
		}
		n := copy(dst, p.data[p.next:])
		clear(p.data[p.next : p.next+n])
		p.next += n
		dst = dst[n:]
	}
	return nil
}
