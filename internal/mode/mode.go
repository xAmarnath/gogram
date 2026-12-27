// Copyright (c) 2025 @AmarnathCJD

package mode

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/xAmarnath/gogram/v2/internal/utils"
)

// Mode is an interface that defines how the connection sides determine the size of transmitted messages.
// Unlike HTTP or UDP connections, raw TCP connections and WebSockets don't have a standard way to
// determine the size of transmitted or received messages. Their main purpose is to transmit bytes in
// the correct order. Mode allows the connection sides to avoid analyzing traffic or using end-of-message
// sequences.
//
// In the MTProto world, Mode acts like a microprotocol. It packages messages in a container that
// announces its size in advance.
type Mode interface {
	WriteMsg([]byte) error // this is not same as the io.Writer
	ReadMsg(...*utils.ByteBuffer) ([]byte, error)

	// getModeAnnouncement returns announce byte sequence to other side
	getModeAnnouncement() []byte
}

type Variant uint8

const (
	Abridged Variant = iota
	Intermediate
	PaddedIntermediate
	Full
)

func New(v Variant, conn io.ReadWriter) (Mode, error) {
	if conn == nil {
		return nil, ErrInterfaceIsNil
	}

	m, err := initMode(v, conn)
	if err != nil {
		return nil, err
	}
	announcement := m.getModeAnnouncement()
	if len(announcement) != 0 {
		err = writeFrame(conn, announcement)
	}
	if err != nil {
		return nil, fmt.Errorf("can't setup connection: %w", err)
	}

	return m, nil
}

// NewWithoutAnnouncement creates a mode without sending the announcement
// Used for obfuscated connections where protocol ID is embedded in obfuscation handshake
func NewWithoutAnnouncement(v Variant, conn io.ReadWriter) (Mode, error) {
	if conn == nil {
		return nil, ErrInterfaceIsNil
	}

	return initMode(v, conn)
}

func initMode(v Variant, conn io.ReadWriter) (Mode, error) {
	switch v {
	case PaddedIntermediate:
		return &paddedIntermediate{conn: conn}, nil
	case Abridged:
		return &abridged{conn: conn}, nil
	case Intermediate:
		return &intermediate{conn: conn}, nil
	case Full:
		return &full{conn: conn}, nil
	default:
		return nil, ErrModeNotSupported
	}
}

const maxMessageSize = 16 * 1024 * 1024

func readStorage(size int, buffers ...*utils.ByteBuffer) []byte {
	if len(buffers) == 0 || buffers[0] == nil {
		return make([]byte, size)
	}
	return buffers[0].Resize(size)
}

type frameBuffers struct {
	header  [4]byte
	padding [15]byte
	chunks  [3][]byte
	buffers net.Buffers
}

var frameBuffersPool = sync.Pool{New: func() any { return new(frameBuffers) }}

func writeMessage(writer io.Writer, msg []byte, header uint32, headerSize int, padding []byte) error {
	size := headerSize + len(msg) + len(padding)
	scatter, hasScatter := writer.(interface {
		WriteBuffers(net.Buffers) (int64, error)
	})
	tcp, isTCP := writer.(*net.TCPConn)
	if hasScatter || isTCP {
		frame := frameBuffersPool.Get().(*frameBuffers)
		binary.LittleEndian.PutUint32(frame.header[:], header)
		copy(frame.padding[:], padding)
		frame.chunks[0] = frame.header[:headerSize]
		frame.chunks[1] = msg
		count := 2
		if len(padding) > 0 {
			frame.chunks[2] = frame.padding[:len(padding)]
			count = 3
		}
		frame.buffers = frame.chunks[:count]
		var written int64
		var err error
		if hasScatter {
			written, err = scatter.WriteBuffers(frame.buffers)
		} else {
			written, err = frame.buffers.WriteTo(tcp)
		}
		clear(frame.chunks[:])
		frame.buffers = nil
		clear(frame.padding[:])
		frameBuffersPool.Put(frame)
		if err == nil && written != int64(size) {
			return io.ErrShortWrite
		}
		return err
	}
	buffer := utils.AcquireBuffer(size)
	defer buffer.Release()
	binary.LittleEndian.PutUint32(buffer.Data, header)
	copy(buffer.Data[headerSize:], msg)
	copy(buffer.Data[headerSize+len(msg):], padding)
	return writeFrame(writer, buffer.Data)
}

func writeFrame(writer io.Writer, data []byte) error {
	written, err := writer.Write(data)
	if err == nil && written != len(data) {
		return io.ErrShortWrite
	}
	return err
}
