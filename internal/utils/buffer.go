package utils

import "sync"

type ByteBuffer struct{ Data []byte }

func (b *ByteBuffer) Resize(size int) []byte {
	if size > cap(b.Data) {
		next := AcquireBuffer(size)
		b.Data, next.Data = next.Data, b.Data
		next.Release()
	} else {
		b.Data = b.Data[:size]
	}
	return b.Data
}

var bytePools [11]sync.Pool

func bufferClass(size int) (int, int) {
	index, capacity := 0, 1024
	for capacity < size && index < len(bytePools)-1 {
		index++
		capacity <<= 1
	}
	return index, capacity
}

func AcquireBuffer(size int) *ByteBuffer {
	index, capacity := bufferClass(size)
	if size > capacity {
		return &ByteBuffer{Data: make([]byte, size)}
	}
	if value := bytePools[index].Get(); value != nil {
		b := value.(*ByteBuffer)
		b.Data = b.Data[:size]
		return b
	}
	return &ByteBuffer{Data: make([]byte, size, capacity)}
}

// Release invalidates Data and every view into it.
func (b *ByteBuffer) Release() {
	index, capacity := bufferClass(cap(b.Data))
	if cap(b.Data) == capacity {
		b.Data = b.Data[:0]
		bytePools[index].Put(b)
	}
}
