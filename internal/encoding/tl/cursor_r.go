// Copyright (c) 2025 @AmarnathCJD

package tl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"reflect"
	"sync"
)

const largeBufferThreshold = 128 * 1024 // 128KB
const maxVectorElements = 1 << 20

// LargeBytePool reuses large byte buffers (>= 128KB) to reduce heap
// allocations during file downloads. Callers that receive a large []byte
// from TL decoding should call ReleaseLargeBuffer when done with it.
var LargeBytePool = sync.Pool{
	New: func() any {
		var b []byte
		return &b
	},
}

// ReleaseLargeBuffer returns a large byte buffer to the pool for reuse.
// It is safe to call with any slice (small slices are ignored).
func ReleaseLargeBuffer(buf []byte) {
	if cap(buf) >= largeBufferThreshold && cap(buf) <= 1024*1024 {
		buf = buf[:cap(buf)]
		LargeBytePool.Put(&buf)
	}
}

// A Decoder reads and decodes TL values from an input stream.
type Decoder struct {
	buf   []byte
	pos   int
	err   error
	depth int

	// see Decoder.ExpectTypesInInterface description
	expectedTypes []reflect.Type
}

// NewDecoder returns a new decoder that reads from r.
//
// Note: The decoder cannot work with partial data. The entire input must be read before decoding can begin.
func NewDecoder(r io.Reader) (*Decoder, error) {
	const maxDecoderInput = 64 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(r, maxDecoderInput+1))
	if len(data) > maxDecoderInput {
		return nil, fmt.Errorf("decoder input exceeds 64 MiB")
	}
	if err != nil {
		return nil, fmt.Errorf("reading data before decoding: %w", err)
	}

	return &Decoder{buf: data}, nil
}

// NewDecoderBytes returns a new decoder that reads from b.
func NewDecoderBytes(b []byte) *Decoder {
	return &Decoder{buf: b}
}

func (d *Decoder) CheckErr() error { return d.err }

// DecodeChild keeps decoder hints and the nesting budget through gzip wrappers.
func (d *Decoder) DecodeChild(data []byte) (Object, error) {
	child := NewDecoderBytes(data)
	child.expectedTypes = d.expectedTypes
	child.depth = d.depth
	obj := child.decodeRegisteredObject()
	return obj, child.err
}

// ExpectTypesInInterface defines how the decoder should parse implicit objects.
//
// How `expectedTypes` works:
//
// Imagine you want to parse a `[]int32`, but you might also receive `[]int64`, `SomeCustomType`,
// or even `[][]bool`. How do you handle this?
//
// `expectedTypes` stores your predictions. For example, if you encounter an unknown type, it
// will parse it as `int32` instead of `int64`.
//
// If you have predictions deeper than the first unknown type, you can tell the decoder to use those
// predicted values.
//
// So, next time you have a structure with an `any` field that expects to contain `[]float64`
// or similar, use this feature via `d.ExpectTypesInInterface()`.
func (d *Decoder) ExpectTypesInInterface(types ...reflect.Type) {
	d.expectedTypes = types
}

func (d *Decoder) take(size int) []byte {
	if d.err != nil {
		return nil
	}
	if size < 0 || size > len(d.buf)-d.pos {
		d.err = io.ErrUnexpectedEOF
		return nil
	}
	result := d.buf[d.pos : d.pos+size : d.pos+size]
	d.pos += size
	return result
}
func (d *Decoder) remaining() int  { return len(d.buf) - d.pos }
func (d *Decoder) read(buf []byte) { copy(buf, d.take(len(buf))) }
func (d *Decoder) unread(count int) {
	if count < 0 || count > d.pos {
		if d.err == nil {
			d.err = fmt.Errorf("invalid unread size %d", count)
		}
		return
	}
	d.pos -= count
}
func (d *Decoder) PopLong() int64 {
	data := d.take(LongLen)
	if d.err != nil {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(data))
}
func (d *Decoder) PopDouble() float64 { return math.Float64frombits(uint64(d.PopLong())) }
func (d *Decoder) PopUint() uint32 {
	data := d.take(WordLen)
	if d.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint32(data)
}

// With borrow=true, the result aliases the input and must not be pooled.
func (d *Decoder) PopRawBytes(size int, borrow ...bool) []byte {
	data := d.take(size)
	if d.err != nil {
		return nil
	}
	if len(borrow) > 0 && borrow[0] {
		return data
	}
	result := make([]byte, size)
	copy(result, data)
	return result
}

func (d *Decoder) PopBool() bool {
	crc := d.PopUint()
	if d.err != nil {
		return false
	}

	switch crc {
	case CrcTrue:
		return true
	case CrcFalse:
		return false
	default:
		d.err = fmt.Errorf("not a bool value, actually: %#v", crc)
		return false
	}
}

func (d *Decoder) PopNull() {
	crc := d.PopUint()
	if d.err != nil {
		return
	}

	if crc != CrcNull {
		d.err = fmt.Errorf("not a null value, actually: %#v", crc)
		return
	}
}

func (d *Decoder) PopCRC() uint32 {
	return d.PopUint() // The CRC calculation appears to be in big-endian order, but it's not entirely clear.
}

func (d *Decoder) PopInt() int32 {
	return int32(d.PopUint())
}

func (d *Decoder) GetRestOfMessage() ([]byte, error) {
	if d.err != nil {
		return nil, d.err
	}
	return d.PopRawBytes(d.remaining()), nil
}
func (d *Decoder) DumpWithoutRead() ([]byte, error) {
	if d.err != nil {
		return nil, d.err
	}
	return bytes.Clone(d.buf[d.pos:]), nil
}

func (d *Decoder) PopVector(as reflect.Type) any {
	return d.popVector(as, false)
}

func (d *Decoder) popVector(as reflect.Type, ignoreCRC bool) any {
	if d.err != nil {
		return nil
	}
	if !ignoreCRC {
		crc := d.PopCRC()
		if d.err != nil {
			d.err = fmt.Errorf("read crc: %w", d.err)
			return nil
		}

		if crc != CrcVector {
			d.err = fmt.Errorf("not a vector: 0x%08x, want: 0x%08x", crc, CrcVector)
			return nil
		}
	}

	size := d.PopUint()
	if d.err != nil {
		d.err = fmt.Errorf("read vector size: %w", d.err)
		return nil
	}

	if size > maxVectorElements {
		d.err = fmt.Errorf("vector size %d exceeds max %d", size, maxVectorElements)
		return nil
	}

	if uint64(size)*4 > uint64(d.remaining()) {
		d.err = fmt.Errorf("vector size %d exceeds remaining input %d", size, d.remaining())
		return nil
	}
	if uint64(size)*uint64(as.Size()) > 64*1024*1024 {
		d.err = fmt.Errorf("vector allocation exceeds 64MB")
		return nil
	}

	x := reflect.MakeSlice(reflect.SliceOf(as), int(size), int(size))
	for i := 0; i < int(size); i++ {
		val := x.Index(i)
		if as.Kind() == reflect.Pointer {
			val.Set(reflect.New(as.Elem()))
		}

		d.decodeValue(val)
		if d.err != nil {
			return nil
		}

	}

	return x.Interface()
}

// With borrow=true, the result aliases the input and must not be pooled.
func (d *Decoder) PopMessage(borrow ...bool) []byte {
	first := d.take(1)
	if d.err != nil {
		return nil
	}
	size, header := int(first[0]), 1
	if size == 255 {
		d.err = fmt.Errorf("invalid TL bytes length prefix 255")
		return nil
	}
	if size == MagicNumber {
		length := d.take(3)
		if d.err != nil {
			return nil
		}
		size = int(length[0]) | int(length[1])<<8 | int(length[2])<<16
		header = 4
	}
	payload := d.take(size)
	if d.err != nil {
		return nil
	}
	padding := d.take(padding4(size + header))
	if d.err != nil {
		return nil
	}
	for _, value := range padding {
		if value != 0 {
			d.err = fmt.Errorf("nonzero TL bytes padding")
			return nil
		}
	}
	if len(borrow) > 0 && borrow[0] {
		return payload
	}
	var result []byte
	if len(payload) >= largeBufferThreshold {
		holder := LargeBytePool.Get().(*[]byte)
		if cap(*holder) < len(payload) {
			*holder = make([]byte, len(payload))
		}
		result = (*holder)[:len(payload)]
	} else {
		result = make([]byte, len(payload))
	}
	copy(result, payload)
	return result
}

func (d *Decoder) PopString() string { return string(d.PopMessage(true)) }

func (d *Decoder) SetError(err error) {
	if d.err == nil {
		d.err = err
	}
}

// PopVectorLen validates the vector header and allocation bounds. Generated
// decoders pass the in-memory element size before allocating their typed slice.
func (d *Decoder) PopVectorLen(elementSize uintptr) int {
	crc := d.PopCRC()
	if d.err != nil {
		return 0
	}
	if crc != CrcVector {
		d.err = fmt.Errorf("not a vector: 0x%08x", crc)
		return 0
	}
	size := d.PopUint()
	if d.err != nil {
		return 0
	}
	if size > maxVectorElements || uint64(size)*4 > uint64(d.remaining()) || uint64(size)*uint64(elementSize) > 64*1024*1024 {
		d.err = fmt.Errorf("invalid vector size %d (remaining %d)", size, d.remaining())
		return 0
	}
	return int(size)
}

func (d *Decoder) PopObject() Object { return d.decodeRegisteredObject() }

func PopObjectAs[T Object](d *Decoder) T {
	var result T
	obj := d.decodeRegisteredObject()
	if d.err != nil {
		return result
	}
	result, ok := obj.(T)
	if !ok {
		d.err = fmt.Errorf("decoded %T cannot be assigned to %T", obj, result)
	}
	return result
}
