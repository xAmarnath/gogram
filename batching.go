package gogram

import (
	"context"
	"net"
	"reflect"
	"sync"
	"time"

	"github.com/xAmarnath/gogram/v2/internal/encoding/tl"
	"github.com/xAmarnath/gogram/v2/internal/mtproto/messages"
	"github.com/xAmarnath/gogram/v2/internal/mtproto/objects"
)

type batchRequest struct {
	ctx     context.Context
	request tl.Object
	body    []byte
	packet  *requestPacket
	hints   []reflect.Type
	done    chan error
}

type requestBatch struct {
	items []*batchRequest
	bytes int
	ready chan struct{}
}

type batchEnvelope struct {
	mu      sync.Mutex
	pending map[int64]chan tl.Object
}

func batchableRequest(request tl.Object) bool {
	if isNotContentRelated(request) || isNullableResponse(request) {
		return false
	}
	switch request.(type) {
	case *objects.AuthBindTempAuthKeyParams, *objects.MessageContainer, *objects.ReqPQMultiParams, *objects.ReqDHParamsParams, *objects.SetClientDHParamsParams:
		return false
	}
	return true
}

func (m *MTProto) queueRequestBatch(ctx context.Context, request tl.Object, packet *requestPacket, hints []reflect.Type) (chan tl.Object, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	body, err := tl.Marshal(request)
	if err != nil {
		return nil, 0, err
	}
	if len(body) > 1024*1024 {
		return m.sendPacketDirect(ctx, request, 0, packet, hints...)
	}
	item := &batchRequest{ctx: ctx, request: request, body: body, packet: packet, hints: hints, done: make(chan error, 1)}
	m.batchMu.Lock()
	group := m.batchPending
	if group != nil && group.bytes+len(body)+16 > 1024*1024 {
		close(group.ready)
		group = nil
		m.batchPending = nil
	}
	if group == nil {
		group = &requestBatch{ready: make(chan struct{})}
		m.batchPending = group
		go m.flushRequestBatch(group)
	}
	group.items = append(group.items, item)
	group.bytes += len(body) + 16
	if len(group.items) >= 100 {
		m.batchPending = nil
		close(group.ready)
	}
	m.batchMu.Unlock()
	err = <-item.done
	if packet.message == nil {
		return nil, 0, err
	}
	return packet.response, packet.message.GetMsgID(), err
}

func (m *MTProto) flushRequestBatch(group *requestBatch) {
	window := m.batchWindow
	if window <= 0 {
		window = 2 * time.Millisecond
	}
	timer := time.NewTimer(window)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-group.ready:
	}
	m.batchMu.Lock()
	if m.batchPending == group {
		m.batchPending = nil
	}
	items := group.items
	m.batchMu.Unlock()
	live := items[:0]
	for _, item := range items {
		if err := item.ctx.Err(); err != nil {
			item.done <- err
		} else {
			live = append(live, item)
		}
	}
	if len(live) == 0 {
		return
	}
	if len(live) == 1 {
		item := live[0]
		_, _, err := m.sendPacketDirect(item.ctx, item.request, 0, item.packet, item.hints...)
		item.done <- err
		return
	}
	err := m.sendRequestBatch(live)
	for _, item := range live {
		if canceled := item.ctx.Err(); canceled != nil {
			item.done <- canceled
		} else {
			item.done <- err
		}
	}
}

func (m *MTProto) sendRequestBatch(items []*batchRequest) error {
	if err := m.writeMu.Lock(context.Background()); err != nil {
		return err
	}
	active := make([]*batchRequest, 0, len(items))
	for _, item := range items {
		if item.ctx.Err() == nil {
			active = append(active, item)
		}
	}
	items = active
	if len(items) == 0 {
		m.writeMu.Unlock()
		return nil
	}
	if len(items) == 1 {
		m.writeMu.Unlock()
		item := items[0]
		_, _, err := m.sendPacketDirect(item.ctx, item.request, 0, item.packet, item.hints...)
		return err
	}
	m.transportMu.Lock()
	tr := m.transport
	if tr == nil || !m.IsTcpActive() || m.disconnected.Load() || m.terminated.Load() || !m.encrypted.Load() || m.serviceModeActivated.Load() {
		m.transportMu.Unlock()
		m.writeMu.Unlock()
		return net.ErrClosed
	}
	key, hash, salt := m.keyForRequest(items[0].request)
	session := m.GetSessionID()
	container := make(objects.MessageContainer, 0, len(items))
	group := &batchEnvelope{pending: make(map[int64]chan tl.Object, len(items))}
	for _, item := range items {
		id := m.genMsgID(m.timeOffset.Load())
		seq := m.UpdateSeqNo()
		msg := &messages.Encrypted{Msg: item.body, MsgID: id, SeqNo: seq, AuthKey: key, AuthKeyHash: hash, Salt: salt, SessionID: session}
		response, changed, envelope := make(chan tl.Object, 1), make(chan struct{}, 1), make(chan tl.Object, 1)
		*item.packet = requestPacket{message: msg, seqNo: seq, sessionID: session, response: response, changed: changed, envelopeResponse: envelope, batch: group}
		m.responseChannels.Add(id, response)
		m.requestChanges.Store(id, changed)
		if len(item.hints) > 0 {
			m.expectedTypes.Add(id, item.hints)
		}
		group.pending[id] = envelope
		container = append(container, msg)
	}
	id := m.genMsgID(m.timeOffset.Load())
	seq := m.GetSeqNo()
	for _, item := range items {
		item.packet.envelopeID = id
	}
	m.batchEnvelopes.Store(id, group)
	m.responseChannels.Add(id, make(chan tl.Object, 1))
	previous, done := m.writeTail, make(chan struct{})
	m.writeTail = done
	m.transportMu.Unlock()
	m.writeMu.Unlock()
	body, err := tl.Marshal(&container)
	if err != nil {
		if previous != nil {
			<-previous
		}
		close(done)
		return err
	}
	outer := &messages.Encrypted{Msg: body, MsgID: id, AuthKey: key, AuthKeyHash: hash, Salt: salt, SessionID: session}
	return m.writeReserved(context.Background(), tr, items[0].request, outer, seq, previous, done)
}

func (m *MTProto) releaseBatchEnvelope(packet *requestPacket) {
	group := packet.batch
	group.mu.Lock()
	delete(group.pending, packet.message.GetMsgID())
	if len(group.pending) == 0 {
		m.batchEnvelopes.Delete(packet.envelopeID)
		m.responseChannels.Delete(packet.envelopeID)
	}
	group.mu.Unlock()
	packet.batch = nil
}
