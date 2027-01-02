// SPDX-License-Identifier: MIT

package fix

import (
	"fmt"
	"strconv"
	"time"

	"github.com/quantstratum/xynthex-go/types"
)

// Client request types.

// LogonRequest configures FIX 4.4 Logon (35=A).
type LogonRequest struct {
	AccountID          uint32
	Token              string
	HeartBtInt         uint32 // 1..120 seconds (default 30)
	CancelOnDisconnect *bool  // optional tag 20001 (Y/N)
}

// NewOrderSingleRequest configures FIX 4.4 NewOrderSingle (35=D).
type NewOrderSingleRequest struct {
	ClOrdID       uint64
	Account       string
	Symbol        string
	SecurityID    *uint32 // sets 48=<id> and 22=8 when non-nil
	Side          types.Side
	OrderQty      uint64
	OrdType       string // "1"=Market, "2"=Limit, "3"=Stop, "4"=StopLimit, "J"=MarketIfTouched
	Price         string // exact decimal USDC multiple of tick
	StopPx        string // exact decimal USDC trigger level
	TimeInForce   string // "1"=GTC, "3"=IOC, "4"=FOK
	ExecInst      string // "6"=post-only, "E"=reduce-only, "6 E"=both
	MaxFloor      uint64 // optional tag 111: iceberg display quantity in lots (omitted when 0)
	PositionSide  types.PositionSide
	TriggerSource *types.TriggerSource
	OcoGroup      *uint64 // optional tag 20021: shared OCO group identifier across sibling legs (absent/"0" for none)
	TransactTime  time.Time
}

// OrderCancelRequest configures FIX 4.4 OrderCancelRequest (35=F).
type OrderCancelRequest struct {
	ClOrdID      uint64
	OrigClOrdID  uint64
	OrderID      string
	Account      string
	Symbol       string
	SecurityID   *uint32
	Side         types.Side
	OrderQty     *uint64
	TransactTime time.Time
}

// OrderCancelReplaceRequest configures FIX 4.4 OrderCancelReplaceRequest (35=G).
type OrderCancelReplaceRequest struct {
	ClOrdID      uint64
	OrigClOrdID  uint64
	OrderID      string
	Account      string
	Symbol       string
	SecurityID   *uint32
	Side         types.Side
	OrderQty     uint64
	Price        string
	TimeInForce  string // optional "1"
	MaxFloor     uint64 // optional tag 111: restate iceberg display quantity in lots (omitted when 0)
	TransactTime time.Time
}

// OrderMassCancelRequest configures FIX 4.4 OrderMassCancelRequest (35=q).
type OrderMassCancelRequest struct {
	ClOrdID               uint64
	MassCancelRequestType string      // "1"=instrument, "7"=all
	Symbol                string      // optional when 530="1"
	SecurityID            *uint32     // sets 48=<id> and 22=8 when non-nil
	Side                  *types.Side // optional tag 54 ("1"=buy, "2"=sell)
	TransactTime          time.Time
}

// SecurityListRequest configures FIX 4.4 SecurityListRequest (35=x).
type SecurityListRequest struct {
	SecurityReqID           string
	SubscriptionRequestType string // optional "0" (snapshot) or "1" (snapshot+updates)
}

// AccountReportRequest configures FIX 4.4 AccountReportRequest (35=U1).
type AccountReportRequest struct {
	AccountReportReqID string
	FromAccountSeq     uint64
}

// Parsed server / session messages.

// Message is implemented by all typed FIX 4.4 messages returned by ParseMessage.
type Message interface {
	FIXMsgType() string
	Raw() *RawMessage
}

// Header contains standard FIX header fields extracted from a decoded message.
type Header struct {
	MsgType      string
	MsgSeqNum    uint64
	SenderCompID string
	TargetCompID string
	SendingTime  string
	PossDupFlag  bool
}

// LogonMessage represents a parsed Logon (35=A).
type LogonMessage struct {
	Header
	HeartBtInt   uint32
	CashDecimals uint32
	XYZQuantum   string
	raw          *RawMessage
}

func (m *LogonMessage) FIXMsgType() string { return MsgLogon }
func (m *LogonMessage) Raw() *RawMessage   { return m.raw }

// LogoutMessage represents a parsed Logout (35=5).
type LogoutMessage struct {
	Header
	Text string
	raw  *RawMessage
}

func (m *LogoutMessage) FIXMsgType() string { return MsgLogout }
func (m *LogoutMessage) Raw() *RawMessage   { return m.raw }

// HeartbeatMessage represents a parsed Heartbeat (35=0).
type HeartbeatMessage struct {
	Header
	TestReqID string
	raw       *RawMessage
}

func (m *HeartbeatMessage) FIXMsgType() string { return MsgHeartbeat }
func (m *HeartbeatMessage) Raw() *RawMessage   { return m.raw }

// TestRequestMessage represents a parsed TestRequest (35=1).
type TestRequestMessage struct {
	Header
	TestReqID string
	raw       *RawMessage
}

func (m *TestRequestMessage) FIXMsgType() string { return MsgTestRequest }
func (m *TestRequestMessage) Raw() *RawMessage   { return m.raw }

// ResendRequestMessage represents a parsed ResendRequest (35=2).
type ResendRequestMessage struct {
	Header
	BeginSeqNo uint64
	EndSeqNo   uint64
	raw        *RawMessage
}

func (m *ResendRequestMessage) FIXMsgType() string { return MsgResendRequest }
func (m *ResendRequestMessage) Raw() *RawMessage   { return m.raw }

// RejectMessage represents a parsed session-level Reject (35=3).
type RejectMessage struct {
	Header
	RefSeqNum           uint64
	RefTagID            string
	RefMsgType          string
	SessionRejectReason string
	Text                string
	raw                 *RawMessage
}

func (m *RejectMessage) FIXMsgType() string { return MsgReject }
func (m *RejectMessage) Raw() *RawMessage   { return m.raw }

// SequenceResetMessage represents a parsed SequenceReset (35=4).
type SequenceResetMessage struct {
	Header
	NewSeqNo    uint64
	GapFillFlag bool
	raw         *RawMessage
}

func (m *SequenceResetMessage) FIXMsgType() string { return MsgSequenceReset }
func (m *SequenceResetMessage) Raw() *RawMessage   { return m.raw }

// AccountReportStatusType (tag 20005) values on AccountReportStatus (35=U2).
const (
	AccountReportStatusGap uint32 = 0
	AccountReportStatusEnd uint32 = 1
)

// LiquidationStatus (tag 20008) values on LiquidationReport (35=U3).
const (
	LiquidationStatusStarted uint32 = 0
	LiquidationStatusEnded   uint32 = 1
)

// ExecutionReportMessage represents a parsed ExecutionReport (35=8).
type ExecutionReportMessage struct {
	Header
	OrderID        string
	ClOrdID        string
	OrigClOrdID    string
	ExecID         string
	ExecType       string
	OrdStatus      string
	Symbol         string
	SecurityID     string
	Side           string
	PositionEffect string
	PositionSide   types.PositionSide
	OrderQty       string
	OrdType        string
	Price          string
	StopPx         string
	TimeInForce    string
	ExecInst       string
	MaxFloor       string
	LastQty        string
	LastPx         string
	LeavesQty      string
	CumQty         string
	AvgPx          string
	LastLiquidity  string
	OrdRejReason   string
	OcoGroup       string
	AdlLots        *uint64 // optional tag 20010: lots closed by ADL (nil on non-ADL reports)
	AdlPosition    *int64  // optional tag 20011: signed position after ADL (nil on non-ADL reports)
	AdlCash        string  // optional tag 20012: gross cash in quanta as signed integer text ("" on non-ADL reports)
	AdlAtMark      *bool   // optional tag 20013: whether ADL executed at mark price (Y/N; nil on non-ADL reports)
	Text           string
	TransactTime   string
	raw            *RawMessage
}

func (m *ExecutionReportMessage) FIXMsgType() string { return MsgExecutionReport }
func (m *ExecutionReportMessage) Raw() *RawMessage   { return m.raw }

// OrderCancelRejectMessage represents a parsed OrderCancelReject (35=9).
type OrderCancelRejectMessage struct {
	Header
	OrderID          string
	ClOrdID          string
	OrigClOrdID      string
	OrdStatus        string
	CxlRejResponseTo string
	CxlRejReason     string
	Text             string
	raw              *RawMessage
}

func (m *OrderCancelRejectMessage) FIXMsgType() string { return MsgOrderCancelReject }
func (m *OrderCancelRejectMessage) Raw() *RawMessage   { return m.raw }

// OrderMassCancelReportMessage represents a parsed OrderMassCancelReport (35=r).
type OrderMassCancelReportMessage struct {
	Header
	ClOrdID                string
	OrderID                string
	MassCancelRequestType  string
	MassCancelResponse     string
	TotalAffectedOrders    string
	MassCancelRejectReason string
	Text                   string
	Symbol                 string
	SecurityID             string
	SecurityIDSource       string
	Side                   string
	TransactTime           string
	AccountSeq             string
	OwnerSession           string
	AccountReportReqID     string
	raw                    *RawMessage
}

func (m *OrderMassCancelReportMessage) FIXMsgType() string { return MsgOrderMassCancelReport }
func (m *OrderMassCancelReportMessage) Raw() *RawMessage   { return m.raw }

// BusinessMessageRejectMessage represents a parsed BusinessMessageReject (35=j).
type BusinessMessageRejectMessage struct {
	Header
	RefSeqNum            uint64
	RefMsgType           string
	BusinessRejectRefID  string
	BusinessRejectReason string
	Text                 string
	raw                  *RawMessage
}

func (m *BusinessMessageRejectMessage) FIXMsgType() string { return MsgBusinessMessageReject }
func (m *BusinessMessageRejectMessage) Raw() *RawMessage   { return m.raw }

// SecurityListEntry is one instrument in a SecurityList (35=y).
type SecurityListEntry struct {
	Symbol     string
	SecurityID string
}

// SecurityListMessage represents a parsed SecurityList (35=y).
type SecurityListMessage struct {
	Header
	SecurityReqID         string
	SecurityResponseID    string
	SecurityRequestResult string
	Securities            []SecurityListEntry
	raw                   *RawMessage
}

func (m *SecurityListMessage) FIXMsgType() string { return MsgSecurityList }
func (m *SecurityListMessage) Raw() *RawMessage   { return m.raw }

// SecurityStatusMessage represents a parsed SecurityStatus (35=f).
type SecurityStatusMessage struct {
	Header
	Symbol                string
	SecurityID            string
	SecurityTradingStatus string
	Text                  string
	raw                   *RawMessage
}

func (m *SecurityStatusMessage) FIXMsgType() string { return MsgSecurityStatus }
func (m *SecurityStatusMessage) Raw() *RawMessage   { return m.raw }

// AccountReportStatusMessage represents a parsed AccountReportStatus (35=U2).
type AccountReportStatusMessage struct {
	Header
	AccountReportReqID      string
	AccountReportStatusType uint32 // tag 20005: 0=gap, 1=end
	AccountSeq              uint64 // tag 20002: oldest report kept in a gap, or through sequence at end
	LatestAccountSeq        uint64 // tag 20007: latest account sequence number
	Text                    string
	raw                     *RawMessage
}

func (m *AccountReportStatusMessage) FIXMsgType() string { return MsgAccountReportStatus }
func (m *AccountReportStatusMessage) Raw() *RawMessage   { return m.raw }

// LiquidationReportMessage represents a parsed LiquidationReport (35=U3).
type LiquidationReportMessage struct {
	Header
	AccountSeq         uint64 // tag 20002: account report sequence number
	LiquidationStatus  uint32 // tag 20008: 0=started or going on, 1=ended
	LiquidationOutcome string // tag 20009: empty when a pass starts, e.g. "Open", "Uncovered"
	TransactTime       string // tag 60
	Text               string
	raw                *RawMessage
}

func (m *LiquidationReportMessage) FIXMsgType() string { return MsgLiquidationReport }
func (m *LiquidationReportMessage) Raw() *RawMessage   { return m.raw }

// GenericMessage holds any unrecognized FIX message type.
type GenericMessage struct {
	Header
	raw *RawMessage
}

func (m *GenericMessage) FIXMsgType() string { return m.MsgType }
func (m *GenericMessage) Raw() *RawMessage   { return m.raw }

// ParseMessage decodes a validated RawMessage into a typed Message.
func ParseMessage(raw *RawMessage) (Message, error) {
	if raw == nil {
		return nil, fmt.Errorf("%w: nil raw message", ErrMalformedMessage)
	}
	seqNum, err := raw.GetUint64(TagMsgSeqNum)
	if err != nil {
		return nil, err
	}
	hdr := Header{
		MsgType:      raw.MsgType(),
		MsgSeqNum:    seqNum,
		SenderCompID: raw.GetString(TagSenderCompID),
		TargetCompID: raw.GetString(TagTargetCompID),
		SendingTime:  raw.GetString(TagSendingTime),
		PossDupFlag:  raw.GetString(TagPossDupFlag) == "Y",
	}

	switch hdr.MsgType {
	case MsgLogon:
		hb, err := raw.GetUint32(TagHeartBtInt)
		if err != nil {
			return nil, err
		}
		cd, err := raw.GetUint32(TagCashDecimals)
		if err != nil {
			return nil, err
		}
		return &LogonMessage{
			Header:       hdr,
			HeartBtInt:   hb,
			CashDecimals: cd,
			XYZQuantum:   raw.GetString(TagXYZQuantum),
			raw:          raw,
		}, nil
	case MsgLogout:
		return &LogoutMessage{Header: hdr, Text: raw.GetString(TagText), raw: raw}, nil
	case MsgHeartbeat:
		return &HeartbeatMessage{Header: hdr, TestReqID: raw.GetString(TagTestReqID), raw: raw}, nil
	case MsgTestRequest:
		return &TestRequestMessage{Header: hdr, TestReqID: raw.GetString(TagTestReqID), raw: raw}, nil
	case MsgResendRequest:
		begin, err := raw.GetUint64(TagBeginSeqNo)
		if err != nil {
			return nil, err
		}
		end, err := raw.GetUint64(TagEndSeqNo)
		if err != nil {
			return nil, err
		}
		return &ResendRequestMessage{Header: hdr, BeginSeqNo: begin, EndSeqNo: end, raw: raw}, nil
	case MsgReject:
		refSeq, err := raw.GetUint64(TagRefSeqNum)
		if err != nil {
			return nil, err
		}
		return &RejectMessage{
			Header:              hdr,
			RefSeqNum:           refSeq,
			RefTagID:            raw.GetString(TagRefTagID),
			RefMsgType:          raw.GetString(TagRefMsgType),
			SessionRejectReason: raw.GetString(TagSessionRejectReason),
			Text:                raw.GetString(TagText),
			raw:                 raw,
		}, nil
	case MsgSequenceReset:
		newSeq, err := raw.GetUint64(TagNewSeqNo)
		if err != nil {
			return nil, err
		}
		return &SequenceResetMessage{
			Header:      hdr,
			NewSeqNo:    newSeq,
			GapFillFlag: raw.GetString(TagGapFillFlag) == "Y",
			raw:         raw,
		}, nil
	case MsgExecutionReport:
		sideStr := raw.GetString(TagSide)
		posEffect := raw.GetString(TagPositionEffect)
		var posSide types.PositionSide
		if posEffect != "" {
			if side, ok := types.SideFromFIXString(sideStr); ok {
				if ps, ok := types.PositionSideFromFIXEffect(side, posEffect); ok {
					posSide = ps
				}
			}
		}
		var adlLots *uint64
		if s, ok := raw.Get(TagAdlLots); ok && s != "" {
			v, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("fix tag %d uint64 %q: %w", TagAdlLots, s, err)
			}
			adlLots = &v
		}
		var adlPos *int64
		if s, ok := raw.Get(TagAdlPosition); ok && s != "" {
			v, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("fix tag %d int64 %q: %w", TagAdlPosition, s, err)
			}
			adlPos = &v
		}
		var adlAtMark *bool
		if s, ok := raw.Get(TagAdlAtMark); ok && s != "" {
			var v bool
			switch s {
			case "Y":
				v = true
			case "N":
				v = false
			default:
				return nil, fmt.Errorf("fix tag %d bool %q: expected Y or N", TagAdlAtMark, s)
			}
			adlAtMark = &v
		}
		return &ExecutionReportMessage{
			Header:         hdr,
			OrderID:        raw.GetString(TagOrderID),
			ClOrdID:        raw.GetString(TagClOrdID),
			OrigClOrdID:    raw.GetString(TagOrigClOrdID),
			ExecID:         raw.GetString(TagExecID),
			ExecType:       raw.GetString(TagExecType),
			OrdStatus:      raw.GetString(TagOrdStatus),
			Symbol:         raw.GetString(TagSymbol),
			SecurityID:     raw.GetString(TagSecurityID),
			Side:           sideStr,
			PositionEffect: posEffect,
			PositionSide:   posSide,
			OrderQty:       raw.GetString(TagOrderQty),
			OrdType:        raw.GetString(TagOrdType),
			Price:          raw.GetString(TagPrice),
			StopPx:         raw.GetString(TagStopPx),
			TimeInForce:    raw.GetString(TagTimeInForce),
			ExecInst:       raw.GetString(TagExecInst),
			MaxFloor:       raw.GetString(TagMaxFloor),
			LastQty:        raw.GetString(TagLastQty),
			LastPx:         raw.GetString(TagLastPx),
			LeavesQty:      raw.GetString(TagLeavesQty),
			CumQty:         raw.GetString(TagCumQty),
			AvgPx:          raw.GetString(TagAvgPx),
			LastLiquidity:  raw.GetString(TagLastLiquidityInd),
			OrdRejReason:   raw.GetString(TagOrdRejReason),
			OcoGroup:       raw.GetString(TagOcoGroup),
			AdlLots:        adlLots,
			AdlPosition:    adlPos,
			AdlCash:        raw.GetString(TagAdlCash),
			AdlAtMark:      adlAtMark,
			Text:           raw.GetString(TagText),
			TransactTime:   raw.GetString(TagTransactTime),
			raw:            raw,
		}, nil
	case MsgOrderCancelReject:
		return &OrderCancelRejectMessage{
			Header:           hdr,
			OrderID:          raw.GetString(TagOrderID),
			ClOrdID:          raw.GetString(TagClOrdID),
			OrigClOrdID:      raw.GetString(TagOrigClOrdID),
			OrdStatus:        raw.GetString(TagOrdStatus),
			CxlRejResponseTo: raw.GetString(TagCxlRejResponseTo),
			CxlRejReason:     raw.GetString(TagCxlRejReason),
			Text:             raw.GetString(TagText),
			raw:              raw,
		}, nil
	case MsgOrderMassCancelReport:
		return &OrderMassCancelReportMessage{
			Header:                 hdr,
			ClOrdID:                raw.GetString(TagClOrdID),
			OrderID:                raw.GetString(TagOrderID),
			MassCancelRequestType:  raw.GetString(TagMassCancelRequestType),
			MassCancelResponse:     raw.GetString(TagMassCancelResponse),
			TotalAffectedOrders:    raw.GetString(TagTotalAffectedOrders),
			MassCancelRejectReason: raw.GetString(TagMassCancelRejectReason),
			Text:                   raw.GetString(TagText),
			Symbol:                 raw.GetString(TagSymbol),
			SecurityID:             raw.GetString(TagSecurityID),
			SecurityIDSource:       raw.GetString(TagSecurityIDSource),
			Side:                   raw.GetString(TagSide),
			TransactTime:           raw.GetString(TagTransactTime),
			AccountSeq:             raw.GetString(TagAccountSeq),
			OwnerSession:           raw.GetString(TagOwnerSession),
			AccountReportReqID:     raw.GetString(TagAccountReportReqID),
			raw:                    raw,
		}, nil
	case MsgBusinessMessageReject:
		refSeq, err := raw.GetUint64(TagRefSeqNum)
		if err != nil {
			return nil, err
		}
		return &BusinessMessageRejectMessage{
			Header:               hdr,
			RefSeqNum:            refSeq,
			RefMsgType:           raw.GetString(TagRefMsgType),
			BusinessRejectRefID:  raw.GetString(TagBusinessRejectRefID),
			BusinessRejectReason: raw.GetString(TagBusinessRejectReason),
			Text:                 raw.GetString(TagText),
			raw:                  raw,
		}, nil
	case MsgSecurityList:
		syms := raw.GetAll(TagSymbol)
		ids := raw.GetAll(TagSecurityID)
		n := len(syms)
		if len(ids) > n {
			n = len(ids)
		}
		entries := make([]SecurityListEntry, 0, n)
		for i := 0; i < n; i++ {
			var e SecurityListEntry
			if i < len(syms) {
				e.Symbol = syms[i]
			}
			if i < len(ids) {
				e.SecurityID = ids[i]
			}
			entries = append(entries, e)
		}
		return &SecurityListMessage{
			Header:                hdr,
			SecurityReqID:         raw.GetString(TagSecurityReqID),
			SecurityResponseID:    raw.GetString(TagSecurityResponseID),
			SecurityRequestResult: raw.GetString(TagSecurityRequestResult),
			Securities:            entries,
			raw:                   raw,
		}, nil
	case MsgSecurityStatus:
		return &SecurityStatusMessage{
			Header:                hdr,
			Symbol:                raw.GetString(TagSymbol),
			SecurityID:            raw.GetString(TagSecurityID),
			SecurityTradingStatus: raw.GetString(TagSecurityTradingStatus),
			Text:                  raw.GetString(TagText),
			raw:                   raw,
		}, nil
	case MsgAccountReportStatus:
		statusType, err := raw.GetUint32(TagAccountReportStatusType)
		if err != nil {
			return nil, err
		}
		accountSeq, err := raw.GetUint64(TagAccountSeq)
		if err != nil {
			return nil, err
		}
		latestAccountSeq, err := raw.GetUint64(TagLatestAccountSeq)
		if err != nil {
			return nil, err
		}
		return &AccountReportStatusMessage{
			Header:                  hdr,
			AccountReportReqID:      raw.GetString(TagAccountReportReqID),
			AccountReportStatusType: statusType,
			AccountSeq:              accountSeq,
			LatestAccountSeq:        latestAccountSeq,
			Text:                    raw.GetString(TagText),
			raw:                     raw,
		}, nil
	case MsgLiquidationReport:
		accountSeq, err := raw.GetUint64(TagAccountSeq)
		if err != nil {
			return nil, err
		}
		liqStatus, err := raw.GetUint32(TagLiquidationStatus)
		if err != nil {
			return nil, err
		}
		return &LiquidationReportMessage{
			Header:             hdr,
			AccountSeq:         accountSeq,
			LiquidationStatus:  liqStatus,
			LiquidationOutcome: raw.GetString(TagLiquidationOutcome),
			TransactTime:       raw.GetString(TagTransactTime),
			Text:               raw.GetString(TagText),
			raw:                raw,
		}, nil
	default:
		return &GenericMessage{Header: hdr, raw: raw}, nil
	}
}

func formatUint64(v uint64) string {
	return strconv.FormatUint(v, 10)
}

func formatUint32(v uint32) string {
	return strconv.FormatUint(uint64(v), 10)
}
