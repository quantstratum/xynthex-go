// SPDX-License-Identifier: MIT

package fix

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quantstratum/xynthex-go/types"
)

// ErrConnectionClosed is returned when sending on a FIX client whose
// connection or session has already closed.
var ErrConnectionClosed = errors.New("fix connection closed")

// ErrHeartbeatTimeout is returned by ReadMessage and subsequent send methods
// when no FIX message arrives within three negotiated HeartBtInt intervals.
var ErrHeartbeatTimeout = errors.New("fix: heartbeat timeout")

// DialOptions configures a FIX 4.4 TLS connection.
type DialOptions struct {
	Endpoint     string
	AccountID    uint32
	SenderCompID string // defaults to "ACC<AccountID>"
	TargetCompID string // defaults to "XYNTHEX"
	TLSConfig    *tls.Config
	// Timeout bounds TCP dial, TLS handshake (in Dial), and the subsequent
	// FIX Logon round-trip (in Client.Logon) when positive. If ctx already
	// carries a shorter deadline, the shorter deadline takes precedence.
	// Post-logon reads use the negotiated heartbeat liveness timeout instead.
	Timeout time.Duration
}

// Client is a FIX 4.4 session client over TLS TCP.
type Client struct {
	conn         net.Conn
	reader       *bufio.Reader
	senderCompID string
	targetCompID string
	accountID    uint32
	logonTimeout time.Duration

	writeMu sync.Mutex
	readMu  sync.Mutex
	nextSeq uint64
	lastRx  time.Time // guarded by readMu

	livenessTimeout  atomic.Int64 // nanoseconds; <= 0 disables liveness timeout
	livenessOverride atomic.Bool

	closed   atomic.Bool
	closeMu  sync.Mutex
	closeErr error
}

// Dial opens a TLS TCP connection to the Xynthex FIX 4.4 gateway.
func Dial(ctx context.Context, opts DialOptions) (*Client, error) {
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = types.DefaultFIXEndpoint
	}
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid fix endpoint %q: %w", endpoint, err)
	}
	tlsCfg := opts.TLSConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		}
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: opts.Timeout},
		Config:    tlsCfg,
	}
	conn, err := dialer.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return nil, fmt.Errorf("fix dial %s: %w", endpoint, err)
	}
	return NewClientFromConn(conn, opts), nil
}

// NewClientFromConn wraps an existing net.Conn (useful for custom transports and tests).
func NewClientFromConn(conn net.Conn, opts DialOptions) *Client {
	sender := opts.SenderCompID
	if sender == "" {
		sender = "ACC" + strconv.FormatUint(uint64(opts.AccountID), 10)
	}
	target := opts.TargetCompID
	if target == "" {
		target = types.DefaultFIXTargetCompID
	}
	c := &Client{
		conn:         conn,
		senderCompID: sender,
		targetCompID: target,
		accountID:    opts.AccountID,
		logonTimeout: opts.Timeout,
		nextSeq:      1,
		lastRx:       time.Now(),
	}
	c.reader = bufio.NewReaderSize(rxReader{
		conn: conn,
		onRx: func() {
			c.lastRx = time.Now()
		},
	}, 16*1024)
	return c
}

const livenessProbeTimeout = 10 * time.Millisecond

type rxReader struct {
	conn net.Conn
	onRx func()
}

func (r rxReader) Read(p []byte) (int, error) {
	n, err := r.conn.Read(p)
	if n > 0 && r.onRx != nil {
		r.onRx()
	}
	return n, err
}

func (c *Client) applyWriteDeadline(ctx context.Context) error {
	if dl, ok := ctx.Deadline(); ok {
		return c.conn.SetWriteDeadline(dl)
	}
	return c.conn.SetWriteDeadline(time.Time{})
}

// SetLivenessTimeout overrides the silent-cut read liveness limit (normally
// set automatically to 3 * negotiated HeartBtInt on Logon). Passing a duration
// <= 0 disables liveness timeout detection.
func (c *Client) SetLivenessTimeout(d time.Duration) {
	c.livenessOverride.Store(true)
	c.livenessTimeout.Store(int64(d))
}

func (c *Client) prepareLivenessRead(ctx context.Context, limit time.Duration) (usedLiveness bool, heartbeatTimeout bool, err error) {
	if limit > 0 {
		if c.reader.Buffered() > 0 {
			// Data is already waiting in the buffer; renew lastRx before judging silence.
			c.lastRx = time.Now()
		} else if time.Since(c.lastRx) >= limit {
			// Nothing buffered in user space; probe the socket for already-arrived bytes
			// before declaring a heartbeat timeout.
			probeDL := time.Now().Add(livenessProbeTimeout)
			usedProbe := true
			if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(probeDL) {
				probeDL = ctxDL
				usedProbe = false
			}
			if err := c.conn.SetReadDeadline(probeDL); err != nil {
				return false, false, err
			}
			if _, err := c.reader.Peek(1); err != nil {
				if isTimeoutError(err) && usedProbe && ctx.Err() == nil {
					return false, true, nil
				}
				return false, false, err
			}
			c.lastRx = time.Now()
		}
	}

	var deadline time.Time
	hasDeadline := false
	if dl, ok := ctx.Deadline(); ok {
		deadline = dl
		hasDeadline = true
	}
	if limit > 0 {
		remaining := limit - time.Since(c.lastRx)
		if remaining <= 0 {
			remaining = time.Nanosecond
		}
		liveDL := time.Now().Add(remaining)
		if !hasDeadline || !deadline.Before(liveDL) {
			deadline = liveDL
			hasDeadline = true
			usedLiveness = true
		}
	}
	if hasDeadline {
		return usedLiveness, false, c.conn.SetReadDeadline(deadline)
	}
	return false, false, c.conn.SetReadDeadline(time.Time{})
}

func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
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
		return ErrConnectionClosed
	}
	return fmt.Errorf("%w: %w", ErrConnectionClosed, err)
}

// Send encodes and writes a FIX 4.4 message with an atomically incremented MsgSeqNum.
func (c *Client) Send(ctx context.Context, msgType string, body []Field) (uint64, error) {
	if c.closed.Load() {
		return 0, fmt.Errorf("write fix %s: %w", msgType, c.closedError())
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return 0, fmt.Errorf("write fix %s: %w", msgType, c.closedError())
	}

	seq := c.nextSeq
	frame, err := Encode(msgType, seq, c.senderCompID, c.targetCompID, time.Now().UTC(), body)
	if err != nil {
		return 0, err
	}
	if err := c.applyWriteDeadline(ctx); err != nil {
		if !isTimeoutError(err) {
			c.markClosed(err)
		}
		return 0, err
	}
	if _, err := c.conn.Write(frame); err != nil {
		writeErr := fmt.Errorf("write fix %s: %w", msgType, err)
		if !isTimeoutError(err) {
			c.markClosed(writeErr)
		}
		return 0, writeErr
	}
	c.nextSeq++
	return seq, nil
}

// ReadMessage reads and decodes the next FIX 4.4 message from the connection.
func (c *Client) ReadMessage(ctx context.Context) (Message, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if c.closed.Load() {
		return nil, fmt.Errorf("read fix frame: %w", c.closedError())
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read fix frame: %w", err)
	}

	limit := time.Duration(c.livenessTimeout.Load())
	usedLiveness, hbTimeout, err := c.prepareLivenessRead(ctx, limit)
	if hbTimeout {
		c.markClosed(ErrHeartbeatTimeout)
		_ = c.conn.Close()
		return nil, ErrHeartbeatTimeout
	}
	if err != nil {
		readErr := fmt.Errorf("read fix frame: %w", err)
		if !isTimeoutError(err) {
			c.markClosed(readErr)
		}
		return nil, readErr
	}
	frame, err := ReadFrame(c.reader)
	if err != nil {
		if isTimeoutError(err) && usedLiveness && ctx.Err() == nil && time.Since(c.lastRx) >= limit {
			c.markClosed(ErrHeartbeatTimeout)
			_ = c.conn.Close()
			return nil, ErrHeartbeatTimeout
		}
		readErr := fmt.Errorf("read fix frame: %w", err)
		if !isTimeoutError(err) {
			c.markClosed(readErr)
		}
		return nil, readErr
	}
	c.lastRx = time.Now()
	raw, err := Decode(frame)
	if err != nil {
		return nil, err
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		return nil, err
	}
	if logout, ok := msg.(*LogoutMessage); ok {
		if logout.Text != "" {
			c.markClosed(fmt.Errorf("server sent fix logout: %s", logout.Text))
		} else {
			c.markClosed(errors.New("server sent fix logout"))
		}
	}
	return msg, nil
}

// Logon sends Logon (35=A) and waits for the server Logon reply.
func (c *Client) Logon(ctx context.Context, req LogonRequest) (*LogonMessage, error) {
	if c.logonTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.logonTimeout)
		defer cancel()
	}
	hb := req.HeartBtInt
	if hb == 0 {
		hb = 30
	}
	acct := req.AccountID
	if acct == 0 {
		acct = c.accountID
	}
	fields := []Field{
		{Tag: TagEncryptMethod, Value: "0"},
		{Tag: TagHeartBtInt, Value: formatUint32(hb)},
		{Tag: TagResetSeqNumFlag, Value: "Y"},
		{Tag: TagUsername, Value: formatUint32(acct)},
		{Tag: TagPassword, Value: req.Token},
	}
	if req.CancelOnDisconnect != nil {
		v := "N"
		if *req.CancelOnDisconnect {
			v = "Y"
		}
		fields = append(fields, Field{Tag: TagCancelOnDisconnect, Value: v})
	}
	if _, err := c.Send(ctx, MsgLogon, fields); err != nil {
		if isTimeoutError(err) || errors.Is(err, context.DeadlineExceeded) {
			c.markClosed(err)
			_ = c.conn.Close()
		}
		return nil, err
	}
	msg, err := c.ReadMessage(ctx)
	if err != nil {
		logonErr := fmt.Errorf("await fix logon: %w", err)
		if isTimeoutError(err) || errors.Is(err, context.DeadlineExceeded) {
			c.markClosed(logonErr)
			_ = c.conn.Close()
		}
		return nil, logonErr
	}
	switch m := msg.(type) {
	case *LogonMessage:
		if !c.livenessOverride.Load() {
			negotiated := m.HeartBtInt
			if negotiated == 0 {
				negotiated = hb
			}
			c.livenessTimeout.Store(int64(3 * time.Duration(negotiated) * time.Second))
		}
		return m, nil
	case *LogoutMessage:
		return nil, fmt.Errorf("fix logon rejected: %s", m.Text)
	default:
		return nil, fmt.Errorf("fix expected logon (A), got %s", msg.FIXMsgType())
	}
}

// Logout sends Logout (35=5).
func (c *Client) Logout(ctx context.Context, text string) error {
	var fields []Field
	if text != "" {
		fields = append(fields, Field{Tag: TagText, Value: text})
	}
	_, err := c.Send(ctx, MsgLogout, fields)
	return err
}

// Heartbeat sends Heartbeat (35=0), optionally echoing TestReqID (112).
func (c *Client) Heartbeat(ctx context.Context, testReqID string) error {
	var fields []Field
	if testReqID != "" {
		fields = append(fields, Field{Tag: TagTestReqID, Value: testReqID})
	}
	_, err := c.Send(ctx, MsgHeartbeat, fields)
	return err
}

// TestRequest sends TestRequest (35=1).
func (c *Client) TestRequest(ctx context.Context, testReqID string) error {
	_, err := c.Send(ctx, MsgTestRequest, []Field{{Tag: TagTestReqID, Value: testReqID}})
	return err
}

// NewOrderSingle sends NewOrderSingle (35=D).
func (c *Client) NewOrderSingle(ctx context.Context, req NewOrderSingleRequest) (uint64, error) {
	ts := req.TransactTime
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	fields := []Field{
		{Tag: TagClOrdID, Value: formatUint64(req.ClOrdID)},
	}
	if req.Account != "" {
		fields = append(fields, Field{Tag: TagAccount, Value: req.Account})
	}
	if req.Symbol != "" {
		fields = append(fields, Field{Tag: TagSymbol, Value: req.Symbol})
	}
	if req.SecurityID != nil {
		fields = append(fields,
			Field{Tag: TagSecurityID, Value: formatUint32(*req.SecurityID)},
			Field{Tag: TagSecurityIDSource, Value: "8"},
		)
	}
	fields = append(fields,
		Field{Tag: TagSide, Value: req.Side.FIXString()},
	)
	if req.PositionSide != "" {
		effect := req.PositionSide.FIXPositionEffect(req.Side)
		if effect == "" {
			return 0, fmt.Errorf("invalid position side %q", req.PositionSide)
		}
		fields = append(fields, Field{Tag: TagPositionEffect, Value: effect})
	}
	fields = append(fields,
		Field{Tag: TagTransactTime, Value: FormatUTCTimestamp(ts)},
		Field{Tag: TagOrderQty, Value: formatUint64(req.OrderQty)},
		Field{Tag: TagOrdType, Value: req.OrdType},
	)
	if req.Price != "" {
		fields = append(fields, Field{Tag: TagPrice, Value: req.Price})
	}
	if req.StopPx != "" {
		fields = append(fields, Field{Tag: TagStopPx, Value: req.StopPx})
	}
	if req.TimeInForce != "" {
		fields = append(fields, Field{Tag: TagTimeInForce, Value: req.TimeInForce})
	}
	if req.ExecInst != "" {
		fields = append(fields, Field{Tag: TagExecInst, Value: req.ExecInst})
	}
	if req.MaxFloor > 0 {
		fields = append(fields, Field{Tag: TagMaxFloor, Value: formatUint64(req.MaxFloor)})
	}
	if req.TriggerSource != nil {
		fields = append(fields, Field{Tag: TagTriggerSource, Value: req.TriggerSource.FIXString()})
	}
	if req.OcoGroup != nil && *req.OcoGroup > 0 {
		fields = append(fields, Field{Tag: TagOcoGroup, Value: formatUint64(*req.OcoGroup)})
	}
	return c.Send(ctx, MsgNewOrderSingle, fields)
}

// CancelOrder sends OrderCancelRequest (35=F).
func (c *Client) CancelOrder(ctx context.Context, req OrderCancelRequest) (uint64, error) {
	ts := req.TransactTime
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	fields := []Field{
		{Tag: TagClOrdID, Value: formatUint64(req.ClOrdID)},
		{Tag: TagOrigClOrdID, Value: formatUint64(req.OrigClOrdID)},
	}
	if req.OrderID != "" {
		fields = append(fields, Field{Tag: TagOrderID, Value: req.OrderID})
	}
	if req.Account != "" {
		fields = append(fields, Field{Tag: TagAccount, Value: req.Account})
	}
	if req.Symbol != "" {
		fields = append(fields, Field{Tag: TagSymbol, Value: req.Symbol})
	}
	if req.SecurityID != nil {
		fields = append(fields,
			Field{Tag: TagSecurityID, Value: formatUint32(*req.SecurityID)},
			Field{Tag: TagSecurityIDSource, Value: "8"},
		)
	}
	fields = append(fields,
		Field{Tag: TagSide, Value: req.Side.FIXString()},
		Field{Tag: TagTransactTime, Value: FormatUTCTimestamp(ts)},
	)
	if req.OrderQty != nil {
		fields = append(fields, Field{Tag: TagOrderQty, Value: formatUint64(*req.OrderQty)})
	}
	return c.Send(ctx, MsgOrderCancelRequest, fields)
}

// ReplaceOrder sends OrderCancelReplaceRequest (35=G).
func (c *Client) ReplaceOrder(ctx context.Context, req OrderCancelReplaceRequest) (uint64, error) {
	ts := req.TransactTime
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	fields := []Field{
		{Tag: TagClOrdID, Value: formatUint64(req.ClOrdID)},
		{Tag: TagOrigClOrdID, Value: formatUint64(req.OrigClOrdID)},
	}
	if req.OrderID != "" {
		fields = append(fields, Field{Tag: TagOrderID, Value: req.OrderID})
	}
	if req.Account != "" {
		fields = append(fields, Field{Tag: TagAccount, Value: req.Account})
	}
	if req.Symbol != "" {
		fields = append(fields, Field{Tag: TagSymbol, Value: req.Symbol})
	}
	if req.SecurityID != nil {
		fields = append(fields,
			Field{Tag: TagSecurityID, Value: formatUint32(*req.SecurityID)},
			Field{Tag: TagSecurityIDSource, Value: "8"},
		)
	}
	fields = append(fields,
		Field{Tag: TagSide, Value: req.Side.FIXString()},
		Field{Tag: TagTransactTime, Value: FormatUTCTimestamp(ts)},
		Field{Tag: TagOrderQty, Value: formatUint64(req.OrderQty)},
		Field{Tag: TagOrdType, Value: "2"},
		Field{Tag: TagPrice, Value: req.Price},
	)
	if req.TimeInForce != "" {
		fields = append(fields, Field{Tag: TagTimeInForce, Value: req.TimeInForce})
	}
	if req.MaxFloor > 0 {
		fields = append(fields, Field{Tag: TagMaxFloor, Value: formatUint64(req.MaxFloor)})
	}
	return c.Send(ctx, MsgOrderCancelReplaceRequest, fields)
}

// MassCancelRequest sends OrderMassCancelRequest (35=q).
func (c *Client) MassCancelRequest(ctx context.Context, req OrderMassCancelRequest) (uint64, error) {
	ts := req.TransactTime
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	reqType := req.MassCancelRequestType
	if reqType == "" {
		if req.Symbol != "" || req.SecurityID != nil {
			reqType = "1"
		} else {
			reqType = "7"
		}
	}
	fields := []Field{
		{Tag: TagClOrdID, Value: formatUint64(req.ClOrdID)},
		{Tag: TagMassCancelRequestType, Value: reqType},
	}
	if req.Symbol != "" {
		fields = append(fields, Field{Tag: TagSymbol, Value: req.Symbol})
	}
	if req.SecurityID != nil {
		fields = append(fields,
			Field{Tag: TagSecurityID, Value: formatUint32(*req.SecurityID)},
			Field{Tag: TagSecurityIDSource, Value: "8"},
		)
	}
	if req.Side != nil {
		fields = append(fields, Field{Tag: TagSide, Value: req.Side.FIXString()})
	}
	fields = append(fields, Field{Tag: TagTransactTime, Value: FormatUTCTimestamp(ts)})
	return c.Send(ctx, MsgOrderMassCancelRequest, fields)
}

// SecurityListRequest sends SecurityListRequest (35=x) with SecurityListRequestType=4.
func (c *Client) SecurityListRequest(ctx context.Context, req SecurityListRequest) (uint64, error) {
	fields := []Field{
		{Tag: TagSecurityReqID, Value: req.SecurityReqID},
		{Tag: TagSecurityListRequestType, Value: "4"},
	}
	if req.SubscriptionRequestType != "" {
		fields = append(fields, Field{Tag: TagSubscriptionRequestType, Value: req.SubscriptionRequestType})
	}
	return c.Send(ctx, MsgSecurityListRequest, fields)
}

// AccountReportRequest sends Xynthex custom AccountReportRequest (35=U1).
func (c *Client) AccountReportRequest(ctx context.Context, req AccountReportRequest) (uint64, error) {
	fields := []Field{
		{Tag: TagAccountReportReqID, Value: req.AccountReportReqID},
		{Tag: TagFromAccountSeq, Value: formatUint64(req.FromAccountSeq)},
	}
	return c.Send(ctx, MsgAccountReportRequest, fields)
}

// Close closes the underlying connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.markClosed(errors.New("fix client closed"))
	return c.conn.Close()
}
