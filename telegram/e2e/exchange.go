package e2e

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"

	aes "github.com/xAmarnath/gogram/v2/internal/aes_ige"
	"github.com/xAmarnath/gogram/v2/internal/encoding/tl"
)

type keyExchange struct {
	id          int64
	dh          *DH
	key         []byte
	fingerprint int64
	phase       string
}

type OutgoingMessage struct {
	Request  tl.Object
	Sequence int32
	Data     []byte
	action   DecryptedMessageAction
	sent     bool
}

func (chat *SecretChat) PrepareOutgoing(message DecryptedMessage, build func([]byte) tl.Object) (*OutgoingMessage, error) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if chat.State != "ready" || len(chat.SharedKey) != KeySize {
		return nil, errors.New("secret chat not ready")
	}
	if message == nil || reflect.ValueOf(message).Kind() == reflect.Pointer && reflect.ValueOf(message).IsNil() {
		return nil, errors.New("nil secret message")
	}
	if service, ok := message.(*DecryptedMessageService); ok {
		if service.Action == nil || reflect.ValueOf(service.Action).Kind() == reflect.Pointer && reflect.ValueOf(service.Action).IsNil() {
			return nil, errors.New("nil secret service action")
		}
	}
	if build == nil || chat.OutSeqNoCounter < 0 || chat.InSeqNoCounter < 0 || chat.OutSeqNoCounter >= math.MaxInt32/2 || chat.InSeqNoCounter >= math.MaxInt32/2 {
		return nil, errors.New("invalid secret message state")
	}
	if len(chat.outgoing) >= 1024 {
		return nil, errors.New("too many unacknowledged secret messages")
	}
	parity := int32(0)
	if chat.IsOriginator {
		parity = 1
	}
	plaintext, err := SerializeDecryptedMessage(message, CurrentLayer, 2*chat.InSeqNoCounter+1-parity, 2*chat.OutSeqNoCounter+parity)
	if err != nil {
		return nil, err
	}
	defer clear(plaintext)
	msgKey, encrypted, err := aes.EncryptMessageMTProto(chat.SharedKey, plaintext, chat.IsOriginator)
	if err != nil {
		return nil, err
	}
	data := binary.LittleEndian.AppendUint64(nil, uint64(chat.KeyFingerprint))
	data = append(data, msgKey...)
	data = append(data, encrypted...)
	if chat.outgoingBytes+len(data) > 16<<20 {
		clear(data)
		return nil, errors.New("unacknowledged secret messages exceed 16 MiB")
	}
	request := build(data)
	if request == nil || reflect.ValueOf(request).Kind() == reflect.Pointer && reflect.ValueOf(request).IsNil() {
		clear(data)
		return nil, errors.New("nil secret request")
	}
	encoded, err := tl.Marshal(request)
	clear(encoded)
	if err != nil {
		clear(data)
		return nil, err
	}
	out := &OutgoingMessage{Request: request, Sequence: chat.OutSeqNoCounter, Data: data}
	if service, ok := message.(*DecryptedMessageService); ok {
		out.action = service.Action
	}
	if chat.outgoing == nil {
		chat.outgoing = make(map[int32]*OutgoingMessage)
	}
	chat.outgoing[out.Sequence] = out
	chat.outgoingBytes += len(data)
	chat.pending = append(chat.pending, out)
	chat.OutSeqNoCounter++
	chat.MessageCount++
	chat.outgoingCount++
	chat.LastMessageTime = time.Now()
	return out, nil
}

func (chat *SecretChat) PendingOutgoing() *OutgoingMessage {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	if len(chat.pending) == 0 || chat.State != "ready" {
		return nil
	}
	return chat.pending[0]
}

func (chat *SecretChat) CompleteOutgoing(out *OutgoingMessage) error {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if len(chat.pending) == 0 || chat.pending[0] != out || chat.State != "ready" {
		return errors.New("secret outgoing message changed")
	}
	if action, ok := out.action.(*DecryptedMessageActionCommitKey); ok && chat.KeyFingerprint != action.KeyFingerprint {
		if chat.exchange == nil || chat.exchange.phase != "committing" || chat.exchange.id != action.ExchangeID || chat.exchange.fingerprint != action.KeyFingerprint {
			return errors.New("secret key exchange changed before commit")
		}
		chat.installExchangeKey(true)
	}
	out.sent = true
	chat.pending[0] = nil
	chat.pending = chat.pending[1:]
	chat.pruneOutgoing()
	return nil
}

func (chat *SecretChat) pruneOutgoing() {
	for sequence, out := range chat.outgoing {
		if sequence < chat.remoteAck && out.sent {
			chat.outgoingBytes -= len(out.Data)
			clear(out.Data)
			delete(chat.outgoing, sequence)
		}
	}
}

func (chat *SecretChat) RequestsToResend(start, end int32) ([]tl.Object, error) {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	parity := int32(0)
	if chat.IsOriginator {
		parity = 1
	}
	if start < 0 || end < start || start%2 != parity || end%2 != parity || int64(end)-int64(start) > 2046 {
		return nil, errors.New("invalid secret resend range")
	}
	requests := make([]tl.Object, 0, (end-start)/2+1)
	for sequence := int64(start); sequence <= int64(end); sequence += 2 {
		out := chat.outgoing[int32(sequence)/2]
		if out == nil {
			return nil, errors.New("requested secret message is no longer available")
		}
		requests = append(requests, out.Request)
	}
	return requests, nil
}

func (m *SecretChatManager) CreateSecretChat(chatID int32, userID int64, prime []byte, g int32, extraEntropy []byte) (*SecretChat, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	dh, err := NewDH(prime, g)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create DH: %w", err)
	}

	if err := dh.GenerateKey(extraEntropy); err != nil {
		return nil, nil, fmt.Errorf("failed to generate key: %w", err)
	}

	chat := &SecretChat{
		ID:           chatID,
		UserID:       userID,
		Layer:        MinLayer,
		TTL:          0,
		IsOriginator: true,
		State:        "requested",
		DH:           dh,
		CreatedAt:    time.Now(),
		KeyCreatedAt: time.Now(),
	}

	m.chats[chatID] = chat

	return chat, dh.GA.Bytes(), nil
}

func (m *SecretChatManager) AcceptSecretChat(chatID int32, accessHash int64, userID int64, adminID int64, ourSelfID int64, gA []byte, prime []byte, g int32, extraEntropy []byte) (*SecretChat, []byte, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	dh, err := NewDH(prime, g)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("failed to create DH: %w", err)
	}

	if err := dh.GenerateKey(extraEntropy); err != nil {
		return nil, nil, 0, fmt.Errorf("failed to generate key: %w", err)
	}

	if err := dh.ComputeSharedKey(gA); err != nil {
		return nil, nil, 0, fmt.Errorf("failed to compute shared key: %w", err)
	}

	fingerprint := ComputeKeyFingerprint(dh.SharedKey)

	chat := &SecretChat{
		ID:                 chatID,
		AccessHash:         accessHash,
		UserID:             userID,
		AdminID:            adminID,
		SharedKey:          dh.SharedKey,
		KeyFingerprint:     fingerprint,
		initialFingerprint: fingerprint,
		Layer:              MinLayer,
		TTL:                0,
		IsOriginator:       false,
		State:              "ready",
		DH:                 dh,
		CreatedAt:          time.Now(),
		KeyCreatedAt:       time.Now(),
		LastMessageTime:    time.Now(),
	}

	m.chats[chatID] = chat

	return chat, dh.GA.Bytes(), fingerprint, nil
}

func (m *SecretChatManager) CompleteKeyExchange(chatID int32, gB []byte, fingerprint int64, ourSelfID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	chat, exists := m.chats[chatID]
	if !exists {
		return errors.New("secret chat not found")
	}

	chat.mu.Lock()
	defer chat.mu.Unlock()

	if chat.State == "ready" {
		if fingerprint != chat.initialFingerprint {
			return errors.New("initial key fingerprint mismatch")
		}
		return nil
	}
	if chat.State != "requested" {
		return errors.New("secret chat is not awaiting a key exchange")
	}
	if err := chat.DH.ComputeSharedKey(gB); err != nil {
		return fmt.Errorf("failed to compute shared key: %w", err)
	}

	expectedFingerprint := ComputeKeyFingerprint(chat.DH.SharedKey)
	if expectedFingerprint != fingerprint {
		return fmt.Errorf("key fingerprint mismatch: expected %d, got %d", expectedFingerprint, fingerprint)
	}

	chat.SharedKey = chat.DH.SharedKey
	chat.KeyFingerprint = fingerprint
	chat.initialFingerprint = fingerprint
	chat.AdminID = ourSelfID
	chat.State = "ready"
	chat.LastMessageTime = time.Now()

	return nil
}

func (chat *SecretChat) ShouldRekey() bool {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	return chat.State == "ready" && chat.exchange == nil && len(chat.previousKey) == 0 && (chat.MessageCount >= 100 ||
		(chat.outgoingCount > 0 && time.Since(chat.KeyCreatedAt) > 7*24*time.Hour))
}

func (chat *SecretChat) GetKeyFingerprint() int64 {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	return chat.KeyFingerprint
}

func (chat *SecretChat) BeginRekey() (DecryptedMessageAction, error) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if chat.State != "ready" || chat.DH == nil {
		return nil, errors.New("secret chat has no established DH parameters")
	}
	if chat.exchange != nil || len(chat.previousKey) != 0 {
		return nil, nil
	}
	dh, err := NewDH(chat.DH.Prime.Bytes(), chat.DH.G)
	if err != nil {
		return nil, err
	}
	if err := dh.GenerateKey(nil); err != nil {
		return nil, err
	}
	id, err := GenerateRandomID()
	if err != nil {
		destroyDHSecret(dh)
		return nil, err
	}
	chat.exchange = &keyExchange{id: id, dh: dh, phase: "requested"}
	chat.PendingRekey = true
	return &DecryptedMessageActionRequestKey{ExchangeID: id, GA: dh.GA.Bytes()}, nil
}

func (chat *SecretChat) HandleKeyAction(action DecryptedMessageAction) (DecryptedMessageAction, error) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if chat.State != "ready" {
		return nil, errors.New("secret chat not ready")
	}
	switch action := action.(type) {
	case *DecryptedMessageActionRequestKey:
		if action == nil || chat.DH == nil {
			return nil, errors.New("invalid secret key request")
		}
		if len(chat.previousKey) != 0 {
			return &DecryptedMessageActionAbortKey{ExchangeID: action.ExchangeID}, nil
		}
		if current := chat.exchange; current != nil {
			if current.phase != "requested" {
				if current.id == action.ExchangeID {
					return nil, nil
				}
				return &DecryptedMessageActionAbortKey{ExchangeID: action.ExchangeID}, nil
			}
			if current.id > action.ExchangeID {
				return nil, nil
			}
			if current.id == action.ExchangeID {
				chat.clearExchange()
				return nil, nil
			}
			chat.clearExchange()
		}
		dh, err := NewDH(chat.DH.Prime.Bytes(), chat.DH.G)
		if err == nil {
			err = dh.GenerateKey(nil)
		}
		if err == nil {
			err = dh.ComputeSharedKey(action.GA)
		}
		if err != nil {
			destroyDHSecret(dh)
			return &DecryptedMessageActionAbortKey{ExchangeID: action.ExchangeID}, nil
		}
		chat.exchange = &keyExchange{id: action.ExchangeID, dh: dh, key: bytes.Clone(dh.SharedKey), fingerprint: ComputeKeyFingerprint(dh.SharedKey), phase: "accepted"}
		chat.PendingRekey = true
		return &DecryptedMessageActionAcceptKey{ExchangeID: action.ExchangeID, GB: dh.GA.Bytes(), KeyFingerprint: chat.exchange.fingerprint}, nil
	case *DecryptedMessageActionAcceptKey:
		if action == nil {
			return nil, errors.New("invalid secret key acceptance")
		}
		x := chat.exchange
		if x != nil && x.id == action.ExchangeID && x.phase == "committing" {
			return nil, nil
		}
		if x == nil || x.id != action.ExchangeID || x.phase != "requested" {
			return &DecryptedMessageActionAbortKey{ExchangeID: action.ExchangeID}, nil
		}
		if err := x.dh.ComputeSharedKey(action.GB); err != nil || ComputeKeyFingerprint(x.dh.SharedKey) != action.KeyFingerprint {
			chat.clearExchange()
			return &DecryptedMessageActionAbortKey{ExchangeID: action.ExchangeID}, nil
		}
		x.key, x.fingerprint, x.phase = bytes.Clone(x.dh.SharedKey), action.KeyFingerprint, "committing"
		return &DecryptedMessageActionCommitKey{ExchangeID: x.id, KeyFingerprint: x.fingerprint}, nil
	case *DecryptedMessageActionCommitKey:
		if action == nil {
			return nil, errors.New("invalid secret key commit")
		}
		x := chat.exchange
		if x == nil || x.phase != "accepted" || x.id != action.ExchangeID || x.fingerprint != action.KeyFingerprint {
			return nil, errors.New("unexpected secret key commit")
		}
		chat.installExchangeKey(false)
		return &DecryptedMessageActionNoop{}, nil
	case *DecryptedMessageActionAbortKey:
		if action != nil && chat.exchange != nil && chat.exchange.id == action.ExchangeID && chat.exchange.phase != "committing" {
			chat.clearExchange()
		}
	case *DecryptedMessageActionNotifyLayer:
		if action != nil && action.Layer > chat.Layer {
			chat.Layer = action.Layer
		}
	}
	return nil, nil
}

func (chat *SecretChat) DecryptWithFingerprint(fingerprint int64, msgKey, encrypted []byte) ([]byte, error) {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	if chat.State != "ready" {
		return nil, errors.New("secret chat not ready")
	}
	var key []byte
	switch {
	case fingerprint == chat.KeyFingerprint:
		key = chat.SharedKey
	case len(chat.previousKey) != 0 && fingerprint == chat.previousFingerprint:
		key = chat.previousKey
	case chat.exchange != nil && len(chat.exchange.key) == KeySize && fingerprint == chat.exchange.fingerprint:
		key = chat.exchange.key
	default:
		return nil, errors.New("unknown secret key fingerprint")
	}
	return aes.DecryptMessageMTProto(key, msgKey, encrypted, !chat.IsOriginator)
}

func (chat *SecretChat) ConfirmIncomingKey(fingerprint int64) error {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if fingerprint == chat.KeyFingerprint {
		clear(chat.previousKey)
		chat.previousKey = nil
		chat.previousFingerprint = 0
		return nil
	}
	if len(chat.previousKey) != 0 && fingerprint == chat.previousFingerprint {
		return nil
	}
	if chat.exchange != nil && len(chat.exchange.key) == KeySize && fingerprint == chat.exchange.fingerprint {
		chat.installExchangeKey(false)
		return nil
	}
	return errors.New("unknown secret key fingerprint")
}

func destroyDHSecret(dh *DH) {
	if dh != nil {
		clear(dh.SharedKey)
		dh.SharedKey = nil
		if dh.A != nil {
			clear(dh.A.Bits())
			dh.A = nil
		}
	}
}

func (chat *SecretChat) clearExchange() {
	if chat.exchange != nil {
		clear(chat.exchange.key)
		destroyDHSecret(chat.exchange.dh)
	}
	chat.exchange = nil
	chat.PendingRekey = false
}

func (chat *SecretChat) preserveKeyHash() {
	if len(chat.keyHash) == 0 && len(chat.SharedKey) == KeySize {
		sha1sum, sha256sum := sha1.Sum(chat.SharedKey), sha256.Sum256(chat.SharedKey)
		chat.keyHash = append(bytes.Clone(sha1sum[:16]), sha256sum[:20]...)
	}
}

func (chat *SecretChat) GetKeyHash() []byte {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	chat.preserveKeyHash()
	return bytes.Clone(chat.keyHash)
}

func (chat *SecretChat) installExchangeKey(keepPrevious bool) {
	chat.preserveKeyHash()
	next, fingerprint := bytes.Clone(chat.exchange.key), chat.exchange.fingerprint
	clear(chat.previousKey)
	chat.previousKey, chat.previousFingerprint = nil, 0
	if keepPrevious {
		chat.previousKey, chat.previousFingerprint = bytes.Clone(chat.SharedKey), chat.KeyFingerprint
	}
	clear(chat.SharedKey)
	destroyDHSecret(chat.DH)
	chat.SharedKey, chat.KeyFingerprint = next, fingerprint
	chat.KeyCreatedAt, chat.MessageCount = time.Now(), 0
	chat.outgoingCount = 0
	chat.clearExchange()
}

func (chat *SecretChat) CheckReady() error {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	if chat.State != "ready" || len(chat.SharedKey) != KeySize {
		return fmt.Errorf("secret chat is %s", chat.State)
	}
	return nil
}

func (chat *SecretChat) RetainDecoded(data []byte, layer *DecryptedMessageLayer) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if chat.decoded == nil {
		chat.decoded = make(map[[32]byte]*DecryptedMessageLayer)
	}
	chat.decoded[sha256.Sum256(data)] = layer
}
func (chat *SecretChat) ReleaseDecoded(data []byte) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	delete(chat.decoded, sha256.Sum256(data))
}
func (chat *SecretChat) Decoded(data []byte) *DecryptedMessageLayer {
	chat.mu.RLock()
	defer chat.mu.RUnlock()
	return chat.decoded[sha256.Sum256(data)]
}
