// Copyright (c) 2025 @AmarnathCJD

package mode

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/xAmarnath/gogram/v2/internal/encoding/tl"
	"github.com/xAmarnath/gogram/v2/internal/utils"
)

// paddedIntermediate implements the padded intermediate MTProto transport.
// Frame format:
//   - 4 bytes little-endian: total length (payload + padding)
//   - payload bytes (must be multiple of 4)
//   - 0..15 bytes of random padding
type paddedIntermediate struct {
	conn io.ReadWriter
}

var _ Mode = (*paddedIntermediate)(nil)

var transportModePaddedIntermediate = [...]byte{0xdd, 0xdd, 0xdd, 0xdd} // meta:immutable

func (*paddedIntermediate) getModeAnnouncement() []byte {
	return transportModePaddedIntermediate[:]
}

func (m *paddedIntermediate) WriteMsg(msg []byte) error {
	if len(msg) < 4 || len(msg) > maxMessageSize-15 {
		return fmt.Errorf("invalid message size: %d", len(msg))
	}
	if len(msg)%tl.WordLen != 0 {
		return ErrNotMultiple{Len: len(msg)}
	}

	// Choose random padding between 0..15 bytes
	var pad [16]byte
	if err := utils.ReadRandomPadding(pad[:]); err != nil {
		return err
	}
	padLen := int(pad[0] & 0x0F)

	total := len(msg) + padLen

	buffer := utils.AcquireBuffer(4 + total)
	defer buffer.Release()
	binary.LittleEndian.PutUint32(buffer.Data, uint32(total))
	copy(buffer.Data[4:], msg)
	copy(buffer.Data[4+len(msg):], pad[1:1+padLen])
	return writeFrame(m.conn, buffer.Data)
}

func (m *paddedIntermediate) ReadMsg(buffer ...*utils.ByteBuffer) ([]byte, error) {
	lenBuf := make([]byte, 4)
	n, err := io.ReadFull(m.conn, lenBuf)
	if err != nil {
		return nil, err
	}
	if n != 4 {
		return nil, fmt.Errorf("size is not length of int32, expected 4 bytes, got %d", n)
	}

	total := int(binary.LittleEndian.Uint32(lenBuf))
	if total < 4 || total > maxMessageSize {
		return nil, fmt.Errorf("invalid message size: %d", total)
	}

	buf := readStorage(total, buffer...)
	if _, err := io.ReadFull(m.conn, buf); err != nil {
		return nil, err
	}

	// Transport errors contain one signed word followed by up to 15 padding bytes.
	if len(buf) <= 19 && int32(binary.LittleEndian.Uint32(buf[:4])) < -1 {
		return buf[:4], nil
	}
	if len(buf) >= 24 {
		authKeyID := binary.LittleEndian.Uint64(buf[:8])
		if authKeyID == 0 {
			innerLen := int(binary.LittleEndian.Uint32(buf[16:20]))
			expected := 20 + innerLen
			if innerLen >= 4 && innerLen%4 == 0 && innerLen <= len(buf)-20 {
				buf = buf[:expected]
			} else {
				return nil, fmt.Errorf("invalid unencrypted payload or padding length: inner=%d total=%d", innerLen, len(buf))
			}
		} else if len(buf)%16 != 8 {
			buf = buf[:((len(buf)-8)/16)*16+8]
		}
	} else if len(buf)%tl.WordLen != 0 {
		buf = buf[:(len(buf)/tl.WordLen)*tl.WordLen]
	}

	return buf, nil
}
