// SPDX-License-Identifier: MIT

package sbe

import (
	"bufio"
	"context"
	"crypto/rand"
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

// ErrConnectionClosed is returned when sending on an SBE client whose
// connection or session has already closed.
var ErrConnectionClosed = errors.New("sbe connection closed")

// ErrHeartbeatTimeout is returned by ReadMessage/ReadFrame and subsequent send
// methods when nothing arrives within three heartbeat or keepalive intervals.
var ErrHeartbeatTimeout = errors.New("sbe: heartbeat timeout")

const (
	defaultSBEHeartbeatMs = 5000
	livenessProbeTimeout  = 10 * time.Millisecond
)

// MdDialOptions configures an SBE Market Data TLS connection (:9880).
type MdDialOptions struct {
	Endpoint  string
	Token     string
	TLSConfig *tls.Config
	// Timeout bounds TCP dial, TLS handshake, and the MdLogon handshake when
	// positive. If ctx already carries a shorter deadline, the shorter deadline
	// takes precedence. Post-logon reads use the negotiated heartbeat liveness
	// timeout instead.
	Timeout time.Duration
}

// MdClient is a connected SBE Market Data client.
type MdClient struct {
	conn        net.Conn
	reader      *bufio.Reader
	writeMu     sync.Mutex
	readMu      sync.Mutex
	frameReader mdFrameReader
	ack         *MdLogonAck
	lastRx      time.Time // guarded by readMu

	livenessTimeout atomic.Int64 // nanoseconds; <= 0 disables liveness timeout

	closed   atomic.Bool
	closeMu  sync.Mutex
	closeErr error
}

// DialMD connects over TLS to the Xynthex SBE Market Data gateway and performs MdLogon.
func DialMD(ctx context.Context, opts MdDialOptions) (*MdClient, *MdLogonAck, error) {
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = types.DefaultSBEMDEndp
	}
	conn, err := dialTLS(ctx, endpoint, opts.TLSConfig, opts.Timeout)
	if err != nil {
		return nil, nil, fmt.Errorf("sbe-md dial %s: %w", endpoint, err)
	}
	c, ack, err := NewMdClientFromConn(ctx, conn, opts.Token)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return c, ack, nil
}

// NewMdClientFromConn performs MdLogon over an existing net.Conn.
func NewMdClientFromConn(ctx context.Context, conn net.Conn, token string) (*MdClient, *MdLogonAck, error) {
	c := &MdClient{
		conn:   conn,
		lastRx: time.Now(),
	}
	c.reader = bufio.NewReaderSize(rxReader{
		conn: conn,
		onRx: func() {
			c.lastRx = time.Now()
		},
	}, 16*1024)
	logon := &MdLogon{Token: token}
	payload, err := logon.Encode()
	if err != nil {
		return nil, nil, err
	}
	if err := c.writePayload(ctx, payload); err != nil {
		return nil, nil, err
	}
	msg, err := c.ReadMessage(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("sbe-md await logon ack: %w", err)
	}
	switch m := msg.(type) {
	case *MdLogonAck:
		c.ack = m
		hbMs := m.HeartbeatMs
		if hbMs == 0 {
			hbMs = defaultSBEHeartbeatMs
		}
		c.livenessTimeout.Store(int64(3 * time.Duration(hbMs) * time.Millisecond))
		return c, m, nil
	case *MdLogonReject:
		return nil, nil, fmt.Errorf("sbe-md logon rejected: %s (%d)", m.Reason.String(), uint16(m.Reason))
	default:
		return nil, nil, fmt.Errorf("sbe-md expected MdLogonAck, got template %d", msg.MDTemplateID())
	}
}

// LogonAck returns the MdLogonAck received at connection time.
func (c *MdClient) LogonAck() *MdLogonAck {
	return c.ack
}

// SetLivenessTimeout overrides the silent-cut read liveness limit (normally
// set to 3 * MdLogonAck.HeartbeatMs, defaulting to 15s). Passing a duration
// <= 0 disables liveness timeout detection.
func (c *MdClient) SetLivenessTimeout(d time.Duration) {
	c.livenessTimeout.Store(int64(d))
}

func (c *MdClient) markClosed(err error) {
	c.closeMu.Lock()
	if c.closeErr == nil {
		c.closeErr = err
	}
	c.closeMu.Unlock()
	c.closed.Store(true)
}

func (c *MdClient) closedError() error {
	c.closeMu.Lock()
	err := c.closeErr
	c.closeMu.Unlock()
	if err == nil {
		return ErrConnectionClosed
	}
	return fmt.Errorf("%w: %w", ErrConnectionClosed, err)
}

func (c *MdClient) writePayload(ctx context.Context, payload []byte) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-md write: %w", c.closedError())
	}
	frame, err := EncodeMDFrame(payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return fmt.Errorf("sbe-md write: %w", c.closedError())
	}
	if err := applyWriteDeadline(c.conn, ctx); err != nil {
		if !isTimeoutError(err) {
			c.markClosed(err)
		}
		return err
	}
	if _, err := c.conn.Write(frame); err != nil {
		writeErr := fmt.Errorf("sbe-md write: %w", err)
		if !isTimeoutError(err) {
			c.markClosed(writeErr)
		}
		return writeErr
	}
	return nil
}

// Subscribe sends a Subscribe (4) frame.
func (c *MdClient) Subscribe(ctx context.Context, req Subscribe) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-md write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writePayload(ctx, payload)
}

// Unsubscribe sends an Unsubscribe (5) frame.
func (c *MdClient) Unsubscribe(ctx context.Context, req Unsubscribe) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-md write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writePayload(ctx, payload)
}

// ReadMessage reads and decodes the next SBE Market Data message.
func (c *MdClient) ReadMessage(ctx context.Context) (MDMessage, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	if c.closed.Load() {
		return nil, fmt.Errorf("sbe-md read: %w", c.closedError())
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sbe-md read: %w", err)
	}
	for {
		limit := time.Duration(c.livenessTimeout.Load())
		usedLiveness, hbTimeout, err := prepareLivenessRead(c.conn, c.reader, ctx, limit, &c.lastRx)
		if hbTimeout {
			c.markClosed(ErrHeartbeatTimeout)
			_ = c.conn.Close()
			return nil, ErrHeartbeatTimeout
		}
		if err != nil {
			readErr := fmt.Errorf("sbe-md read: %w", err)
			if !isTimeoutError(err) {
				c.markClosed(readErr)
			}
			return nil, readErr
		}
		payload, err := c.frameReader.ReadFrame(c.reader)
		if err != nil {
			if isTimeoutError(err) && usedLiveness && ctx.Err() == nil {
				if time.Since(c.lastRx) < limit {
					continue
				}
				c.markClosed(ErrHeartbeatTimeout)
				_ = c.conn.Close()
				return nil, ErrHeartbeatTimeout
			}
			readErr := fmt.Errorf("sbe-md read: %w", err)
			if !isTimeoutError(err) {
				c.markClosed(readErr)
			}
			return nil, readErr
		}
		c.lastRx = time.Now()
		return DecodeMD(payload)
	}
}

// Close closes the underlying connection.
func (c *MdClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.markClosed(errors.New("sbe-md client closed"))
	return c.conn.Close()
}

// OeDialOptions configures an SBE Order Entry (FIXP over SOFH over TLS) connection (:9879).
type OeDialOptions struct {
	Endpoint          string
	Account           uint32
	Token             string
	Cod               types.CodMode
	ClientFlow        uint8  // defaults to FIXPFlowIdempotent (1)
	KeepaliveInterval uint32 // milliseconds; defaults to 5000
	SessionID         [16]byte
	TLSConfig         *tls.Config
	// Timeout bounds TCP dial, TLS handshake, and the FIXP Negotiate + Establish
	// handshake when positive. If ctx already carries a shorter deadline, the
	// shorter deadline takes precedence. Post-logon reads use the negotiated
	// keepalive liveness timeout instead.
	Timeout time.Duration
}

// OEFrame is returned by OeClient.ReadFrame and holds either a FIXP session
// message (schema 2748) or an application SBE-OE message (schema 22617).
type OEFrame struct {
	FIXP FIXPMessage
	App  OEMessage
}

// OeClient is a connected SBE Order Entry client over FIXP + SOFH + TLS.
type OeClient struct {
	conn        net.Conn
	reader      *bufio.Reader
	sessionID   [16]byte
	sessionInfo *SessionInfo
	flow        uint8
	nextSeqNo   uint64 // guarded by writeMu
	writeMu     sync.Mutex
	readMu      sync.Mutex
	frameReader sofhFrameReader
	lastRx      time.Time // guarded by readMu

	livenessTimeout atomic.Int64 // nanoseconds; <= 0 disables liveness timeout

	closed   atomic.Bool
	closeMu  sync.Mutex
	closeErr error
}

// DialOE connects over TLS to the Xynthex SBE Order Entry gateway and completes
// the FIXP Negotiate + Establish handshake (reading SessionInfo when sent).
func DialOE(ctx context.Context, opts OeDialOptions) (*OeClient, *FIXPEstablishmentAck, error) {
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = types.DefaultSBEOEEndp
	}
	conn, err := dialTLS(ctx, endpoint, opts.TLSConfig, opts.Timeout)
	if err != nil {
		return nil, nil, fmt.Errorf("sbe-oe dial %s: %w", endpoint, err)
	}
	c, ack, err := NewOeClientFromConn(ctx, conn, opts)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return c, ack, nil
}

// NewOeClientFromConn performs FIXP Negotiate and Establish over an existing net.Conn.
func NewOeClientFromConn(ctx context.Context, conn net.Conn, opts OeDialOptions) (*OeClient, *FIXPEstablishmentAck, error) {
	sid := opts.SessionID
	if isZeroSessionID(sid) {
		if _, err := rand.Read(sid[:]); err != nil {
			return nil, nil, fmt.Errorf("generate fixp session id: %w", err)
		}
	}
	flow := opts.ClientFlow
	if flow == 0 {
		flow = FIXPFlowIdempotent
	}
	keepalive := opts.KeepaliveInterval
	if keepalive == 0 {
		keepalive = 5000
	}

	credsBytes, err := (&Credentials{
		Account: opts.Account,
		Cod:     opts.Cod,
		Secret:  opts.Token,
	}).Encode()
	if err != nil {
		return nil, nil, fmt.Errorf("encode sbe credentials: %w", err)
	}

	c := &OeClient{
		conn:      conn,
		sessionID: sid,
		flow:      flow,
		nextSeqNo: 1,
		lastRx:    time.Now(),
	}
	c.reader = bufio.NewReaderSize(rxReader{
		conn: conn,
		onRx: func() {
			c.lastRx = time.Now()
		},
	}, 16*1024)

	// 1. FIXP Negotiate
	negPayload, err := (&FIXPNegotiate{
		SessionID:   sid,
		Timestamp:   uint64(time.Now().UnixNano()),
		ClientFlow:  flow,
		Credentials: credsBytes,
	}).Encode()
	if err != nil {
		return nil, nil, err
	}
	if err := c.writePayload(ctx, negPayload); err != nil {
		return nil, nil, err
	}
	frame, err := c.ReadFrame(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("sbe-oe await negotiation response: %w", err)
	}
	if frame.FIXP == nil {
		return nil, nil, fmt.Errorf("sbe-oe expected FIXP NegotiationResponse, got app message")
	}
	switch m := frame.FIXP.(type) {
	case *FIXPNegotiationResponse:
	case *FIXPNegotiationReject:
		return nil, nil, formatFIXPReject("Negotiate", FIXPNegotiationRejectCodeName(m.Code), m.Code, m.Reason)
	default:
		return nil, nil, fmt.Errorf("sbe-oe expected NegotiationResponse, got fixp template %d", frame.FIXP.FIXPTemplateID())
	}

	// 2. FIXP Establish
	estPayload, err := (&FIXPEstablish{
		SessionID:         sid,
		Timestamp:         uint64(time.Now().UnixNano()),
		KeepaliveInterval: keepalive,
		NextSeqNo:         1,
		Credentials:       credsBytes,
	}).Encode()
	if err != nil {
		return nil, nil, err
	}
	if err := c.writePayload(ctx, estPayload); err != nil {
		return nil, nil, err
	}
	frame, err = c.ReadFrame(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("sbe-oe await establishment ack: %w", err)
	}
	if frame.FIXP == nil {
		return nil, nil, fmt.Errorf("sbe-oe expected FIXP EstablishmentAck, got app message")
	}
	switch m := frame.FIXP.(type) {
	case *FIXPEstablishmentAck:
		kaMs := m.KeepaliveInterval
		if kaMs == 0 {
			kaMs = keepalive
		}
		if kaMs == 0 {
			kaMs = defaultSBEHeartbeatMs
		}
		c.livenessTimeout.Store(int64(3 * time.Duration(kaMs) * time.Millisecond))
		return c, m, nil
	case *FIXPEstablishmentReject:
		return nil, nil, formatFIXPReject("Establish", FIXPEstablishmentRejectCodeName(m.Code), m.Code, m.Reason)
	default:
		return nil, nil, fmt.Errorf("sbe-oe expected EstablishmentAck, got fixp template %d", frame.FIXP.FIXPTemplateID())
	}
}

// SessionID returns the 16-byte FIXP session identifier.
func (c *OeClient) SessionID() [16]byte {
	return c.sessionID
}

// SessionInfo returns the cached SessionInfo (110) if observed via ReadFrame.
func (c *OeClient) SessionInfo() *SessionInfo {
	return c.sessionInfo
}

// SetLivenessTimeout overrides the silent-cut read liveness limit (normally
// set to 3 * FIXPEstablishmentAck.KeepaliveInterval, defaulting to 15s).
// Passing a duration <= 0 disables liveness timeout detection.
func (c *OeClient) SetLivenessTimeout(d time.Duration) {
	c.livenessTimeout.Store(int64(d))
}

func (c *OeClient) markClosed(err error) {
	c.closeMu.Lock()
	if c.closeErr == nil {
		c.closeErr = err
	}
	c.closeMu.Unlock()
	c.closed.Store(true)
}

func (c *OeClient) closedError() error {
	c.closeMu.Lock()
	err := c.closeErr
	c.closeMu.Unlock()
	if err == nil {
		return ErrConnectionClosed
	}
	return fmt.Errorf("%w: %w", ErrConnectionClosed, err)
}

func (c *OeClient) writePayload(ctx context.Context, payload []byte) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	frame, err := EncodeSOFH(payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.writeFrameLocked(ctx, frame)
}

// writeApp writes an application message and counts it in the FIXP sequence.
func (c *OeClient) writeApp(ctx context.Context, payload []byte) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	frame, err := EncodeSOFH(payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.writeFrameLocked(ctx, frame); err != nil {
		return err
	}
	c.nextSeqNo++
	return nil
}

func (c *OeClient) writeFrameLocked(ctx context.Context, frame []byte) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	if err := applyWriteDeadline(c.conn, ctx); err != nil {
		if !isTimeoutError(err) {
			c.markClosed(err)
		}
		return err
	}
	if _, err := c.conn.Write(frame); err != nil {
		writeErr := fmt.Errorf("sbe-oe write: %w", err)
		if !isTimeoutError(err) {
			c.markClosed(writeErr)
		}
		return writeErr
	}
	return nil
}

// NextSeqNo returns the FIXP sequence number of the next application message.
func (c *OeClient) NextSeqNo() uint64 {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.nextSeqNo
}

// NewOrder sends NewOrder (101).
func (c *OeClient) NewOrder(ctx context.Context, req NewOrder) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// CancelOrder sends CancelOrder (102).
func (c *OeClient) CancelOrder(ctx context.Context, req CancelOrder) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// ReplaceOrder sends ReplaceOrder (103).
func (c *OeClient) ReplaceOrder(ctx context.Context, req ReplaceOrder) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// ReportReplayRequest sends ReportReplayRequest (104).
func (c *OeClient) ReportReplayRequest(ctx context.Context, from uint64) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := (&ReportReplayRequest{From: from}).Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// PlaceTrigger sends PlaceTrigger (105).
func (c *OeClient) PlaceTrigger(ctx context.Context, req PlaceTrigger) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// CancelTrigger sends CancelTrigger (106).
func (c *OeClient) CancelTrigger(ctx context.Context, clOrdID uint64) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := (&CancelTrigger{ClOrdID: clOrdID}).Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// MassCancel sends MassCancel (107).
func (c *OeClient) MassCancel(ctx context.Context, req MassCancel) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := req.Encode()
	if err != nil {
		return err
	}
	return c.writeApp(ctx, payload)
}

// SendHeartbeat keeps the session alive while it sends nothing else: FIXP
// Sequence (8) with the next sequence number on an idempotent flow (the
// default), UnsequencedHeartbeat (10) on an unsequenced one. The venue ends a
// sequenced session that sends the unsequenced heartbeat.
func (c *OeClient) SendHeartbeat(ctx context.Context) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	if c.flow == FIXPFlowUnsequenced {
		payload, err := (&FIXPUnsequencedHeartbeat{}).Encode()
		if err != nil {
			return err
		}
		return c.writePayload(ctx, payload)
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := (&FIXPSequence{NextSeqNo: c.nextSeqNo}).Encode()
	if err != nil {
		return err
	}
	frame, err := EncodeSOFH(payload)
	if err != nil {
		return err
	}
	return c.writeFrameLocked(ctx, frame)
}

// SendSequence sends FIXP Sequence (8) with the next sequence number.
func (c *OeClient) SendSequence(ctx context.Context, nextSeqNo uint64) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := (&FIXPSequence{NextSeqNo: nextSeqNo}).Encode()
	if err != nil {
		return err
	}
	return c.writePayload(ctx, payload)
}

// Terminate sends FIXP Terminate (14).
func (c *OeClient) Terminate(ctx context.Context, code uint8, reason string) error {
	if c.closed.Load() {
		return fmt.Errorf("sbe-oe write: %w", c.closedError())
	}
	payload, err := (&FIXPTerminate{
		SessionID: c.sessionID,
		Code:      code,
		Reason:    reason,
	}).Encode()
	if err != nil {
		return err
	}
	return c.writePayload(ctx, payload)
}

// ReadFrame reads the next SOFH frame and decodes it as either FIXP (schema 2748)
// or SBE-OE application message (schema 22617).
func (c *OeClient) ReadFrame(ctx context.Context) (*OEFrame, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	if c.closed.Load() {
		return nil, fmt.Errorf("sbe-oe read: %w", c.closedError())
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sbe-oe read: %w", err)
	}
	var payload []byte
	for {
		limit := time.Duration(c.livenessTimeout.Load())
		usedLiveness, hbTimeout, err := prepareLivenessRead(c.conn, c.reader, ctx, limit, &c.lastRx)
		if hbTimeout {
			c.markClosed(ErrHeartbeatTimeout)
			_ = c.conn.Close()
			return nil, ErrHeartbeatTimeout
		}
		if err != nil {
			readErr := fmt.Errorf("sbe-oe read: %w", err)
			if !isTimeoutError(err) {
				c.markClosed(readErr)
			}
			return nil, readErr
		}
		payload, err = c.frameReader.ReadFrame(c.reader)
		if err != nil {
			if isTimeoutError(err) && usedLiveness && ctx.Err() == nil {
				if time.Since(c.lastRx) < limit {
					continue
				}
				c.markClosed(ErrHeartbeatTimeout)
				_ = c.conn.Close()
				return nil, ErrHeartbeatTimeout
			}
			readErr := fmt.Errorf("sbe-oe read: %w", err)
			if !isTimeoutError(err) {
				c.markClosed(readErr)
			}
			return nil, readErr
		}
		c.lastRx = time.Now()
		break
	}
	hdr, err := DecodeHeader(payload)
	if err != nil {
		return nil, err
	}
	switch hdr.SchemaID {
	case SchemaIDFIXP:
		msg, err := DecodeFIXP(payload)
		if err != nil {
			return nil, err
		}
		if term, ok := msg.(*FIXPTerminate); ok {
			if term.Reason != "" {
				c.markClosed(fmt.Errorf("server sent fixp terminate (code %d): %s", term.Code, term.Reason))
			} else {
				c.markClosed(fmt.Errorf("server sent fixp terminate (code %d)", term.Code))
			}
		}
		return &OEFrame{FIXP: msg}, nil
	case SchemaIDApp:
		msg, err := DecodeOE(payload)
		if err != nil {
			return nil, err
		}
		if si, ok := msg.(*SessionInfo); ok {
			c.sessionInfo = si
		}
		return &OEFrame{App: msg}, nil
	default:
		return nil, fmt.Errorf("%w: schema %d", ErrUnexpectedHdr, hdr.SchemaID)
	}
}

// Close closes the underlying connection.
func (c *OeClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.markClosed(errors.New("sbe-oe client closed"))
	return c.conn.Close()
}

func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func dialTLS(ctx context.Context, endpoint string, tlsCfg *tls.Config, timeout time.Duration) (net.Conn, error) {
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint %q: %w", endpoint, err)
	}
	cfg := tlsCfg
	if cfg == nil {
		cfg = &tls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		}
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: timeout},
		Config:    cfg,
	}
	return dialer.DialContext(ctx, "tcp", endpoint)
}

func applyWriteDeadline(conn net.Conn, ctx context.Context) error {
	if dl, ok := ctx.Deadline(); ok {
		return conn.SetWriteDeadline(dl)
	}
	return conn.SetWriteDeadline(time.Time{})
}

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

func prepareLivenessRead(conn net.Conn, r *bufio.Reader, ctx context.Context, limit time.Duration, lastRx *time.Time) (usedLiveness bool, heartbeatTimeout bool, err error) {
	if limit > 0 {
		if r.Buffered() > 0 {
			// Data is already waiting in the buffer; renew lastRx before judging silence.
			*lastRx = time.Now()
		} else if time.Since(*lastRx) >= limit {
			// Nothing buffered in user space; probe the socket for already-arrived bytes
			// before declaring a heartbeat timeout.
			probeDL := time.Now().Add(livenessProbeTimeout)
			usedProbe := true
			if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(probeDL) {
				probeDL = ctxDL
				usedProbe = false
			}
			if err := conn.SetReadDeadline(probeDL); err != nil {
				return false, false, err
			}
			if _, err := r.Peek(1); err != nil {
				if isTimeoutError(err) && usedProbe && ctx.Err() == nil {
					return false, true, nil
				}
				return false, false, err
			}
			*lastRx = time.Now()
		}
	}

	var deadline time.Time
	hasDeadline := false
	if dl, ok := ctx.Deadline(); ok {
		deadline = dl
		hasDeadline = true
	}
	if limit > 0 {
		remaining := limit - time.Since(*lastRx)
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
		return usedLiveness, false, conn.SetReadDeadline(deadline)
	}
	return false, false, conn.SetReadDeadline(time.Time{})
}

func formatFIXPReject(step, codeName string, code uint8, reason string) error {
	var codeDesc string
	if codeName == strconv.FormatUint(uint64(code), 10) {
		codeDesc = fmt.Sprintf("code %d", code)
	} else {
		codeDesc = fmt.Sprintf("%s, code %d", codeName, code)
	}
	if reason != "" {
		return fmt.Errorf("sbe-oe %s rejected (%s): %s", step, codeDesc, reason)
	}
	return fmt.Errorf("sbe-oe %s rejected (%s)", step, codeDesc)
}

func isZeroSessionID(sid [16]byte) bool {
	for _, b := range sid {
		if b != 0 {
			return false
		}
	}
	return true
}
