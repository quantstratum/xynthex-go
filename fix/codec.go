// SPDX-License-Identifier: MIT

// Package fix implements a FIX 4.4 wire codec and TLS TCP client for the
// Xynthex FIX order-entry gateway (:9878).
package fix

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// FIX 4.4 framing constants.
const (
	BeginString = "FIX.4.4"
	SOH         = byte(0x01)

	MaxMessageBytes = 4 * 1024 * 1024
)

// Standard and Xynthex-custom FIX 4.4 tags.
const (
	TagAccount                 = 1
	TagAvgPx                   = 6
	TagBeginSeqNo              = 7
	TagBeginString             = 8
	TagBodyLength              = 9
	TagCheckSum                = 10
	TagClOrdID                 = 11
	TagCumQty                  = 14
	TagEndSeqNo                = 16
	TagExecID                  = 17
	TagExecInst                = 18
	TagSecurityIDSource        = 22
	TagLastPx                  = 31
	TagLastQty                 = 32
	TagMsgSeqNum               = 34
	TagMsgType                 = 35
	TagNewSeqNo                = 36
	TagOrderID                 = 37
	TagOrderQty                = 38
	TagOrdStatus               = 39
	TagOrdType                 = 40
	TagOrigClOrdID             = 41
	TagPossDupFlag             = 43
	TagPrice                   = 44
	TagRefSeqNum               = 45
	TagSecurityID              = 48
	TagSenderCompID            = 49
	TagSendingTime             = 52
	TagSide                    = 54
	TagSymbol                  = 55
	TagTargetCompID            = 56
	TagText                    = 58
	TagTimeInForce             = 59
	TagTransactTime            = 60
	TagPositionEffect          = 77
	TagEncryptMethod           = 98
	TagStopPx                  = 99
	TagCxlRejReason            = 102
	TagOrdRejReason            = 103
	TagHeartBtInt              = 108
	TagMaxFloor                = 111
	TagTestReqID               = 112
	TagGapFillFlag             = 123
	TagResetSeqNumFlag         = 141
	TagNoRelatedSym            = 146
	TagExecType                = 150
	TagLeavesQty               = 151
	TagSubscriptionRequestType = 263
	TagSecurityReqID           = 320
	TagSecurityResponseID      = 322
	TagSecurityTradingStatus   = 326
	TagRefTagID                = 371
	TagRefMsgType              = 372
	TagSessionRejectReason     = 373
	TagBusinessRejectRefID     = 379
	TagBusinessRejectReason    = 380
	TagCxlRejResponseTo        = 434
	TagMassCancelRequestType   = 530
	TagMassCancelResponse      = 531
	TagMassCancelRejectReason  = 532
	TagTotalAffectedOrders     = 533
	TagUsername                = 553
	TagPassword                = 554
	TagSecurityListRequestType = 559
	TagSecurityRequestResult   = 560
	TagLastLiquidityInd        = 851

	// Xynthex custom tags (20001..20021).
	TagCancelOnDisconnect      = 20001
	TagAccountSeq              = 20002
	TagAccountReportReqID      = 20003
	TagFromAccountSeq          = 20004
	TagAccountReportStatusType = 20005
	TagOwnerSession            = 20006
	TagLatestAccountSeq        = 20007
	TagLiquidationStatus       = 20008
	TagLiquidationOutcome      = 20009
	TagAdlLots                 = 20010
	TagAdlPosition             = 20011
	TagAdlCash                 = 20012
	TagAdlAtMark               = 20013
	TagCashDecimals            = 20017
	TagXYZQuantum              = 20018
	TagTriggerSource           = 20019
	TagOcoGroup                = 20021
)

// FIX 4.4 MsgType (35) constants.
const (
	MsgHeartbeat                 = "0"
	MsgTestRequest               = "1"
	MsgResendRequest             = "2"
	MsgReject                    = "3"
	MsgSequenceReset             = "4"
	MsgLogout                    = "5"
	MsgExecutionReport           = "8"
	MsgOrderCancelReject         = "9"
	MsgLogon                     = "A"
	MsgNewOrderSingle            = "D"
	MsgOrderCancelRequest        = "F"
	MsgOrderCancelReplaceRequest = "G"
	MsgSecurityStatus            = "f"
	MsgBusinessMessageReject     = "j"
	MsgOrderMassCancelRequest    = "q"
	MsgOrderMassCancelReport     = "r"
	MsgSecurityListRequest       = "x"
	MsgSecurityList              = "y"
	MsgAccountReportRequest      = "U1"
	MsgAccountReportStatus       = "U2"
	MsgLiquidationReport         = "U3"
)

// Codec errors.
var (
	ErrMalformedMessage = errors.New("malformed fix message")
	ErrBadBeginString   = errors.New("unexpected fix BeginString")
	ErrBadBodyLength    = errors.New("invalid fix BodyLength")
	ErrBadChecksum      = errors.New("invalid fix CheckSum")
	ErrMessageTooLarge  = errors.New("fix message exceeds maximum size")
)

// Field is a single FIX tag=value pair.
type Field struct {
	Tag   int
	Value string
}

// RawMessage holds an ordered list of decoded FIX fields.
type RawMessage struct {
	Fields []Field
}

// Get returns the first value for tag, or ("", false) if absent.
func (m *RawMessage) Get(tag int) (string, bool) {
	for _, f := range m.Fields {
		if f.Tag == tag {
			return f.Value, true
		}
	}
	return "", false
}

// GetString returns the first value for tag, or "" if absent.
func (m *RawMessage) GetString(tag int) string {
	v, _ := m.Get(tag)
	return v
}

// GetAll returns all values for tag in wire order (useful for repeating groups).
func (m *RawMessage) GetAll(tag int) []string {
	var out []string
	for _, f := range m.Fields {
		if f.Tag == tag {
			out = append(out, f.Value)
		}
	}
	return out
}

// GetUint64 parses tag as uint64, returning 0 if absent.
func (m *RawMessage) GetUint64(tag int) (uint64, error) {
	s, ok := m.Get(tag)
	if !ok || s == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("fix tag %d uint64 %q: %w", tag, s, err)
	}
	return v, nil
}

// GetUint32 parses tag as uint32, returning 0 if absent.
func (m *RawMessage) GetUint32(tag int) (uint32, error) {
	s, ok := m.Get(tag)
	if !ok || s == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("fix tag %d uint32 %q: %w", tag, s, err)
	}
	return uint32(v), nil
}

// MsgType returns tag 35.
func (m *RawMessage) MsgType() string {
	return m.GetString(TagMsgType)
}

// FormatUTCTimestamp formats a time.Time as FIX UTC timestamp YYYYMMDD-HH:MM:SS.sss.
func FormatUTCTimestamp(t time.Time) string {
	return t.UTC().Format("20060102-15:04:05.000")
}

// Checksum computes the FIX 4.4 8-bit checksum (sum of bytes mod 256).
func Checksum(data []byte) byte {
	var sum uint32
	for _, b := range data {
		sum += uint32(b)
	}
	return byte(sum & 0xff)
}

// Encode builds a complete FIX 4.4 wire frame with 8=FIX.4.4, 9=BodyLength,
// standard header (35, 34, 49, 52, 56), body fields, and 10=CheckSum.
func Encode(msgType string, seqNum uint64, senderCompID, targetCompID string, sendingTime time.Time, body []Field) ([]byte, error) {
	if msgType == "" {
		return nil, fmt.Errorf("%w: empty MsgType", ErrMalformedMessage)
	}
	var bodyBuf bytes.Buffer
	writeField(&bodyBuf, TagMsgType, msgType)
	writeField(&bodyBuf, TagMsgSeqNum, strconv.FormatUint(seqNum, 10))
	writeField(&bodyBuf, TagSenderCompID, senderCompID)
	writeField(&bodyBuf, TagSendingTime, FormatUTCTimestamp(sendingTime))
	writeField(&bodyBuf, TagTargetCompID, targetCompID)
	for _, f := range body {
		if strings.ContainsRune(f.Value, rune(SOH)) {
			return nil, fmt.Errorf("%w: field %d contains SOH", ErrMalformedMessage, f.Tag)
		}
		writeField(&bodyBuf, f.Tag, f.Value)
	}

	var frame bytes.Buffer
	writeField(&frame, TagBeginString, BeginString)
	writeField(&frame, TagBodyLength, strconv.Itoa(bodyBuf.Len()))
	frame.Write(bodyBuf.Bytes())

	csum := Checksum(frame.Bytes())
	writeField(&frame, TagCheckSum, fmt.Sprintf("%03d", csum))

	if frame.Len() > MaxMessageBytes {
		return nil, ErrMessageTooLarge
	}
	return frame.Bytes(), nil
}

func writeField(buf *bytes.Buffer, tag int, value string) {
	buf.WriteString(strconv.Itoa(tag))
	buf.WriteByte('=')
	buf.WriteString(value)
	buf.WriteByte(SOH)
}

// Decode parses and validates a single FIX 4.4 frame (BeginString, BodyLength, CheckSum).
func Decode(frame []byte) (*RawMessage, error) {
	if len(frame) == 0 || frame[len(frame)-1] != SOH {
		return nil, fmt.Errorf("%w: missing trailing SOH", ErrMalformedMessage)
	}
	// Locate 10=XXX\x01 at the end.
	trailerIdx := bytes.LastIndex(frame[:len(frame)-1], []byte{SOH, '1', '0', '='})
	if trailerIdx < 0 {
		return nil, fmt.Errorf("%w: missing tag 10 trailer", ErrMalformedMessage)
	}
	csumStart := trailerIdx + 1
	csumField := string(frame[csumStart : len(frame)-1])
	if !strings.HasPrefix(csumField, "10=") || len(csumField) != 6 {
		return nil, fmt.Errorf("%w: malformed tag 10 %q", ErrBadChecksum, csumField)
	}
	wantCsum, err := strconv.Atoi(csumField[3:])
	if err != nil || wantCsum < 0 || wantCsum > 255 {
		return nil, fmt.Errorf("%w: invalid tag 10 %q", ErrBadChecksum, csumField)
	}
	gotCsum := int(Checksum(frame[:csumStart]))
	if gotCsum != wantCsum {
		return nil, fmt.Errorf("%w: got %03d want %03d", ErrBadChecksum, gotCsum, wantCsum)
	}

	parts := bytes.Split(frame[:len(frame)-1], []byte{SOH})
	if len(parts) < 3 {
		return nil, fmt.Errorf("%w: too few fields", ErrMalformedMessage)
	}

	fields := make([]Field, 0, len(parts))
	for _, p := range parts {
		eq := bytes.IndexByte(p, '=')
		if eq <= 0 {
			return nil, fmt.Errorf("%w: bad field %q", ErrMalformedMessage, string(p))
		}
		tag, err := strconv.Atoi(string(p[:eq]))
		if err != nil || tag <= 0 {
			return nil, fmt.Errorf("%w: bad tag %q", ErrMalformedMessage, string(p[:eq]))
		}
		fields = append(fields, Field{
			Tag:   tag,
			Value: string(p[eq+1:]),
		})
	}

	if fields[0].Tag != TagBeginString || fields[0].Value != BeginString {
		return nil, fmt.Errorf("%w: got %v=%q", ErrBadBeginString, fields[0].Tag, fields[0].Value)
	}
	if fields[1].Tag != TagBodyLength {
		return nil, fmt.Errorf("%w: second tag is %d", ErrBadBodyLength, fields[1].Tag)
	}
	declaredLen, err := strconv.Atoi(fields[1].Value)
	if err != nil || declaredLen < 0 {
		return nil, fmt.Errorf("%w: %q", ErrBadBodyLength, fields[1].Value)
	}

	// Body starts immediately after "8=FIX.4.4\x019=<BodyLength>\x01".
	prefixLen := len(parts[0]) + 1 + len(parts[1]) + 1
	actualBodyLen := csumStart - prefixLen
	if actualBodyLen != declaredLen {
		return nil, fmt.Errorf("%w: declared %d actual %d", ErrBadBodyLength, declaredLen, actualBodyLen)
	}

	return &RawMessage{Fields: fields}, nil
}

// ReadFrame reads a single length-validated FIX 4.4 frame from a buffered stream.
func ReadFrame(r *bufio.Reader) ([]byte, error) {
	// Read 8=FIX.4.4\x01
	f8, err := r.ReadBytes(SOH)
	if err != nil {
		return nil, err
	}
	if string(f8) != "8=FIX.4.4\x01" {
		return nil, fmt.Errorf("%w: got %q", ErrBadBeginString, string(f8))
	}
	// Read 9=<BodyLength>\x01
	f9, err := r.ReadBytes(SOH)
	if err != nil {
		return nil, err
	}
	if len(f9) < 4 || string(f9[:2]) != "9=" {
		return nil, fmt.Errorf("%w: got %q", ErrBadBodyLength, string(f9))
	}
	bodyLen, err := strconv.Atoi(string(f9[2 : len(f9)-1]))
	if err != nil || bodyLen < 0 {
		return nil, fmt.Errorf("%w: %q", ErrBadBodyLength, string(f9))
	}
	// Trailer is always 7 bytes: "10=XXX\x01".
	const trailerLen = 7
	totalLen := len(f8) + len(f9) + bodyLen + trailerLen
	if totalLen > MaxMessageBytes {
		return nil, ErrMessageTooLarge
	}

	buf := make([]byte, totalLen)
	offset := copy(buf, f8)
	offset += copy(buf[offset:], f9)
	if _, err := io.ReadFull(r, buf[offset:]); err != nil {
		return nil, err
	}
	return buf, nil
}
