// Copyright (c) 2025 @AmarnathCJD

package messages

// messages provides functions for encoding and decoding messages in MTProto.
// It handles the serialization and deserialization of messages using the MTProto protocol.
import (
	"bytes"
	"crypto/subtle"
	"encoding/binary"
	"fmt"

	"errors"

	ige "github.com/xAmarnath/gogram/internal/aes_ige"
	"github.com/xAmarnath/gogram/internal/utils"
)

// Common is a message (either encrypted or unencrypted) used for communication between the client and server.
type Common interface {
	GetMsg() []byte
	GetMsgID() int64
	GetSeqNo() int
}

type Encrypted struct {
	Msg         []byte
	MsgID       int64
	AuthKeyHash []byte
	AuthKey     []byte

	Salt      int64
	SessionID int64
	SeqNo     int32
	MsgKey    []byte
	header    [24]byte // owned header storage for received messages
}

func (msg *Encrypted) Serialize(client MessageInformator, seqNo int32) ([]byte, error) {
	key, keyHash, salt, session := msg.AuthKey, msg.AuthKeyHash, msg.Salt, msg.SessionID
	if key == nil {
		key = client.GetAuthKey()
		salt, session = client.GetServerSalt(), client.GetSessionID()
		keyHash = nil
	}
	if len(key) != 256 {
		return nil, ige.ErrKeySize
	}
	if len(keyHash) != 8 {
		keyHash = utils.AuthKeyHash(key)
	}
	plainLen := 32 + len(msg.Msg)
	frame := make([]byte, 24+plainLen, 24+plainLen+ige.PaddingSize(plainLen))
	putPacket(frame[24:], msg.Msg, msg.MsgID, seqNo, salt, session)
	encrypted, msgKey, err := ige.EncryptInPlace(frame[24:], key, false)
	if err != nil {
		return nil, fmt.Errorf("encrypting: %w", err)
	}
	frame = frame[:24+len(encrypted)]
	copy(frame[:8], keyHash)
	copy(frame[8:24], msgKey[:])
	return frame, nil
}

// The optional cached hash must belong to the supplied key; nil computes it.
func DeserializeEncrypted(data, authKey []byte, cachedHash ...[]byte) (*Encrypted, error) {
	var keyHash []byte
	if len(cachedHash) > 0 {
		keyHash = cachedHash[0]
	}
	if len(authKey) != 256 || len(data) < 24+48 || (len(data)-24)%16 != 0 {
		return nil, errors.New("invalid encrypted message or authorization key length")
	}
	if len(keyHash) != 8 {
		keyHash = utils.AuthKeyHash(authKey)
	}
	if subtle.ConstantTimeCompare(data[:8], keyHash) != 1 {
		return nil, errors.New("wrong encryption key")
	}
	msg := new(Encrypted)
	copy(msg.header[:], data[:24])
	msg.AuthKeyHash, msg.MsgKey = msg.header[:8:8], msg.header[8:24:24]
	decrypted, err := ige.Decrypt(data[24:], authKey, msg.MsgKey)
	if err != nil {
		return nil, fmt.Errorf("decrypting message: %w", err)
	}
	// Authenticate before interpreting fields, including length and padding.
	msgKey := ige.MessageKey(authKey, decrypted, true)
	if subtle.ConstantTimeCompare(msgKey, msg.MsgKey) != 1 {
		return nil, errors.New("wrong message key, can't trust sender")
	}
	msg.Salt = int64(binary.LittleEndian.Uint64(decrypted))
	msg.SessionID = int64(binary.LittleEndian.Uint64(decrypted[8:]))
	msg.MsgID = int64(binary.LittleEndian.Uint64(decrypted[16:]))
	msg.SeqNo = int32(binary.LittleEndian.Uint32(decrypted[24:]))
	messageLen := int32(binary.LittleEndian.Uint32(decrypted[28:]))
	if messageLen < 4 || messageLen%4 != 0 || int64(messageLen) > int64(len(decrypted)-32) {
		return nil, fmt.Errorf("invalid encrypted message length: %d (payload %d)", messageLen, len(decrypted))
	}
	paddingLen := len(decrypted) - 32 - int(messageLen)
	if paddingLen < 12 || paddingLen > 1024 {
		return nil, fmt.Errorf("invalid encrypted message padding length: %d", paddingLen)
	}
	if msg.SeqNo < 0 {
		return nil, errors.New("negative message sequence number")
	}
	if mod := msg.MsgID & 3; mod != 1 && mod != 3 {
		return nil, fmt.Errorf("wrong bits of message_id: %d", mod)
	}
	// Decrypt allocated this buffer: it never aliases a borrowed transport frame.
	msg.Msg = decrypted[32 : 32+int(messageLen) : 32+int(messageLen)]
	return msg, nil
}

func (msg *Encrypted) GetMsg() []byte {
	return msg.Msg
}

func (msg *Encrypted) GetMsgID() int64 {
	return msg.MsgID
}

func (msg *Encrypted) GetSeqNo() int {
	return int(msg.SeqNo)
}

type Unencrypted struct {
	Msg   []byte
	MsgID int64
}

func (msg *Unencrypted) Serialize(_ MessageInformator) ([]byte, error) {
	frame := make([]byte, 20+len(msg.Msg))
	binary.LittleEndian.PutUint64(frame[8:], uint64(msg.MsgID))
	binary.LittleEndian.PutUint32(frame[16:], uint32(len(msg.Msg)))
	copy(frame[20:], msg.Msg)
	return frame, nil
}

func DeserializeUnencrypted(data []byte) (*Unencrypted, error) {
	if len(data) < 24 || binary.LittleEndian.Uint64(data[:8]) != 0 {
		return nil, errors.New("invalid unencrypted message header")
	}
	id := int64(binary.LittleEndian.Uint64(data[8:]))
	if mod := id & 3; mod != 1 && mod != 3 {
		return nil, fmt.Errorf("wrong bits of message_id: %#v", uint64(mod))
	}
	length := binary.LittleEndian.Uint32(data[16:])
	if length < 4 || length%4 != 0 || uint64(len(data)-20) != uint64(length) {
		return nil, fmt.Errorf("message not equal defined size: have %v, want %v", len(data), length)
	}
	return &Unencrypted{MsgID: id, Msg: bytes.Clone(data[20:])}, nil
}

func (msg *Unencrypted) GetMsg() []byte {
	return msg.Msg
}

func (msg *Unencrypted) GetMsgID() int64 {
	return msg.MsgID
}

func (msg *Unencrypted) GetSeqNo() int {
	return 0
}

// ------------------------------------------------------------------------------------------
//
// MessageInformator is used to provide information about the current session for message serialization.
// It is essentially an MTProto data structure.
type MessageInformator interface {
	GetSessionID() int64
	GetSeqNo() int32
	GetServerSalt() int64
	GetAuthKey() []byte
}

type packetInfo struct {
	key           []byte
	salt, session int64
	seq           int32
}

func (p packetInfo) GetAuthKey() []byte   { return p.key }
func (p packetInfo) GetSessionID() int64  { return p.session }
func (p packetInfo) GetServerSalt() int64 { return p.salt }
func (p packetInfo) GetSeqNo() int32      { return p.seq }

// AuthKeyForPacket permits a client rotating temporary keys to decrypt late
// replies with the key named in their authenticated envelope.
func AuthKeyForPacket(client MessageInformator, packet []byte) (key, hash []byte) {
	if resolver, ok := client.(interface{ GetAuthKeyForHash([]byte) []byte }); ok && len(packet) >= 8 {
		return resolver.GetAuthKeyForHash(packet[:8]), packet[:8]
	}
	return client.GetAuthKey(), nil
}

func serializePacket(client MessageInformator, msg []byte, messageID int64, seqNo int32) []byte {
	data := make([]byte, 32+len(msg))
	putPacket(data, msg, messageID, seqNo, client.GetServerSalt(), client.GetSessionID())
	return data
}

func putPacket(data, msg []byte, messageID int64, seqNo int32, salt, session int64) {
	binary.LittleEndian.PutUint64(data, uint64(salt))
	binary.LittleEndian.PutUint64(data[8:], uint64(session))
	binary.LittleEndian.PutUint64(data[16:], uint64(messageID))
	binary.LittleEndian.PutUint32(data[24:], uint32(seqNo))
	binary.LittleEndian.PutUint32(data[28:], uint32(len(msg)))
	copy(data[32:], msg)
}
