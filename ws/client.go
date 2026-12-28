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
	"time"

	"github.com/coder/websocket"
	"github.com/quantstratum/xynthex-go/types"
)

// DefaultReadQueueCapacity is the default maximum number of unread WebSocket
// messages buffered by Client's background reader before the connection is
// closed with ErrSlowConsumer.
const DefaultReadQueueCapacity = 4096

// DefaultHeartbeatInterval is the fallback heartbeat interval used to compute
// the 3x liveness timeout when WelcomeMsg.HeartbeatMs is zero.
const DefaultHeartbeatInterval = 5 * time.Second

// ErrSlowConsumer is returned by ReadMessage and subsequent send methods when
// the unread message queue fills up and the client closes the connection to
// keep memory bounded.
var ErrSlowConsumer = errors.New("ws: slow consumer: unread message queue full")

// ErrHeartbeatTimeout is returned by ReadMessage and subsequent send methods
// when no frame or Ping/Pong response arrives within three heartbeat intervals
// (3 * welcome.HeartbeatMs, defaulting to 15s).
var ErrHeartbeatTimeout = errors.New("ws: heartbeat timeout")

// HelloRejectedError is returned by Dial when the server refuses the initial
// hello handshake with an error frame.
type HelloRejectedError struct {
	Reason string
}

// Error implements the error interface.
func (e *HelloRejectedError) Error() string {
	return fmt.Sprintf("ws hello rejected: %s", e.Reason)
}

type readItem struct {
	msg ServerMessage
	err error
}

// DialOptions configures WebSocket dialing and authentication.
type DialOptions struct {
	URL               string
	Token             string
	HTTPClient        *http.Client
	HTTPHeader        http.Header
	ReadQueueCapacity int
}

// Client is a connected Xynthex WebSocket client.
//
// After Dial completes the Hello/Welcome handshake, Client runs a background
// reader goroutine that continuously reads from the connection so server Ping
// frames are answered with Pong automatically even while the caller is not
// calling ReadMessage. Incoming text frames are buffered in a bounded queue
// configured by DialOptions.ReadQueueCapacity (defaulting to
// DefaultReadQueueCapacity). If the queue fills up because the application
// reads more slowly than messages arrive, the reader clears the queue, closes
// the connection, and reports ErrSlowConsumer on the next ReadMessage and on
// every subsequent send. Peer disconnects also mark the client closed so
// subsequent sends fail immediately.
type Client struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
	welcome *WelcomeMsg

	readCtx    context.Context
	readCancel context.CancelFunc
	doneCh     chan struct{}
	readLimit  int

	heartbeatInterval time.Duration
	lastActivity      atomic.Int64

	queueMu     sync.Mutex
	queue       []readItem
	queueHead   int
	queueClosed bool
	queueSignal chan struct{}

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

	readLimit := opts.ReadQueueCapacity
	if readLimit <= 0 {
		readLimit = DefaultReadQueueCapacity
	}
	c := &Client{conn: conn, readLimit: readLimit}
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
		return nil, nil, &HelloRejectedError{Reason: m.Reason}
	default:
		_ = conn.Close(websocket.StatusProtocolError, "unexpected frame")
		return nil, nil, fmt.Errorf("ws expected welcome, got %q", msg.MessageType())
	}
}

func (c *Client) startReader() {
	if c.readLimit <= 0 {
		c.readLimit = DefaultReadQueueCapacity
	}
	interval := DefaultHeartbeatInterval
	if c.welcome != nil && c.welcome.HeartbeatMs > 0 {
		interval = time.Duration(c.welcome.HeartbeatMs) * time.Millisecond
	}
	c.heartbeatInterval = interval
	c.lastActivity.Store(time.Now().UnixNano())
	c.readCtx, c.readCancel = context.WithCancel(context.Background())
	c.queueSignal = make(chan struct{}, 1)
	c.doneCh = make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c.readLoop()
	}()
	go func() {
		defer wg.Done()
		c.livenessLoop()
	}()
	go func() {
		wg.Wait()
		close(c.doneCh)
	}()
}

func (c *Client) signalQueue() {
	select {
	case c.queueSignal <- struct{}{}:
	default:
	}
}

func (c *Client) livenessLoop() {
	interval := c.heartbeatInterval
	if interval <= 0 {
		interval = DefaultHeartbeatInterval
	}
	limit := 3 * interval

	for {
		last := time.Unix(0, c.lastActivity.Load())
		wait := interval - time.Since(last)
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-c.readCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if c.closed.Load() || c.readCtx.Err() != nil {
			return
		}
		elapsed := time.Since(time.Unix(0, c.lastActivity.Load()))
		if elapsed < interval {
			continue
		}
		remaining := limit - elapsed
		if remaining <= 0 {
			c.failHeartbeatTimeout()
			return
		}

		// Probe the peer with a WebSocket Ping for the remaining window up to
		// 3 * heartbeatInterval. A quiet-but-healthy peer answers with Pong
		// (processed by readLoop) while a silent network cut times out.
		pingCtx, pingCancel := context.WithTimeout(c.readCtx, remaining)
		err := c.conn.Ping(pingCtx)
		pingCancel()

		if err == nil {
			c.lastActivity.Store(time.Now().UnixNano())
			continue
		}
		if c.closed.Load() || c.readCtx.Err() != nil {
			return
		}
		if time.Since(time.Unix(0, c.lastActivity.Load())) < limit && errors.Is(err, context.DeadlineExceeded) {
			continue
		}
		c.failHeartbeatTimeout()
		return
	}
}

func (c *Client) failHeartbeatTimeout() {
	c.queueMu.Lock()
	c.markClosed(ErrHeartbeatTimeout)
	c.queueClosed = true
	c.signalQueue()
	c.queueMu.Unlock()
	if c.readCancel != nil {
		c.readCancel()
	}
	_ = c.conn.CloseNow()
}

func (c *Client) readLoop() {
	for {
		msgType, data, err := c.conn.Read(c.readCtx)
		if err != nil {
			readErr := fmt.Errorf("read ws frame: %w", err)
			c.queueMu.Lock()
			c.markClosed(readErr)
			c.queueClosed = true
			c.signalQueue()
			c.queueMu.Unlock()
			if c.readCancel != nil {
				c.readCancel()
			}
			return
		}
		c.lastActivity.Store(time.Now().UnixNano())
		var item readItem
		if msgType != websocket.MessageText {
			item.err = fmt.Errorf("unexpected ws message type %v", msgType)
		} else {
			item.msg, item.err = DecodeServerMessage(data)
		}
		c.queueMu.Lock()
		if len(c.queue)-c.queueHead >= c.readLimit {
			slowErr := fmt.Errorf("%w (limit %d)", ErrSlowConsumer, c.readLimit)
			c.markClosed(slowErr)
			clear(c.queue)
			c.queue = nil
			c.queueHead = 0
			c.queueClosed = true
			c.signalQueue()
			c.queueMu.Unlock()
			if c.readCancel != nil {
				c.readCancel()
			}
			_ = c.conn.Close(websocket.StatusPolicyViolation, "slow consumer")
			return
		}
		c.queue = append(c.queue, item)
		c.signalQueue()
		c.queueMu.Unlock()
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
		if c.closed.Load() {
			return fmt.Errorf("write ws frame: %w", c.closedError())
		}
		return fmt.Errorf("write ws frame: %w", err)
	}
	return nil
}

// ReadMessage reads the next WebSocket text frame and decodes it into a typed ServerMessage.
func (c *Client) ReadMessage(ctx context.Context) (ServerMessage, error) {
	if c.queueSignal == nil {
		return c.readMessageDirect(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read ws frame: %w", err)
	}
	for {
		c.queueMu.Lock()
		if c.queueHead < len(c.queue) {
			item := c.queue[c.queueHead]
			c.queue[c.queueHead] = readItem{}
			c.queueHead++
			if c.queueHead == len(c.queue) {
				c.queue = c.queue[:0]
				c.queueHead = 0
			} else if c.queueHead >= 64 && c.queueHead*2 >= len(c.queue) {
				n := copy(c.queue, c.queue[c.queueHead:])
				clear(c.queue[n:])
				c.queue = c.queue[:n]
				c.queueHead = 0
			}
			if c.queueHead < len(c.queue) {
				c.signalQueue()
			}
			c.queueMu.Unlock()
			if item.err != nil {
				return nil, item.err
			}
			return item.msg, nil
		}
		if c.queueClosed {
			c.queueMu.Unlock()
			return nil, c.closedError()
		}
		c.queueMu.Unlock()

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("read ws frame: %w", ctx.Err())
		case <-c.queueSignal:
		case <-c.doneCh:
		}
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

// SubscribeOptions configures optional fields on a WebSocket subscribe frame.
type SubscribeOptions struct {
	// Greeks requests Black-76 option Greeks on mark frames (for "instruments"
	// and "all" scopes) or on accountSnapshot and collateral frames (for the
	// "account" scope). When false, "greeks" is omitted from the wire frame.
	Greeks bool
	// Orders requests each price level's FIFO order queue on bookSnapshot and
	// bookDelta frames (for "instruments" and "all" scopes). When false,
	// "orders" is omitted from the wire frame.
	Orders bool
}

// Subscribe subscribes to a market-data or account scope.
// Scope must be one of "instruments", "all", "reference", "definitions", or "account".
func (c *Client) Subscribe(ctx context.Context, id uint32, scope string, instruments []uint32) error {
	return c.SubscribeWithOptions(ctx, id, scope, instruments, nil)
}

// SubscribeWithGreeks subscribes to a market-data or account scope with optional
// Black-76 option Greeks. When greeks is false, "greeks" is omitted from the wire frame.
func (c *Client) SubscribeWithGreeks(ctx context.Context, id uint32, scope string, instruments []uint32, greeks bool) error {
	return c.SubscribeWithOptions(ctx, id, scope, instruments, &SubscribeOptions{Greeks: greeks})
}

// SubscribeWithOrders subscribes to a market-data scope with optional per-level
// FIFO order queues. When orders is false, "orders" is omitted from the wire frame.
func (c *Client) SubscribeWithOrders(ctx context.Context, id uint32, scope string, instruments []uint32, orders bool) error {
	return c.SubscribeWithOptions(ctx, id, scope, instruments, &SubscribeOptions{Orders: orders})
}

// SubscribeWithOptions subscribes to a market-data or account scope with optional
// subscription settings.
func (c *Client) SubscribeWithOptions(ctx context.Context, id uint32, scope string, instruments []uint32, opts *SubscribeOptions) error {
	req := SubscribeReq{
		Type:  "subscribe",
		ID:    id,
		Scope: scope,
	}
	if scope == "instruments" {
		req.Instruments = instruments
	}
	if opts != nil {
		if opts.Greeks {
			req.Greeks = true
		}
		if opts.Orders {
			req.Orders = true
		}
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

// SetPositionMode requests a change of the account's position mode ("oneWay" or "hedge").
func (c *Client) SetPositionMode(ctx context.Context, reqID uint64, mode types.PositionMode) error {
	return c.SendFrame(ctx, SetPositionModeReq{
		Type:  "setPositionMode",
		ReqID: types.U64(reqID),
		Mode:  mode,
	})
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
