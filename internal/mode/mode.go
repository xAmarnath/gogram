// Copyright (c) 2025 @AmarnathCJD

package mode

import (
	"fmt"
	"github.com/xAmarnath/gogram/internal/utils"
	"io"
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

func writeFrame(w io.Writer, b []byte) error {
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}
