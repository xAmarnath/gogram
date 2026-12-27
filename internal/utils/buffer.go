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

var bufferCapacities = [...]int{
	1024, 2048, 4096, 8192, 16384, 32768, 65536, 131072, 262144,
	524288, 524288 + 4096, 1048576, 1048576 + 4096,
}

var bytePools [len(bufferCapacities)]sync.Pool

func bufferClass(size int) (int, int) {
	for index, capacity := range bufferCapacities {
		if size <= capacity {
			return index, capacity
		}
	}
	return len(bufferCapacities) - 1, bufferCapacities[len(bufferCapacities)-1]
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
