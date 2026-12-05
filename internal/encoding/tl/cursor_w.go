// Copyright (c) 2025 @AmarnathCJD

package tl

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"reflect"
)

type Encoder struct {
	depth int
	w     io.Writer
	buf   []byte
	// this error is last unsuccessful write into w. if this err != nil,
	// write() method will not write anything more.
	err error
}

func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{w: w}
}

func (e *Encoder) write(b []byte) {
	if e.err != nil {
		return
	}

	if e.w == nil {
		e.buf = append(e.buf, b...)
		return
	}
	n, err := e.w.Write(b)
	if err != nil {
		e.err = err
		return
	}

	if n != len(b) {
		e.err = &ErrorPartialWrite{Has: n, Want: len(b)}
	}
}

// CheckErr must be called after encoding has been finished. If this function returns a non-nil value,
// the encoding has failed, and the resulting data should not be used.
func (e *Encoder) CheckErr() error {
	return e.err
}

// PutBool is a very specific type. Since there are separate constructors for true and false,
// they can be considered as two CRC constants.
func (e *Encoder) PutBool(v bool) {
	crc := CrcFalse
	if v {
		crc = CrcTrue
	}

	e.PutUint(uint32(crc))
}

func (e *Encoder) putUint8(v uint8) {
	if e.err != nil {
		return
	}
	if e.w == nil {
		e.buf = append(e.buf, v)
		return
	}
	tmp := [1]byte{v}
	e.write(tmp[:])
}

func (e *Encoder) PutUint(v uint32) {
	if e.err != nil {
		return
	}
	if e.w == nil {
		e.buf = binary.LittleEndian.AppendUint32(e.buf, v)
		return
	}
	var buf [WordLen]byte
	binary.LittleEndian.PutUint32(buf[:], v)
	e.write(buf[:])
}

// PutCRC is an alias for Encoder.PutUint. It is used for better code readability and self-documentation.
func (e *Encoder) PutCRC(v uint32) {
	e.PutUint(v) // The CRC calculation order is unclear, but it is not necessarily big-endian.
}

func (e *Encoder) PutInt(v int32) {
	e.PutUint(uint32(v))
}

func (e *Encoder) PutLong(v int64) {
	if e.err != nil {
		return
	}
	if e.w == nil {
		e.buf = binary.LittleEndian.AppendUint64(e.buf, uint64(v))
		return
	}
	var buf [LongLen]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(v))
	e.write(buf[:])
}

func (e *Encoder) PutDouble(v float64) {
	if e.err != nil {
		return
	}
	if e.w == nil {
		e.buf = binary.LittleEndian.AppendUint64(e.buf, math.Float64bits(v))
		return
	}
	var buf [DoubleLen]byte
	binary.LittleEndian.PutUint64(buf[:], math.Float64bits(v))
	e.write(buf[:])
}

func (e *Encoder) PutMessage(b []byte) {
	size := len(b)
	pad := 0

	maxLen := 1 << 24 // 3 bytes 24 bits, the first one is 0xfe, the remaining 3 times the length
	if size >= maxLen {
		e.err = fmt.Errorf("message entity too large: expect less than %v, got %v", maxLen, size)
		return
	}

	switch {
	case size == 0: // optimization for empty messages
		e.PutUint(0)
		return
	case size < MagicNumber:
		pad = padding4(size + 1)
		e.putUint8(uint8(size))
	default:
		pad = padding4(size)
		e.PutUint(uint32(size)<<8 | MagicNumber)
	}

	e.write(b)

	if pad > 0 && e.err == nil && e.w == nil {
		e.buf = append(e.buf, "\x00\x00\x00"[:pad]...)
	} else if pad > 0 {
		var zero [4]byte
		e.write(zero[:pad])
	}
}

func (e *Encoder) PutString(msg string) {
	size := len(msg)
	pad := 0

	maxLen := 1 << 24 // 3 bytes 24 bits, the first one is 0xfe, the remaining 3 times the length
	if size >= maxLen {
		e.err = fmt.Errorf("message entity too large: expect less than %v, got %v", maxLen, size)
		return
	}

	switch {
	case size == 0: // optimization for empty messages
		e.PutUint(0)
		return
	case size < MagicNumber:
		pad = padding4(size + 1)
		e.putUint8(uint8(size))
	default:
		pad = padding4(size)
		e.PutUint(uint32(size)<<8 | MagicNumber)
	}

	if e.err == nil && e.w == nil {
		e.buf = append(e.buf, msg...)
	} else if e.err == nil {
		n, err := io.WriteString(e.w, msg)
		if err != nil {
			e.err = err
		} else if n != len(msg) {
			e.err = &ErrorPartialWrite{Has: n, Want: len(msg)}
		}
	}

	if pad > 0 && e.err == nil && e.w == nil {
		e.buf = append(e.buf, "\x00\x00\x00"[:pad]...)
	} else if pad > 0 {
		var zero [4]byte
		e.write(zero[:pad])
	}
}

func (e *Encoder) PutRawBytes(b []byte) {
	e.write(b)
}

func (e *Encoder) PutVector(v any) {
	if v == nil {
		e.PutCRC(CrcVector)
		e.PutUint(0)
		return
	}

	slice := reflect.ValueOf(v)
	if slice.Kind() != reflect.Slice {
		e.err = fmt.Errorf("PutVector: not a slice: %s", slice.Type().String())
		return
	}

	e.PutCRC(CrcVector)
	e.PutUint(uint32(slice.Len()))

	for i := range slice.Len() {
		e.encodeValue(slice.Index(i))
		if e.err != nil {
			e.err = fmt.Errorf("[%v]: %w", i, e.err)
			return
		}
	}
}

func (e *Encoder) PutObject(v any) {
	if e.err != nil {
		return
	}
	if v == nil {
		e.err = fmt.Errorf("cannot marshal a nil value")
		return
	}
	if e.depth >= 128 {
		e.err = fmt.Errorf("TL nesting exceeds 128 levels")
		return
	}
	if m, ok := v.(Marshaler); ok {
		value := reflect.ValueOf(v)
		if value.Kind() == reflect.Pointer && value.IsNil() {
			e.err = fmt.Errorf("cannot marshal a nil value")
			return
		}
		e.depth++
		err := m.MarshalTL(e)
		e.depth--
		if err != nil {
			e.err = err
		}
		return
	}
	e.encodeValue(reflect.ValueOf(v))
}

func (e *Encoder) SetError(err error) {
	if e.err == nil {
		e.err = err
	}
}
