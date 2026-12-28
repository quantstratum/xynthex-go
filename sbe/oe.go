// SPDX-License-Identifier: MIT

package sbe

import (
	"encoding/binary"
	"fmt"

	"github.com/quantstratum/xynthex-go/types"
)

// SBE-OE template IDs (Schema 22617, Version 6, IDs 100..130).
const (
	TemplateCredentials         uint16 = 100
	TemplateNewOrder            uint16 = 101
	TemplateCancelOrder         uint16 = 102
	TemplateReplaceOrder        uint16 = 103
	TemplateReportReplayRequest uint16 = 104
	TemplatePlaceTrigger        uint16 = 105
	TemplateCancelTrigger       uint16 = 106
	TemplateMassCancel          uint16 = 107

	TemplateSessionInfo       uint16 = 110
	TemplateOrderAccepted     uint16 = 111
	TemplateOrderRejected     uint16 = 112
	TemplateFill              uint16 = 113
	TemplateOrderDone         uint16 = 114
	TemplateOrderReplaced     uint16 = 115
	TemplateReplaceRejected   uint16 = 116
	TemplateCancelRejected    uint16 = 117
	TemplateEdgeReject        uint16 = 118
	TemplateReplayGap         uint16 = 119
	TemplateReplayComplete    uint16 = 120
	TemplateSessionClosed     uint16 = 121
	TemplateAdlClose          uint16 = 122
	TemplateLiquidationStatus uint16 = 123
	TemplateOrderRunEnded     uint16 = 124
	TemplateTriggerAccepted   uint16 = 125
	TemplateTriggerRejected   uint16 = 126
	TemplateTriggerFired      uint16 = 127
	TemplateTriggerCancelled  uint16 = 128
	TemplateTriggerDeferred   uint16 = 129
	TemplateMassCancelReport  uint16 = 130
)

// OEMessage is implemented by all decoded SBE Order Entry messages (templates 100..130).
type OEMessage interface {
	OETemplateID() uint16
}

// ReportHeader is the 33-byte prefix shared by OE report templates (offsets 0..32).
type ReportHeader struct {
	AcctSeq  uint64
	Seq      uint64
	Index    uint32
	T        uint64
	Session  uint32
	Replayed bool
}

func putReportHeader(dst []byte, h ReportHeader) {
	binary.LittleEndian.PutUint64(dst[0:8], h.AcctSeq)
	binary.LittleEndian.PutUint64(dst[8:16], h.Seq)
	binary.LittleEndian.PutUint32(dst[16:20], h.Index)
	binary.LittleEndian.PutUint64(dst[20:28], h.T)
	binary.LittleEndian.PutUint32(dst[28:32], h.Session)
	if h.Replayed {
		dst[32] = 1
	}
}

func getReportHeader(src []byte) ReportHeader {
	return ReportHeader{
		AcctSeq:  binary.LittleEndian.Uint64(src[0:8]),
		Seq:      binary.LittleEndian.Uint64(src[8:16]),
		Index:    binary.LittleEndian.Uint32(src[16:20]),
		T:        binary.LittleEndian.Uint64(src[20:28]),
		Session:  binary.LittleEndian.Uint32(src[28:32]),
		Replayed: src[32] != 0,
	}
}

// OrderHeader is the 87-byte prefix shared by order report templates (offsets 0..86).
type OrderHeader struct {
	ReportHeader
	OrderID    uint64
	ClOrdID    uint64
	Instrument uint32
	Side       types.Side
	CumQty     uint64
	CumCash    types.Int128
	Leaves     uint64
	Status     uint8
}

func putOrderHeader(dst []byte, h OrderHeader) {
	putReportHeader(dst, h.ReportHeader)
	binary.LittleEndian.PutUint64(dst[33:41], h.OrderID)
	binary.LittleEndian.PutUint64(dst[41:49], h.ClOrdID)
	binary.LittleEndian.PutUint32(dst[49:53], h.Instrument)
	dst[53] = uint8(h.Side)
	binary.LittleEndian.PutUint64(dst[54:62], h.CumQty)
	putQuanta128(dst, 62, h.CumCash)
	binary.LittleEndian.PutUint64(dst[78:86], h.Leaves)
	dst[86] = h.Status
}

func getOrderHeader(src []byte) OrderHeader {
	return OrderHeader{
		ReportHeader: getReportHeader(src),
		OrderID:      binary.LittleEndian.Uint64(src[33:41]),
		ClOrdID:      binary.LittleEndian.Uint64(src[41:49]),
		Instrument:   binary.LittleEndian.Uint32(src[49:53]),
		Side:         types.Side(src[53]),
		CumQty:       binary.LittleEndian.Uint64(src[54:62]),
		CumCash:      getQuanta128(src, 62),
		Leaves:       binary.LittleEndian.Uint64(src[78:86]),
		Status:       src[86],
	}
}

// Credentials (template 100, blockLength 5) + varString secret.
type Credentials struct {
	Account uint32
	Cod     types.CodMode
	Secret  string
}

func (m *Credentials) OETemplateID() uint16 { return TemplateCredentials }

// Encode serializes Credentials (including 8B SBE header) for FIXP Negotiate/Establish.
func (m *Credentials) Encode() ([]byte, error) {
	buf := allocMessage(TemplateCredentials, SchemaIDApp, SchemaVersionApp, 5)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.Account)
	b[4] = uint8(m.Cod)
	return appendVarBytes(buf, []byte(m.Secret))
}

// NewOrder (template 101, blockLength 48 in schema v6; 40 in v4/v5; 39 in v3).
type NewOrder struct {
	ClOrdID    uint64
	Instrument uint32
	Side       types.Side
	Qty        uint64
	OrdType    types.OrdType
	Price      types.Uint128
	Tif        types.Tif
	ExecInst   uint8
	DisplayQty uint64 // sinceVersion 6: iceberg visible lots; 0 for plain order
}

func (m *NewOrder) OETemplateID() uint16 { return TemplateNewOrder }

// Encode serializes NewOrder to SBE bytes (schema v6, blockLength 48).
func (m *NewOrder) Encode() ([]byte, error) {
	buf := allocMessage(TemplateNewOrder, SchemaIDApp, SchemaVersionApp, 48)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.ClOrdID)
	binary.LittleEndian.PutUint32(b[8:12], m.Instrument)
	b[12] = uint8(m.Side)
	binary.LittleEndian.PutUint64(b[13:21], m.Qty)
	b[21] = uint8(m.OrdType)
	putTicks128(b, 22, m.Price)
	b[38] = uint8(m.Tif)
	b[39] = m.ExecInst
	binary.LittleEndian.PutUint64(b[40:48], m.DisplayQty)
	return buf, nil
}

// CancelOrder (template 102, blockLength 17).
type CancelOrder struct {
	By      types.CancelBy
	OrderID uint64
	ClOrdID uint64
}

func (m *CancelOrder) OETemplateID() uint16 { return TemplateCancelOrder }

// Encode serializes CancelOrder to SBE bytes.
func (m *CancelOrder) Encode() ([]byte, error) {
	buf := allocMessage(TemplateCancelOrder, SchemaIDApp, SchemaVersionApp, 17)
	b := buf[HeaderLength:]
	b[0] = uint8(m.By)
	binary.LittleEndian.PutUint64(b[1:9], m.OrderID)
	binary.LittleEndian.PutUint64(b[9:17], m.ClOrdID)
	return buf, nil
}

// ReplaceOrder (template 103, blockLength 41).
type ReplaceOrder struct {
	By      types.CancelBy
	OrderID uint64
	ClOrdID uint64
	Price   types.Uint128
	Qty     uint64
}

func (m *ReplaceOrder) OETemplateID() uint16 { return TemplateReplaceOrder }

// Encode serializes ReplaceOrder to SBE bytes.
func (m *ReplaceOrder) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReplaceOrder, SchemaIDApp, SchemaVersionApp, 41)
	b := buf[HeaderLength:]
	b[0] = uint8(m.By)
	binary.LittleEndian.PutUint64(b[1:9], m.OrderID)
	binary.LittleEndian.PutUint64(b[9:17], m.ClOrdID)
	putTicks128(b, 17, m.Price)
	binary.LittleEndian.PutUint64(b[33:41], m.Qty)
	return buf, nil
}

// ReportReplayRequest (template 104, blockLength 8).
type ReportReplayRequest struct {
	From uint64
}

func (m *ReportReplayRequest) OETemplateID() uint16 { return TemplateReportReplayRequest }

// Encode serializes ReportReplayRequest to SBE bytes.
func (m *ReportReplayRequest) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReportReplayRequest, SchemaIDApp, SchemaVersionApp, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.From)
	return buf, nil
}

// PlaceTrigger (template 105, blockLength 67 in schema v5; 66 in v3/v4).
type PlaceTrigger struct {
	ClOrdID    uint64
	Instrument uint32
	Side       types.Side
	Qty        uint64
	Source     types.TriggerSource
	Op         types.TriggerOp
	Level      types.Uint128
	OrdType    types.OrdType
	Price      types.Uint128
	Tif        types.Tif
	ReduceOnly bool
	// OCO is a shared OCO group identifier across sibling trigger legs (0 if none).
	// Manually cancelling one leg does not cancel the other leg.
	OCO          uint64
	PositionSide types.PositionSide
}

func (m *PlaceTrigger) OETemplateID() uint16 { return TemplatePlaceTrigger }

// Encode serializes PlaceTrigger to SBE bytes.
func (m *PlaceTrigger) Encode() ([]byte, error) {
	buf := allocMessage(TemplatePlaceTrigger, SchemaIDApp, SchemaVersionApp, 67)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.ClOrdID)
	binary.LittleEndian.PutUint32(b[8:12], m.Instrument)
	b[12] = uint8(m.Side)
	binary.LittleEndian.PutUint64(b[13:21], m.Qty)
	b[21] = uint8(m.Source)
	b[22] = uint8(m.Op)
	putTicks128(b, 23, m.Level)
	b[39] = uint8(m.OrdType)
	putTicks128(b, 40, m.Price)
	b[56] = uint8(m.Tif)
	if m.ReduceOnly {
		b[57] = 1
	}
	binary.LittleEndian.PutUint64(b[58:66], m.OCO)
	b[66] = m.PositionSide.SBEUint8()
	return buf, nil
}

// CancelTrigger (template 106, blockLength 8).
type CancelTrigger struct {
	ClOrdID uint64
}

func (m *CancelTrigger) OETemplateID() uint16 { return TemplateCancelTrigger }

// Encode serializes CancelTrigger to SBE bytes.
func (m *CancelTrigger) Encode() ([]byte, error) {
	buf := allocMessage(TemplateCancelTrigger, SchemaIDApp, SchemaVersionApp, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.ClOrdID)
	return buf, nil
}

// MassCancel (template 107, blockLength 7).
type MassCancel struct {
	Scope      types.MassCancelScope
	Instrument uint32
	Side       types.MassCancelSide
	Triggers   bool
}

func (m *MassCancel) OETemplateID() uint16 { return TemplateMassCancel }

// Encode serializes MassCancel to SBE bytes.
func (m *MassCancel) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMassCancel, SchemaIDApp, SchemaVersionApp, 7)
	b := buf[HeaderLength:]
	b[0] = uint8(m.Scope)
	binary.LittleEndian.PutUint32(b[1:5], m.Instrument)
	b[5] = uint8(m.Side)
	if m.Triggers {
		b[6] = 1
	}
	return buf, nil
}

// SessionInfo (template 110, blockLength 30).
type SessionInfo struct {
	Session      uint32
	Account      uint32
	Cod          types.CodMode
	CashDecimals uint32
	XYZQuantum   types.Dec128
}

func (m *SessionInfo) OETemplateID() uint16 { return TemplateSessionInfo }

// Encode serializes SessionInfo to SBE bytes.
func (m *SessionInfo) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSessionInfo, SchemaIDApp, SchemaVersionApp, 30)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.Session)
	binary.LittleEndian.PutUint32(b[4:8], m.Account)
	b[8] = uint8(m.Cod)
	binary.LittleEndian.PutUint32(b[9:13], m.CashDecimals)
	putDec128(b, 13, m.XYZQuantum)
	return buf, nil
}

// OrderAccepted (template 111, blockLength 124 in schema v6; 116 in v5; 115 in v4).
type OrderAccepted struct {
	OrderHeader
	ReqRef       uint64
	ReqSession   uint32
	Limit        types.Uint128
	PositionSide types.PositionSide
	DisplayQty   uint64 // sinceVersion 6: iceberg visible lots; 0 for plain order
}

func (m *OrderAccepted) OETemplateID() uint16 { return TemplateOrderAccepted }

// Encode serializes OrderAccepted to SBE bytes (schema v6, blockLength 124).
func (m *OrderAccepted) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOrderAccepted, SchemaIDApp, SchemaVersionApp, 124)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.ReqRef)
	binary.LittleEndian.PutUint32(b[95:99], m.ReqSession)
	putTicks128(b, 99, m.Limit)
	b[115] = m.PositionSide.SBEUint8()
	binary.LittleEndian.PutUint64(b[116:124], m.DisplayQty)
	return buf, nil
}

// OrderRejected (template 112, blockLength 104 in schema v5; 103 in v4) + varString text.
type OrderRejected struct {
	OrderHeader
	ReqRef       uint64
	ReqSession   uint32
	Reason       types.ReasonCode
	SubCode      uint16
	PositionSide types.PositionSide
	Text         string
}

func (m *OrderRejected) OETemplateID() uint16 { return TemplateOrderRejected }

// Encode serializes OrderRejected to SBE bytes.
func (m *OrderRejected) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOrderRejected, SchemaIDApp, SchemaVersionApp, 104)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.ReqRef)
	binary.LittleEndian.PutUint32(b[95:99], m.ReqSession)
	binary.LittleEndian.PutUint16(b[99:101], uint16(m.Reason))
	binary.LittleEndian.PutUint16(b[101:103], m.SubCode)
	b[103] = m.PositionSide.SBEUint8()
	return appendVarBytes(buf, []byte(m.Text))
}

// Fill (template 113, blockLength 137 in schema v5; 136 in v4).
type Fill struct {
	OrderHeader
	TradeID      uint64
	Liquidity    uint8
	Price        types.Uint128
	Qty          uint64
	Fee          types.Int128
	PositionSide types.PositionSide
}

func (m *Fill) OETemplateID() uint16 { return TemplateFill }

// Encode serializes Fill to SBE bytes.
func (m *Fill) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFill, SchemaIDApp, SchemaVersionApp, 137)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.TradeID)
	b[95] = m.Liquidity
	putTicks128(b, 96, m.Price)
	binary.LittleEndian.PutUint64(b[112:120], m.Qty)
	putQuanta128(b, 120, m.Fee)
	b[136] = m.PositionSide.SBEUint8()
	return buf, nil
}

// OrderDone (template 114, blockLength 102 in schema v5; 89 in v4).
type OrderDone struct {
	OrderHeader
	Terminal     uint8
	CancelReason uint8
	ReqRef       uint64
	ReqSession   uint32
	PositionSide types.PositionSide
}

func (m *OrderDone) OETemplateID() uint16 { return TemplateOrderDone }

// Encode serializes OrderDone to SBE bytes.
func (m *OrderDone) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOrderDone, SchemaIDApp, SchemaVersionApp, 102)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	b[87] = m.Terminal
	b[88] = m.CancelReason
	binary.LittleEndian.PutUint64(b[89:97], m.ReqRef)
	binary.LittleEndian.PutUint32(b[97:101], m.ReqSession)
	b[101] = m.PositionSide.SBEUint8()
	return buf, nil
}

// OrderReplaced (template 115, blockLength 124 in schema v5; 123 in v4).
type OrderReplaced struct {
	OrderHeader
	ReqRef       uint64
	ReqSession   uint32
	Price        types.Uint128
	Qty          uint64
	PositionSide types.PositionSide
}

func (m *OrderReplaced) OETemplateID() uint16 { return TemplateOrderReplaced }

// Encode serializes OrderReplaced to SBE bytes.
func (m *OrderReplaced) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOrderReplaced, SchemaIDApp, SchemaVersionApp, 124)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.ReqRef)
	binary.LittleEndian.PutUint32(b[95:99], m.ReqSession)
	putTicks128(b, 99, m.Price)
	binary.LittleEndian.PutUint64(b[115:123], m.Qty)
	b[123] = m.PositionSide.SBEUint8()
	return buf, nil
}

// ReplaceRejected (template 116, blockLength 104 in schema v5; 103 in v4).
type ReplaceRejected struct {
	OrderHeader
	ReqRef       uint64
	ReqSession   uint32
	Reason       types.ReasonCode
	SubCode      uint16
	PositionSide types.PositionSide
}

func (m *ReplaceRejected) OETemplateID() uint16 { return TemplateReplaceRejected }

// Encode serializes ReplaceRejected to SBE bytes.
func (m *ReplaceRejected) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReplaceRejected, SchemaIDApp, SchemaVersionApp, 104)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.ReqRef)
	binary.LittleEndian.PutUint32(b[95:99], m.ReqSession)
	binary.LittleEndian.PutUint16(b[99:101], uint16(m.Reason))
	binary.LittleEndian.PutUint16(b[101:103], m.SubCode)
	b[103] = m.PositionSide.SBEUint8()
	return buf, nil
}

// CancelRejected (template 117, blockLength 102 in schema v5; 101 in v4).
type CancelRejected struct {
	OrderHeader
	ReqRef       uint64
	ReqSession   uint32
	Reason       types.ReasonCode
	PositionSide types.PositionSide
}

func (m *CancelRejected) OETemplateID() uint16 { return TemplateCancelRejected }

// Encode serializes CancelRejected to SBE bytes.
func (m *CancelRejected) Encode() ([]byte, error) {
	buf := allocMessage(TemplateCancelRejected, SchemaIDApp, SchemaVersionApp, 102)
	b := buf[HeaderLength:]
	putOrderHeader(b, m.OrderHeader)
	binary.LittleEndian.PutUint64(b[87:95], m.ReqRef)
	binary.LittleEndian.PutUint32(b[95:99], m.ReqSession)
	binary.LittleEndian.PutUint16(b[99:101], uint16(m.Reason))
	b[101] = m.PositionSide.SBEUint8()
	return buf, nil
}

// EdgeReject (template 118, blockLength 28) + varString text.
type EdgeReject struct {
	RefTemplate uint16
	ReqRef      uint64
	ClOrdID     uint64
	OrderID     uint64
	Reason      types.ReasonCode
	Text        string
}

func (m *EdgeReject) OETemplateID() uint16 { return TemplateEdgeReject }

// Encode serializes EdgeReject to SBE bytes.
func (m *EdgeReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateEdgeReject, SchemaIDApp, SchemaVersionApp, 28)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint16(b[0:2], m.RefTemplate)
	binary.LittleEndian.PutUint64(b[2:10], m.ReqRef)
	binary.LittleEndian.PutUint64(b[10:18], m.ClOrdID)
	binary.LittleEndian.PutUint64(b[18:26], m.OrderID)
	binary.LittleEndian.PutUint16(b[26:28], uint16(m.Reason))
	return appendVarBytes(buf, []byte(m.Text))
}

// ReplayGap (template 119, blockLength 8).
type ReplayGap struct {
	Oldest uint64
}

func (m *ReplayGap) OETemplateID() uint16 { return TemplateReplayGap }

// Encode serializes ReplayGap to SBE bytes.
func (m *ReplayGap) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReplayGap, SchemaIDApp, SchemaVersionApp, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.Oldest)
	return buf, nil
}

// ReplayComplete (template 120, blockLength 16).
type ReplayComplete struct {
	Through uint64
	Latest  uint64
}

func (m *ReplayComplete) OETemplateID() uint16 { return TemplateReplayComplete }

// Encode serializes ReplayComplete to SBE bytes.
func (m *ReplayComplete) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReplayComplete, SchemaIDApp, SchemaVersionApp, 16)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.Through)
	binary.LittleEndian.PutUint64(b[8:16], m.Latest)
	return buf, nil
}

// SessionClosed (template 121, blockLength 38).
type SessionClosed struct {
	ReportHeader
	CloseReason uint8
	Cancelled   uint32
}

func (m *SessionClosed) OETemplateID() uint16 { return TemplateSessionClosed }

// Encode serializes SessionClosed to SBE bytes.
func (m *SessionClosed) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSessionClosed, SchemaIDApp, SchemaVersionApp, 38)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	b[33] = m.CloseReason
	binary.LittleEndian.PutUint32(b[34:38], m.Cancelled)
	return buf, nil
}

// AdlClose (template 122, blockLength 72 in schema v5; 71 in v4).
type AdlClose struct {
	ReportHeader
	Instrument   uint32
	Side         types.Side
	Lots         uint64
	Position     int64
	Cash         types.Int128
	AtMark       bool
	PositionSide types.PositionSide
}

func (m *AdlClose) OETemplateID() uint16 { return TemplateAdlClose }

// Encode serializes AdlClose to SBE bytes.
func (m *AdlClose) Encode() ([]byte, error) {
	buf := allocMessage(TemplateAdlClose, SchemaIDApp, SchemaVersionApp, 72)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint32(b[33:37], m.Instrument)
	b[37] = uint8(m.Side)
	binary.LittleEndian.PutUint64(b[38:46], m.Lots)
	binary.LittleEndian.PutUint64(b[46:54], uint64(m.Position))
	putQuanta128(b, 54, m.Cash)
	if m.AtMark {
		b[70] = 1
	}
	b[71] = m.PositionSide.SBEUint8()
	return buf, nil
}

// LiquidationStatus (template 123, blockLength 35).
type LiquidationStatus struct {
	ReportHeader
	State   uint8
	Outcome uint8
}

func (m *LiquidationStatus) OETemplateID() uint16 { return TemplateLiquidationStatus }

// Encode serializes LiquidationStatus to SBE bytes.
func (m *LiquidationStatus) Encode() ([]byte, error) {
	buf := allocMessage(TemplateLiquidationStatus, SchemaIDApp, SchemaVersionApp, 35)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	b[33] = m.State
	b[34] = m.Outcome
	return buf, nil
}

// OrderRunEnded (template 124, blockLength 8).
type OrderRunEnded struct {
	FeedSeq uint64
}

func (m *OrderRunEnded) OETemplateID() uint16 { return TemplateOrderRunEnded }

// Encode serializes OrderRunEnded to SBE bytes.
func (m *OrderRunEnded) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOrderRunEnded, SchemaIDApp, SchemaVersionApp, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.FeedSeq)
	return buf, nil
}

// TriggerAccepted (template 125, blockLength 120 in schema v5; 119 in v3/v4).
type TriggerAccepted struct {
	ReportHeader
	ReqRef     uint64
	ReqSession uint32
	TriggerID  uint64
	ClOrdID    uint64
	Instrument uint32
	Side       types.Side
	Qty        uint64
	Source     types.TriggerSource
	Op         types.TriggerOp
	Level      types.Uint128
	OrdType    types.OrdType
	Price      types.Uint128
	Tif        types.Tif
	ReduceOnly bool
	// OCO is a shared OCO group identifier across sibling trigger legs (0 if none).
	// Manually cancelling one leg does not cancel the other leg.
	OCO          uint64
	PositionSide types.PositionSide
}

func (m *TriggerAccepted) OETemplateID() uint16 { return TemplateTriggerAccepted }

// Encode serializes TriggerAccepted to SBE bytes.
func (m *TriggerAccepted) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTriggerAccepted, SchemaIDApp, SchemaVersionApp, 120)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.ReqRef)
	binary.LittleEndian.PutUint32(b[41:45], m.ReqSession)
	binary.LittleEndian.PutUint64(b[45:53], m.TriggerID)
	binary.LittleEndian.PutUint64(b[53:61], m.ClOrdID)
	binary.LittleEndian.PutUint32(b[61:65], m.Instrument)
	b[65] = uint8(m.Side)
	binary.LittleEndian.PutUint64(b[66:74], m.Qty)
	b[74] = uint8(m.Source)
	b[75] = uint8(m.Op)
	putTicks128(b, 76, m.Level)
	b[92] = uint8(m.OrdType)
	putTicks128(b, 93, m.Price)
	b[109] = uint8(m.Tif)
	if m.ReduceOnly {
		b[110] = 1
	}
	binary.LittleEndian.PutUint64(b[111:119], m.OCO)
	b[119] = m.PositionSide.SBEUint8()
	return buf, nil
}

// TriggerRejected (template 126, blockLength 54).
type TriggerRejected struct {
	ReportHeader
	ReqRef     uint64
	ReqSession uint32
	ClOrdID    uint64
	Reason     uint8
}

func (m *TriggerRejected) OETemplateID() uint16 { return TemplateTriggerRejected }

// Encode serializes TriggerRejected to SBE bytes.
func (m *TriggerRejected) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTriggerRejected, SchemaIDApp, SchemaVersionApp, 54)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.ReqRef)
	binary.LittleEndian.PutUint32(b[41:45], m.ReqSession)
	binary.LittleEndian.PutUint64(b[45:53], m.ClOrdID)
	b[53] = m.Reason
	return buf, nil
}

// TriggerFired (template 127, blockLength 57).
type TriggerFired struct {
	ReportHeader
	TriggerID uint64
	ClOrdID   uint64
	Qty       uint64
}

func (m *TriggerFired) OETemplateID() uint16 { return TemplateTriggerFired }

// Encode serializes TriggerFired to SBE bytes.
func (m *TriggerFired) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTriggerFired, SchemaIDApp, SchemaVersionApp, 57)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.TriggerID)
	binary.LittleEndian.PutUint64(b[41:49], m.ClOrdID)
	binary.LittleEndian.PutUint64(b[49:57], m.Qty)
	return buf, nil
}

// TriggerCancelled (template 128, blockLength 54).
type TriggerCancelled struct {
	ReportHeader
	ReqRef     uint64
	ReqSession uint32
	TriggerID  uint64
	Reason     uint8
}

func (m *TriggerCancelled) OETemplateID() uint16 { return TemplateTriggerCancelled }

// Encode serializes TriggerCancelled to SBE bytes.
func (m *TriggerCancelled) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTriggerCancelled, SchemaIDApp, SchemaVersionApp, 54)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.ReqRef)
	binary.LittleEndian.PutUint32(b[41:45], m.ReqSession)
	binary.LittleEndian.PutUint64(b[45:53], m.TriggerID)
	b[53] = m.Reason
	return buf, nil
}

// TriggerDeferred (template 129, blockLength 41).
type TriggerDeferred struct {
	ReportHeader
	TriggerID uint64
}

func (m *TriggerDeferred) OETemplateID() uint16 { return TemplateTriggerDeferred }

// Encode serializes TriggerDeferred to SBE bytes.
func (m *TriggerDeferred) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTriggerDeferred, SchemaIDApp, SchemaVersionApp, 41)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.TriggerID)
	return buf, nil
}

// MassCancelReport (template 130, blockLength 63).
type MassCancelReport struct {
	ReportHeader
	ReqRef            uint64
	ReqSession        uint32
	Scope             types.MassCancelScope
	Instrument        uint32
	Side              types.MassCancelSide
	Triggers          bool
	Outcome           types.MassCancelOutcome
	Orders            uint32
	TriggersCancelled uint32
	Reason            types.ReasonCode
}

func (m *MassCancelReport) OETemplateID() uint16 { return TemplateMassCancelReport }

// Encode serializes MassCancelReport to SBE bytes.
func (m *MassCancelReport) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMassCancelReport, SchemaIDApp, SchemaVersionApp, 63)
	b := buf[HeaderLength:]
	putReportHeader(b, m.ReportHeader)
	binary.LittleEndian.PutUint64(b[33:41], m.ReqRef)
	binary.LittleEndian.PutUint32(b[41:45], m.ReqSession)
	b[45] = uint8(m.Scope)
	binary.LittleEndian.PutUint32(b[46:50], m.Instrument)
	b[50] = uint8(m.Side)
	if m.Triggers {
		b[51] = 1
	}
	b[52] = uint8(m.Outcome)
	binary.LittleEndian.PutUint32(b[53:57], m.Orders)
	binary.LittleEndian.PutUint32(b[57:61], m.TriggersCancelled)
	binary.LittleEndian.PutUint16(b[61:63], uint16(m.Reason))
	return buf, nil
}

func decodePositionSideV5(hdr MessageHeader, b []byte, offset int) (types.PositionSide, error) {
	if hdr.Version < 5 || len(b) <= offset {
		return types.PositionSideNone, nil
	}
	ps, ok := types.PositionSideFromSBE(b[offset])
	if !ok {
		return "", fmt.Errorf("invalid sbe positionSide %d at offset %d", b[offset], offset)
	}
	return ps, nil
}

// DecodeOE decodes any SBE Order Entry message (schema 22617, templates 100..130).
func DecodeOE(src []byte) (OEMessage, error) {
	hdr, err := DecodeHeader(src)
	if err != nil {
		return nil, err
	}
	if hdr.SchemaID != SchemaIDApp {
		return nil, fmt.Errorf("%w: expected app schema %d, got %d", ErrUnexpectedHdr, SchemaIDApp, hdr.SchemaID)
	}

	switch hdr.TemplateID {
	case TemplateCredentials:
		_, b, off, err := validateRootBlock(src, SchemaIDApp, TemplateCredentials, 5)
		if err != nil {
			return nil, err
		}
		sec, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		return &Credentials{
			Account: binary.LittleEndian.Uint32(b[0:4]),
			Cod:     types.CodMode(b[4]),
			Secret:  string(sec),
		}, nil

	case TemplateNewOrder:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateNewOrder, 39)
		if err != nil {
			return nil, err
		}
		var execInst uint8
		if len(b) >= 40 {
			execInst = b[39]
		}
		var displayQty uint64
		if h.Version >= 6 && len(b) >= 48 {
			displayQty = binary.LittleEndian.Uint64(b[40:48])
		}
		return &NewOrder{
			ClOrdID:    binary.LittleEndian.Uint64(b[0:8]),
			Instrument: binary.LittleEndian.Uint32(b[8:12]),
			Side:       types.Side(b[12]),
			Qty:        binary.LittleEndian.Uint64(b[13:21]),
			OrdType:    types.OrdType(b[21]),
			Price:      getTicks128(b, 22),
			Tif:        types.Tif(b[38]),
			ExecInst:   execInst,
			DisplayQty: displayQty,
		}, nil

	case TemplateCancelOrder:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateCancelOrder, 17)
		if err != nil {
			return nil, err
		}
		return &CancelOrder{
			By:      types.CancelBy(b[0]),
			OrderID: binary.LittleEndian.Uint64(b[1:9]),
			ClOrdID: binary.LittleEndian.Uint64(b[9:17]),
		}, nil

	case TemplateReplaceOrder:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReplaceOrder, 41)
		if err != nil {
			return nil, err
		}
		return &ReplaceOrder{
			By:      types.CancelBy(b[0]),
			OrderID: binary.LittleEndian.Uint64(b[1:9]),
			ClOrdID: binary.LittleEndian.Uint64(b[9:17]),
			Price:   getTicks128(b, 17),
			Qty:     binary.LittleEndian.Uint64(b[33:41]),
		}, nil

	case TemplateReportReplayRequest:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReportReplayRequest, 8)
		if err != nil {
			return nil, err
		}
		return &ReportReplayRequest{From: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplatePlaceTrigger:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplatePlaceTrigger, 66)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 66)
		if err != nil {
			return nil, err
		}
		return &PlaceTrigger{
			ClOrdID:      binary.LittleEndian.Uint64(b[0:8]),
			Instrument:   binary.LittleEndian.Uint32(b[8:12]),
			Side:         types.Side(b[12]),
			Qty:          binary.LittleEndian.Uint64(b[13:21]),
			Source:       types.TriggerSource(b[21]),
			Op:           types.TriggerOp(b[22]),
			Level:        getTicks128(b, 23),
			OrdType:      types.OrdType(b[39]),
			Price:        getTicks128(b, 40),
			Tif:          types.Tif(b[56]),
			ReduceOnly:   b[57] != 0,
			OCO:          binary.LittleEndian.Uint64(b[58:66]),
			PositionSide: ps,
		}, nil

	case TemplateCancelTrigger:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateCancelTrigger, 8)
		if err != nil {
			return nil, err
		}
		return &CancelTrigger{ClOrdID: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplateMassCancel:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateMassCancel, 7)
		if err != nil {
			return nil, err
		}
		return &MassCancel{
			Scope:      types.MassCancelScope(b[0]),
			Instrument: binary.LittleEndian.Uint32(b[1:5]),
			Side:       types.MassCancelSide(b[5]),
			Triggers:   b[6] != 0,
		}, nil

	case TemplateSessionInfo:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateSessionInfo, 30)
		if err != nil {
			return nil, err
		}
		return &SessionInfo{
			Session:      binary.LittleEndian.Uint32(b[0:4]),
			Account:      binary.LittleEndian.Uint32(b[4:8]),
			Cod:          types.CodMode(b[8]),
			CashDecimals: binary.LittleEndian.Uint32(b[9:13]),
			XYZQuantum:   getDec128(b, 13),
		}, nil

	case TemplateOrderAccepted:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateOrderAccepted, 115)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 115)
		if err != nil {
			return nil, err
		}
		var displayQty uint64
		if h.Version >= 6 && len(b) >= 124 {
			displayQty = binary.LittleEndian.Uint64(b[116:124])
		}
		return &OrderAccepted{
			OrderHeader:  getOrderHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[87:95]),
			ReqSession:   binary.LittleEndian.Uint32(b[95:99]),
			Limit:        getTicks128(b, 99),
			PositionSide: ps,
			DisplayQty:   displayQty,
		}, nil

	case TemplateOrderRejected:
		h, b, off, err := validateRootBlock(src, SchemaIDApp, TemplateOrderRejected, 103)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 103)
		if err != nil {
			return nil, err
		}
		txt, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		return &OrderRejected{
			OrderHeader:  getOrderHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[87:95]),
			ReqSession:   binary.LittleEndian.Uint32(b[95:99]),
			Reason:       types.ReasonCode(binary.LittleEndian.Uint16(b[99:101])),
			SubCode:      binary.LittleEndian.Uint16(b[101:103]),
			PositionSide: ps,
			Text:         string(txt),
		}, nil

	case TemplateFill:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateFill, 136)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 136)
		if err != nil {
			return nil, err
		}
		return &Fill{
			OrderHeader:  getOrderHeader(b),
			TradeID:      binary.LittleEndian.Uint64(b[87:95]),
			Liquidity:    b[95],
			Price:        getTicks128(b, 96),
			Qty:          binary.LittleEndian.Uint64(b[112:120]),
			Fee:          getQuanta128(b, 120),
			PositionSide: ps,
		}, nil

	case TemplateOrderDone:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateOrderDone, 89)
		if err != nil {
			return nil, err
		}
		msg := &OrderDone{
			OrderHeader:  getOrderHeader(b),
			Terminal:     b[87],
			CancelReason: b[88],
		}
		if h.Version >= 5 {
			if len(b) >= 97 {
				msg.ReqRef = binary.LittleEndian.Uint64(b[89:97])
			}
			if len(b) >= 101 {
				msg.ReqSession = binary.LittleEndian.Uint32(b[97:101])
			}
			ps, err := decodePositionSideV5(h, b, 101)
			if err != nil {
				return nil, err
			}
			msg.PositionSide = ps
		}
		return msg, nil

	case TemplateOrderReplaced:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateOrderReplaced, 123)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 123)
		if err != nil {
			return nil, err
		}
		return &OrderReplaced{
			OrderHeader:  getOrderHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[87:95]),
			ReqSession:   binary.LittleEndian.Uint32(b[95:99]),
			Price:        getTicks128(b, 99),
			Qty:          binary.LittleEndian.Uint64(b[115:123]),
			PositionSide: ps,
		}, nil

	case TemplateReplaceRejected:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReplaceRejected, 103)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 103)
		if err != nil {
			return nil, err
		}
		return &ReplaceRejected{
			OrderHeader:  getOrderHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[87:95]),
			ReqSession:   binary.LittleEndian.Uint32(b[95:99]),
			Reason:       types.ReasonCode(binary.LittleEndian.Uint16(b[99:101])),
			SubCode:      binary.LittleEndian.Uint16(b[101:103]),
			PositionSide: ps,
		}, nil

	case TemplateCancelRejected:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateCancelRejected, 101)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 101)
		if err != nil {
			return nil, err
		}
		return &CancelRejected{
			OrderHeader:  getOrderHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[87:95]),
			ReqSession:   binary.LittleEndian.Uint32(b[95:99]),
			Reason:       types.ReasonCode(binary.LittleEndian.Uint16(b[99:101])),
			PositionSide: ps,
		}, nil

	case TemplateEdgeReject:
		_, b, off, err := validateRootBlock(src, SchemaIDApp, TemplateEdgeReject, 28)
		if err != nil {
			return nil, err
		}
		txt, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		return &EdgeReject{
			RefTemplate: binary.LittleEndian.Uint16(b[0:2]),
			ReqRef:      binary.LittleEndian.Uint64(b[2:10]),
			ClOrdID:     binary.LittleEndian.Uint64(b[10:18]),
			OrderID:     binary.LittleEndian.Uint64(b[18:26]),
			Reason:      types.ReasonCode(binary.LittleEndian.Uint16(b[26:28])),
			Text:        string(txt),
		}, nil

	case TemplateReplayGap:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReplayGap, 8)
		if err != nil {
			return nil, err
		}
		return &ReplayGap{Oldest: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplateReplayComplete:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReplayComplete, 16)
		if err != nil {
			return nil, err
		}
		return &ReplayComplete{
			Through: binary.LittleEndian.Uint64(b[0:8]),
			Latest:  binary.LittleEndian.Uint64(b[8:16]),
		}, nil

	case TemplateSessionClosed:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateSessionClosed, 38)
		if err != nil {
			return nil, err
		}
		return &SessionClosed{
			ReportHeader: getReportHeader(b),
			CloseReason:  b[33],
			Cancelled:    binary.LittleEndian.Uint32(b[34:38]),
		}, nil

	case TemplateAdlClose:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateAdlClose, 71)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 71)
		if err != nil {
			return nil, err
		}
		return &AdlClose{
			ReportHeader: getReportHeader(b),
			Instrument:   binary.LittleEndian.Uint32(b[33:37]),
			Side:         types.Side(b[37]),
			Lots:         binary.LittleEndian.Uint64(b[38:46]),
			Position:     int64(binary.LittleEndian.Uint64(b[46:54])),
			Cash:         getQuanta128(b, 54),
			AtMark:       b[70] != 0,
			PositionSide: ps,
		}, nil

	case TemplateLiquidationStatus:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateLiquidationStatus, 35)
		if err != nil {
			return nil, err
		}
		return &LiquidationStatus{
			ReportHeader: getReportHeader(b),
			State:        b[33],
			Outcome:      b[34],
		}, nil

	case TemplateOrderRunEnded:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateOrderRunEnded, 8)
		if err != nil {
			return nil, err
		}
		return &OrderRunEnded{FeedSeq: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplateTriggerAccepted:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTriggerAccepted, 119)
		if err != nil {
			return nil, err
		}
		ps, err := decodePositionSideV5(h, b, 119)
		if err != nil {
			return nil, err
		}
		return &TriggerAccepted{
			ReportHeader: getReportHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[33:41]),
			ReqSession:   binary.LittleEndian.Uint32(b[41:45]),
			TriggerID:    binary.LittleEndian.Uint64(b[45:53]),
			ClOrdID:      binary.LittleEndian.Uint64(b[53:61]),
			Instrument:   binary.LittleEndian.Uint32(b[61:65]),
			Side:         types.Side(b[65]),
			Qty:          binary.LittleEndian.Uint64(b[66:74]),
			Source:       types.TriggerSource(b[74]),
			Op:           types.TriggerOp(b[75]),
			Level:        getTicks128(b, 76),
			OrdType:      types.OrdType(b[92]),
			Price:        getTicks128(b, 93),
			Tif:          types.Tif(b[109]),
			ReduceOnly:   b[110] != 0,
			OCO:          binary.LittleEndian.Uint64(b[111:119]),
			PositionSide: ps,
		}, nil

	case TemplateTriggerRejected:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTriggerRejected, 54)
		if err != nil {
			return nil, err
		}
		return &TriggerRejected{
			ReportHeader: getReportHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[33:41]),
			ReqSession:   binary.LittleEndian.Uint32(b[41:45]),
			ClOrdID:      binary.LittleEndian.Uint64(b[45:53]),
			Reason:       b[53],
		}, nil

	case TemplateTriggerFired:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTriggerFired, 57)
		if err != nil {
			return nil, err
		}
		return &TriggerFired{
			ReportHeader: getReportHeader(b),
			TriggerID:    binary.LittleEndian.Uint64(b[33:41]),
			ClOrdID:      binary.LittleEndian.Uint64(b[41:49]),
			Qty:          binary.LittleEndian.Uint64(b[49:57]),
		}, nil

	case TemplateTriggerCancelled:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTriggerCancelled, 54)
		if err != nil {
			return nil, err
		}
		return &TriggerCancelled{
			ReportHeader: getReportHeader(b),
			ReqRef:       binary.LittleEndian.Uint64(b[33:41]),
			ReqSession:   binary.LittleEndian.Uint32(b[41:45]),
			TriggerID:    binary.LittleEndian.Uint64(b[45:53]),
			Reason:       b[53],
		}, nil

	case TemplateTriggerDeferred:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTriggerDeferred, 41)
		if err != nil {
			return nil, err
		}
		return &TriggerDeferred{
			ReportHeader: getReportHeader(b),
			TriggerID:    binary.LittleEndian.Uint64(b[33:41]),
		}, nil

	case TemplateMassCancelReport:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateMassCancelReport, 63)
		if err != nil {
			return nil, err
		}
		return &MassCancelReport{
			ReportHeader:      getReportHeader(b),
			ReqRef:            binary.LittleEndian.Uint64(b[33:41]),
			ReqSession:        binary.LittleEndian.Uint32(b[41:45]),
			Scope:             types.MassCancelScope(b[45]),
			Instrument:        binary.LittleEndian.Uint32(b[46:50]),
			Side:              types.MassCancelSide(b[50]),
			Triggers:          b[51] != 0,
			Outcome:           types.MassCancelOutcome(b[52]),
			Orders:            binary.LittleEndian.Uint32(b[53:57]),
			TriggersCancelled: binary.LittleEndian.Uint32(b[57:61]),
			Reason:            types.ReasonCode(binary.LittleEndian.Uint16(b[61:63])),
		}, nil

	default:
		return nil, fmt.Errorf("%w: oe template %d", ErrUnknownTemplate, hdr.TemplateID)
	}
}
