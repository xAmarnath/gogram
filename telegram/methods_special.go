// Copyright (c) 2025 @AmarnathCJD

package telegram

import (
	"context"
	"fmt"
	"reflect"

	"github.com/xAmarnath/gogram/v2/internal/encoding/tl"
)

// TLObject is a Telegram request or value that can be encoded in TL.
type TLObject = tl.Object

type InvokeAfterMsgParams struct {
	MsgID int64
	Query tl.Object
}

func (*InvokeAfterMsgParams) CRC() uint32 { return 0xcb9f372d }

func (c *Client) InvokeAfterMsg(msgID int64, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeAfterMsgParams{MsgID: msgID, Query: query}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeAfterMsg: %w", err)
	}
	return data, nil
}

type InvokeAfterMsgsParams struct {
	MsgIDs []int64
	Query  tl.Object
}

func (*InvokeAfterMsgsParams) CRC() uint32 { return 0x3dc4b4f0 }

func (c *Client) InvokeAfterMsgs(msgIDs []int64, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeAfterMsgsParams{MsgIDs: msgIDs, Query: query}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeAfterMsgs: %w", err)
	}
	return data, nil
}

type InitConnectionParams struct {
	ApiID          int32             // Application identifier (see. App configuration)
	DeviceModel    string            // Device model
	SystemVersion  string            // Operation system version
	AppVersion     string            // Application version
	SystemLangCode string            // Code for the language used on the device's OS, ISO 639-1 standard
	LangPack       string            // Language pack to use
	LangCode       string            // Code for the language used on the client, ISO 639-1 standard
	Proxy          *InputClientProxy `tl:"flag:0"` // Info about an MTProto proxy
	Params         JsonValue         `tl:"flag:1"` // Additional initConnection parameters. For now, only the tz_offset field is supported, for specifying timezone offset in seconds.
	Query          tl.Object         // The query itself
}

func (*InitConnectionParams) CRC() uint32 {
	return 0xc1cd5ea9
}

func (*InitConnectionParams) FlagIndex() int {
	return 0
}

func (c *Client) InitConnection(params *InitConnectionParams, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), params, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InitConnection: %w", err)
	}

	return data, nil
}

type InvokeWithLayerParams struct {
	Layer int32
	Query tl.Object
}

func (*InvokeWithLayerParams) CRC() uint32 {
	return 0xda9b0d0d
}

func (c *Client) InvokeWithLayer(layer int, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithLayerParams{
		Layer: int32(layer),
		Query: query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithLayer: %w", err)
	}

	return data, nil
}

type InvokeWithoutUpdatesParams struct {
	Query tl.Object
}

func (*InvokeWithoutUpdatesParams) CRC() uint32 {
	return 0xbf9459b7
}

func (c *Client) InvokeWithoutUpdates(query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithoutUpdatesParams{
		Query: query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithoutUpdates: %w", err)
	}
	return data, nil
}

type InvokeWithMessagesRangeParams struct {
	Range MessageRange
	Query tl.Object
}

func (*InvokeWithMessagesRangeParams) CRC() uint32 {
	return 0x365275f2
}

func (c *Client) InvokeWithMessagesRange(r MessageRange, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithMessagesRangeParams{
		Range: r,
		Query: query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithMessagesRange: %w", err)
	}
	return data, nil
}

type InvokeWithTakeoutParams struct {
	TakeoutID int64
	Query     tl.Object
}

func (*InvokeWithTakeoutParams) CRC() uint32 {
	return 0xaca9fd2e
}

func (c *Client) InvokeWithTakeout(takeoutID int64, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithTakeoutParams{
		TakeoutID: takeoutID,
		Query:     query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithTakeout: %w", err)
	}

	return data, nil
}

// InvokeWithBusinessConnectionParams wraps a query for a Telegram Business bot connection.
type InvokeWithBusinessConnectionParams struct {
	ConnectionID string
	Query        tl.Object
}

func (*InvokeWithBusinessConnectionParams) CRC() uint32 {
	return 0xdd289f8e
}

// InvokeWithBusinessConnection sends query using the given business connection.
// Call it on a client connected to the DC specified by BotBusinessConnection.
// expectedTypes supplies a decoding hint for results such as primitive vectors.
func (c *Client) InvokeWithBusinessConnection(connectionID string, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithBusinessConnectionParams{
		ConnectionID: connectionID,
		Query:        query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithBusinessConnection: %w", err)
	}
	return data, nil
}

// InvokeWithApnsSecretParams wraps a query with an Apple push verification response.
type InvokeWithApnsSecretParams struct {
	Nonce  string
	Secret string
	Query  tl.Object
}

func (*InvokeWithApnsSecretParams) CRC() uint32 {
	return 0x0dae54f8
}

// InvokeWithApnsSecret sends query with the supplied Apple push verification response.
// expectedTypes supplies a decoding hint for results such as primitive vectors.
func (c *Client) InvokeWithApnsSecret(nonce, secret string, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithApnsSecretParams{
		Nonce:  nonce,
		Secret: secret,
		Query:  query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithApnsSecret: %w", err)
	}
	return data, nil
}

// InvokeWithReCaptchaParams wraps a query with a token for a server-issued reCAPTCHA challenge.
// invokeWithReCaptcha#adbb0f94 {X:Type} token:string query:!X = X;
type InvokeWithReCaptchaParams struct {
	Token string
	Query tl.Object
}

func (*InvokeWithReCaptchaParams) CRC() uint32 {
	return 0xadbb0f94
}

// InvokeWithReCaptcha invokes query with the supplied reCAPTCHA token.
// The result retains the query's decoded type, including native bools and slices.
func (c *Client) InvokeWithReCaptcha(token string, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithReCaptchaParams{
		Token: token,
		Query: query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithReCaptcha: %w", err)
	}
	return data, nil
}

// InvokeWithGooglePlayIntegrityParams wraps a query with its Play Integrity challenge response.
// invokeWithGooglePlayIntegrity#1df92984 {X:Type} nonce:string token:string query:!X = X;
type InvokeWithGooglePlayIntegrityParams struct {
	Nonce string
	Token string
	Query tl.Object
}

func (*InvokeWithGooglePlayIntegrityParams) CRC() uint32 {
	return 0x1df92984
}

// InvokeWithGooglePlayIntegrity invokes query with the exact server nonce and its token.
// The result retains the query's decoded type, including native bools and slices.
func (c *Client) InvokeWithGooglePlayIntegrity(nonce, token string, query tl.Object, expectedTypes ...reflect.Type) (any, error) {
	data, err := c.MakeRequest(context.Background(), &InvokeWithGooglePlayIntegrityParams{
		Nonce: nonce,
		Token: token,
		Query: query,
	}, expectedTypes...)
	if err != nil {
		return nil, fmt.Errorf("sending InvokeWithGooglePlayIntegrity: %w", err)
	}
	return data, nil
}

func init() {
	tl.RegisterObjects(
		&InvokeAfterMsgParams{},
		&InvokeAfterMsgsParams{},
		&InvokeWithBusinessConnectionParams{},
		&InvokeWithApnsSecretParams{},
		&InvokeWithReCaptchaParams{},
		&InvokeWithGooglePlayIntegrityParams{},
	)
}
