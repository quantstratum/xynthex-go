// SPDX-License-Identifier: MIT

package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
	"github.com/quantstratum/xynthex-go/types"
)

const readQueueCapacity = 1024

type readItem struct {
	msg ServerMessage
	err error
}

// DialOptions configures WebSocket dialing and authentication.
type DialOptions struct {
	URL        string
	Token      string
	HTTPClient *http.Client
	HTTPHeader http.Header
}

// Client is a connected Xynthex WebSocket client.
//
// After Dial completes the Hello/Welcome handshake, Client runs a background
// reader goroutine that continuously reads from the connection so server Ping
// frames are answered with Pong automatically even while the caller is not
// calling ReadMessage. Incoming text frames are queued for ReadMessage, and
// peer disconnects mark the client closed so subsequent sends fail immediately.
type Client struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
	welcome *WelcomeMsg

	readCtx    context.Context
	readCancel context.CancelFunc
	readCh     chan readItem
	doneCh     chan struct{}

	closed    atomic.Bool
	closeMu   sync.Mutex
	closeErr  error
	closeOnce sync.Once
}

// Dial connects to the Xynthex WebSocket gateway, performs the Hello/Welcome
// handshake, and returns the authenticated Client.
func Dial(ctx context.Context, opts DialOptions) (*Client, *WelcomeMsg, error) {
	url := opts.URL
	if url == "" {
		url = types.DefaultWSURL
	}
	var dialOpts *websocket.DialOptions
	if opts.HTTPClient != nil || opts.HTTPHeader != nil {
		dialOpts = &websocket.DialOptions{
			HTTPClient: opts.HTTPClient,
			HTTPHeader: opts.HTTPHeader,
		}
	}
	conn, _, err := websocket.Dial(ctx, url, dialOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("ws dial %s: %w", url, err)
	}
	// Allow large snapshot frames up to 4 MiB on read.
	conn.SetReadLimit(4 * 1024 * 1024)

	c := &Client{conn: conn}
	if err := c.Hello(ctx, opts.Token); err != nil {
		_ = conn.Close(websocket.StatusInternalError, "hello failed")
		return nil, nil, err
	}

	msg, err := c.readMessageDirect(ctx)
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "welcome failed")
		return nil, nil, fmt.Errorf("ws await welcome: %w", err)
	}
	switch m := msg.(type) {
	case *WelcomeMsg:
		c.welcome = m
		c.startReader()
		return c, m, nil
	case *ErrorMsg:
		_ = conn.Close(websocket.StatusNormalClosure, "rejected")
		return nil, nil, fmt.Errorf("ws hello rejected: %s", m.Reason)
	default:
		_ = conn.Close(websocket.StatusProtocolError, "unexpected frame")
		return nil, nil, fmt.Errorf("ws expected welcome, got %q", msg.MessageType())
	}
}

func (c *Client) startReader() {
	c.readCtx, c.readCancel = context.WithCancel(context.Background())
	c.readCh = make(chan readItem, readQueueCapacity)
	c.doneCh = make(chan struct{})
	go c.readLoop()
}

func (c *Client) readLoop() {
	defer close(c.doneCh)
	defer close(c.readCh)
	for {
		msgType, data, err := c.conn.Read(c.readCtx)
		if err != nil {
			readErr := fmt.Errorf("read ws frame: %w", err)
			c.markClosed(readErr)
			select {
			case c.readCh <- readItem{err: readErr}:
			case <-c.readCtx.Done():
			}
			return
		}
		var item readItem
		if msgType != websocket.MessageText {
			item.err = fmt.Errorf("unexpected ws message type %v", msgType)
		} else {
			item.msg, item.err = DecodeServerMessage(data)
		}
		select {
		case c.readCh <- item:
		case <-c.readCtx.Done():
			return
		}
	}
}

func (c *Client) markClosed(err error) {
	c.closeMu.Lock()
	if c.closeErr == nil {
		c.closeErr = err
	}
	c.closeMu.Unlock()
	c.closed.Store(true)
}

func (c *Client) closedError() error {
	c.closeMu.Lock()
	err := c.closeErr
	c.closeMu.Unlock()
	if err == nil {
		return errors.New("ws connection closed")
	}
	return err
}

func (c *Client) readMessageDirect(ctx context.Context) (ServerMessage, error) {
	msgType, data, err := c.conn.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read ws frame: %w", err)
	}
	if msgType != websocket.MessageText {
		return nil, fmt.Errorf("unexpected ws message type %v", msgType)
	}
	return DecodeServerMessage(data)
}

// Welcome returns the WelcomeMsg received during Dial.
func (c *Client) Welcome() *WelcomeMsg {
	return c.welcome
}

// SendFrame marshals v to JSON and writes it as a single UTF-8 text frame.
func (c *Client) SendFrame(ctx context.Context, v any) error {
	if c.closed.Load() {
		return fmt.Errorf("write ws frame: %w", c.closedError())
	}
	payload, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal ws frame: %w", err)
	}
	if len(payload) > MaxClientFrameBytes {
		return fmt.Errorf("ws frame size %d exceeds limit %d", len(payload), MaxClientFrameBytes)
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return fmt.Errorf("write ws frame: %w", c.closedError())
	}
	if err := c.conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return fmt.Errorf("write ws frame: %w", err)
	}
	return nil
}

// ReadMessage reads the next WebSocket text frame and decodes it into a typed ServerMessage.
func (c *Client) ReadMessage(ctx context.Context) (ServerMessage, error) {
	if c.readCh == nil {
		return c.readMessageDirect(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read ws frame: %w", err)
	}
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("read ws frame: %w", ctx.Err())
	case item, ok := <-c.readCh:
		if !ok {
			return nil, c.closedError()
		}
		if item.err != nil {
			return nil, item.err
		}
		return item.msg, nil
	}
}

// Hello sends the handshake frame.
func (c *Client) Hello(ctx context.Context, token string) error {
	return c.SendFrame(ctx, HelloReq{
		Type:     "hello",
		Protocol: ProtocolVersion,
		Token:    token,
	})
}

// Subscribe subscribes to a market-data or account scope.
// Scope must be one of "instruments", "all", "reference", "definitions", or "account".
func (c *Client) Subscribe(ctx context.Context, id uint32, scope string, instruments []uint32) error {
	req := SubscribeReq{
		Type:  "subscribe",
		ID:    id,
		Scope: scope,
	}
	if scope == "instruments" {
		req.Instruments = instruments
	}
	return c.SendFrame(ctx, req)
}

// Unsubscribe cancels a market-data subscription.
func (c *Client) Unsubscribe(ctx context.Context, id uint32, scope string, instruments []uint32) error {
	req := UnsubscribeReq{
		Type:  "unsubscribe",
		ID:    id,
		Scope: scope,
	}
	if scope == "instruments" {
		req.Instruments = instruments
	}
	return c.SendFrame(ctx, req)
}

// OpenSession opens an order-entry session with the given Cancel-on-Disconnect mode.
func (c *Client) OpenSession(ctx context.Context, id uint32, cod types.CodMode) error {
	return c.OpenSessionWithTakeover(ctx, id, cod, false)
}

// OpenSessionWithTakeover opens an order-entry session with the given
// Cancel-on-Disconnect mode and optional session takeover flag.
func (c *Client) OpenSessionWithTakeover(ctx context.Context, id uint32, cod types.CodMode, takeover bool) error {
	return c.SendFrame(ctx, OpenSessionReq{
		Type:     "openSession",
		ID:       id,
		Cod:      cod.WSString(),
		Takeover: takeover,
	})
}

// CloseSession closes the active order-entry session.
func (c *Client) CloseSession(ctx context.Context) error {
	return c.SendFrame(ctx, CloseSessionReq{Type: "closeSession"})
}

// NewOrder submits a new order.
func (c *Client) NewOrder(ctx context.Context, req NewOrderReq) error {
	req.Type = "newOrder"
	return c.SendFrame(ctx, req)
}

// CancelOrder cancels an existing order.
func (c *Client) CancelOrder(ctx context.Context, req CancelOrderReq) error {
	req.Type = "cancelOrder"
	return c.SendFrame(ctx, req)
}

// ReplaceOrder replaces an existing order's price and quantity.
func (c *Client) ReplaceOrder(ctx context.Context, req ReplaceOrderReq) error {
	req.Type = "replaceOrder"
	return c.SendFrame(ctx, req)
}

// ReportReplayRequest requests execution report replay starting from account sequence `from`.
func (c *Client) ReportReplayRequest(ctx context.Context, reqID, from uint64) error {
	return c.SendFrame(ctx, ReportReplayReq{
		Type:  "reportReplayRequest",
		ReqID: types.U64(reqID),
		From:  types.U64(from),
	})
}

// PlaceTrigger submits a conditional trigger order.
func (c *Client) PlaceTrigger(ctx context.Context, req PlaceTriggerReq) error {
	req.Type = "placeTrigger"
	return c.SendFrame(ctx, req)
}

// CancelTrigger cancels an open trigger order by clOrdId.
func (c *Client) CancelTrigger(ctx context.Context, reqID, clOrdID uint64) error {
	return c.SendFrame(ctx, CancelTriggerReq{
		Type:    "cancelTrigger",
		ReqID:   types.U64(reqID),
		ClOrdID: types.U64(clOrdID),
	})
}

// MassCancel cancels open orders (and optionally triggers) matching the filter.
func (c *Client) MassCancel(ctx context.Context, req MassCancelReq) error {
	req.Type = "massCancel"
	return c.SendFrame(ctx, req)
}

// Close cleanly closes the WebSocket connection and stops the background reader.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	var closeErr error
	c.closeOnce.Do(func() {
		c.markClosed(errors.New("ws client closed"))
		err := c.conn.Close(websocket.StatusNormalClosure, "client closing")
		if err != nil && !errors.Is(err, context.Canceled) {
			closeErr = err
		}
		if c.readCancel != nil {
			c.readCancel()
		}
		if c.doneCh != nil {
			<-c.doneCh
		}
	})
	return closeErr
}
