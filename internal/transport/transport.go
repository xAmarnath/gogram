// Copyright (c) 2025 @AmarnathCJD

package transport

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"sync"

	"github.com/xAmarnath/gogram/v2/internal/encoding/tl"
	"github.com/xAmarnath/gogram/v2/internal/mode"
	"github.com/xAmarnath/gogram/v2/internal/mtproto/messages"
	"github.com/xAmarnath/gogram/v2/internal/utils"
)

type Transport interface {
	Close() error
	WriteMsg(msg messages.Common, seqNo int32) error
	ReadMsg() (messages.Common, error)
}

type HTTPLike interface {
	IsHTTP() bool
}

type PreparedWriter interface {
	PrepareMessage(messages.Common, int32) ([]byte, error)
	WritePrepared([]byte) error
}

type transport struct {
	conn    Conn
	mode    Mode
	m       messages.MessageInformator
	writeMu sync.Mutex
}

func NewTransport(m messages.MessageInformator, conn ConnConfig, modeVariant mode.Variant) (Transport, error) {
	if cfg, ok := conn.(HTTPConnConfig); ok {
		return NewHTTPTransport(m, cfg)
	}

	t := &transport{
		m: m,
	}

	var err error
	var isObfuscated bool
	var isMTProxy bool
	switch cfg := conn.(type) {
	case TCPConnConfig:
		t.conn, isObfuscated, err = NewTCP(cfg)
		if cfg.Socks != nil && cfg.Socks.Type == "mtproxy" {
			isMTProxy = true
		}
	case WSConnConfig:
		cfg.ModeVariant = uint8(modeVariant)
		t.conn, err = NewWebSocket(cfg)
		isObfuscated = true
	default:
		return nil, fmt.Errorf("unsupported connection type %T", conn)
	}
	if err != nil {
		return nil, fmt.Errorf("setup connection: %w", err)
	}

	if isMTProxy {
		modeVariant = mode.Intermediate
		if mt, ok := t.conn.(interface{ usesPaddedMode() bool }); ok && mt.usesPaddedMode() {
			modeVariant = mode.PaddedIntermediate
		}
	}

	// already sent in obfuscation handshake
	if isObfuscated {
		t.mode, err = mode.NewWithoutAnnouncement(modeVariant, t.conn)
	} else {
		t.mode, err = mode.New(modeVariant, t.conn)
	}
	if err != nil {
		t.conn.Close()
		return nil, fmt.Errorf("setup mode: %w", err)
	}

	return t, nil
}

func (t *transport) Close() error {
	return t.conn.Close()
}

func (t *transport) WriteMsg(msg messages.Common, seqNo int32) error {
	data, err := t.PrepareMessage(msg, seqNo)
	if err != nil {
		return err
	}
	return t.WritePrepared(data)
}

func (t *transport) PrepareMessage(msg messages.Common, seqNo int32) ([]byte, error) {
	return prepareMessage(t.m, msg, seqNo)
}

func prepareMessage(client messages.MessageInformator, msg messages.Common, seqNo int32) ([]byte, error) {
	var data []byte
	switch message := msg.(type) {
	case *messages.Unencrypted:
		if message == nil {
			return nil, fmt.Errorf("nil unencrypted message")
		}
		data, _ = message.Serialize(client)

	case *messages.Encrypted:
		if message == nil {
			return nil, fmt.Errorf("nil encrypted message")
		}
		var err error
		data, err = message.Serialize(client, seqNo)
		if err != nil {
			return nil, fmt.Errorf("serializing message: %w", err)
		}

	default:
		return nil, fmt.Errorf("supported only mtproto predefined messages, got %T", msg)
	}
	return data, nil
}

func (t *transport) WritePrepared(data []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	err := t.mode.WriteMsg(data)
	if err != nil {
		return fmt.Errorf("sending request: %w", err)
	}
	return nil
}

func (t *transport) ReadMsg() (messages.Common, error) {
	buffer := utils.AcquireBuffer(1024)
	defer buffer.Release()
	data, err := t.mode.ReadMsg(buffer)
	if err != nil {
		switch err {
		case io.EOF, context.Canceled:
			return nil, err
		default:
			return nil, fmt.Errorf("reading message: %w", err)
		}
	}

	if len(data) == tl.WordLen {
		code := int64(int32(binary.LittleEndian.Uint32(data)))
		return nil, ErrCode(code)
	}

	var msg messages.Common
	if isPacketEncrypted(data) {
		key, hash := messages.AuthKeyForPacket(t.m, data)
		msg, err = messages.DeserializeEncrypted(data, key, hash)
	} else {
		msg, err = messages.DeserializeUnencrypted(data)
	}
	if err != nil {
		return nil, fmt.Errorf("parsing message: %w", err)
	}

	mod := msg.GetMsgID() & 3 // Server message IDs must be congruent to 1 or 3 modulo 4.
	if mod != 1 && mod != 3 {
		return nil, fmt.Errorf("wrong bits of message_id: %d", mod)
	}

	return msg, nil
}

func isPacketEncrypted(data []byte) bool {
	if len(data) < tl.DoubleLen {
		return false
	}
	authKeyHash := data[:tl.DoubleLen]
	return binary.LittleEndian.Uint64(authKeyHash) != 0
}

type ErrCode int64

func (e ErrCode) Error() string {
	return fmt.Sprintf("code %v", int64(e))
}
