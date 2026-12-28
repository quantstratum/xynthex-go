// SPDX-License-Identifier: MIT

package sbe

import (
	"encoding/binary"
	"fmt"

	"github.com/quantstratum/xynthex-go/types"
)

// SBE-MD template IDs (Schema 22617, Version 6, IDs 1..25).
const (
	TemplateMdLogon              uint16 = 1
	TemplateMdLogonAck           uint16 = 2
	TemplateMdLogonReject        uint16 = 3
	TemplateSubscribe            uint16 = 4
	TemplateUnsubscribe          uint16 = 5
	TemplateSubscribeAck         uint16 = 6
	TemplateSubscribeReject      uint16 = 7
	TemplateInstrumentDefinition uint16 = 8
	TemplateInstrumentStatus     uint16 = 9
	TemplateBookSnapshot         uint16 = 10
	TemplateBookDelta            uint16 = 11
	TemplateTrade                uint16 = 12
	TemplateMark                 uint16 = 13
	TemplateFundingRate          uint16 = 14
	TemplateIndexValue           uint16 = 15
	TemplateOptionForward        uint16 = 16
	TemplateFixing               uint16 = 17
	TemplateSettlement           uint16 = 18
	TemplateRefSnapshot          uint16 = 19
	TemplateReleaseEnd           uint16 = 20
	TemplateHeartbeat            uint16 = 21
	TemplateRunStatus            uint16 = 22
	TemplateRunEnded             uint16 = 23
	TemplateDefinitionsEnd       uint16 = 24
	TemplateBookOrders           uint16 = 25
)

// MDMessage is implemented by all decoded SBE Market Data messages (templates 1..25).
type MDMessage interface {
	MDTemplateID() uint16
}

// MdLogon (template 1, blockLength 0) + varString token.
type MdLogon struct {
	Token string
}

func (m *MdLogon) MDTemplateID() uint16 { return TemplateMdLogon }

// Encode serializes MdLogon to SBE bytes.
func (m *MdLogon) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMdLogon, SchemaIDApp, SchemaVersionApp, 0)
	return appendVarBytes(buf, []byte(m.Token))
}

// MdLogonAck (template 2, blockLength 37).
type MdLogonAck struct {
	Feed               uint32
	ProtocolVersion    uint32
	HeartbeatMs        uint32
	SnapshotPartLevels uint32
	CashDecimals       uint32
	XYZQuantum         types.Dec128
}

func (m *MdLogonAck) MDTemplateID() uint16 { return TemplateMdLogonAck }

// Encode serializes MdLogonAck to SBE bytes.
func (m *MdLogonAck) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMdLogonAck, SchemaIDApp, SchemaVersionApp, 37)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.Feed)
	binary.LittleEndian.PutUint32(b[4:8], m.ProtocolVersion)
	binary.LittleEndian.PutUint32(b[8:12], m.HeartbeatMs)
	binary.LittleEndian.PutUint32(b[12:16], m.SnapshotPartLevels)
	binary.LittleEndian.PutUint32(b[16:20], m.CashDecimals)
	putDec128(b, 20, m.XYZQuantum)
	return buf, nil
}

// MdLogonReject (template 3, blockLength 2).
type MdLogonReject struct {
	Reason types.ReasonCode
}

func (m *MdLogonReject) MDTemplateID() uint16 { return TemplateMdLogonReject }

// Encode serializes MdLogonReject to SBE bytes.
func (m *MdLogonReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMdLogonReject, SchemaIDApp, SchemaVersionApp, 2)
	binary.LittleEndian.PutUint16(buf[HeaderLength:HeaderLength+2], uint16(m.Reason))
	return buf, nil
}

// Subscribe (template 4, blockLength 6 in schema v6; 5 in v5 and earlier) + group instruments (4B each).
type Subscribe struct {
	RequestID   uint32
	Scope       types.SubScope
	Orders      bool // sinceVersion 6: 1 requests BookOrders (25) queues after snapshots and deltas
	Instruments []uint32
}

func (m *Subscribe) MDTemplateID() uint16 { return TemplateSubscribe }

// Encode serializes Subscribe to SBE bytes (schema v6, blockLength 6).
func (m *Subscribe) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSubscribe, SchemaIDApp, SchemaVersionApp, 6)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.RequestID)
	b[4] = uint8(m.Scope)
	if m.Orders {
		b[5] = 1
	}
	var err error
	buf, err = appendGroupHeader(buf, 4, len(m.Instruments))
	if err != nil {
		return nil, err
	}
	var item [4]byte
	for _, id := range m.Instruments {
		binary.LittleEndian.PutUint32(item[:], id)
		buf = append(buf, item[:]...)
	}
	return buf, nil
}

// Unsubscribe (template 5, blockLength 5) + group instruments (4B each).
type Unsubscribe struct {
	RequestID   uint32
	Scope       types.SubScope
	Instruments []uint32
}

func (m *Unsubscribe) MDTemplateID() uint16 { return TemplateUnsubscribe }

// Encode serializes Unsubscribe to SBE bytes.
func (m *Unsubscribe) Encode() ([]byte, error) {
	buf := allocMessage(TemplateUnsubscribe, SchemaIDApp, SchemaVersionApp, 5)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.RequestID)
	b[4] = uint8(m.Scope)
	var err error
	buf, err = appendGroupHeader(buf, 4, len(m.Instruments))
	if err != nil {
		return nil, err
	}
	var item [4]byte
	for _, id := range m.Instruments {
		binary.LittleEndian.PutUint32(item[:], id)
		buf = append(buf, item[:]...)
	}
	return buf, nil
}

// SubscribeAck (template 6, blockLength 4).
type SubscribeAck struct {
	RequestID uint32
}

func (m *SubscribeAck) MDTemplateID() uint16 { return TemplateSubscribeAck }

// Encode serializes SubscribeAck to SBE bytes.
func (m *SubscribeAck) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSubscribeAck, SchemaIDApp, SchemaVersionApp, 4)
	binary.LittleEndian.PutUint32(buf[HeaderLength:HeaderLength+4], m.RequestID)
	return buf, nil
}

// SubscribeReject (template 7, blockLength 10).
type SubscribeReject struct {
	RequestID  uint32
	Reason     types.ReasonCode
	Instrument uint32
}

func (m *SubscribeReject) MDTemplateID() uint16 { return TemplateSubscribeReject }

// Encode serializes SubscribeReject to SBE bytes.
func (m *SubscribeReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSubscribeReject, SchemaIDApp, SchemaVersionApp, 10)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.RequestID)
	binary.LittleEndian.PutUint16(b[4:6], uint16(m.Reason))
	binary.LittleEndian.PutUint32(b[6:10], m.Instrument)
	return buf, nil
}

// InstrumentDefinition (template 8, blockLength 199).
type InstrumentDefinition struct {
	FeedSeq      uint64
	ReleaseT     uint64
	DefSeq       uint64
	EventT       uint64
	Instrument   uint32
	Symbol       string
	Kind         types.InstrumentKind
	Underlying   string
	Quote        string
	Settlement   string
	ContractSize types.Dec128
	Tick         types.Dec128
	Lot          types.Dec128
	MinQty       uint64
	MaxQty       uint64
	FeeSchedule  uint32
	Expiry       uint64
	ListingTime  uint64
	Strike       types.Dec128
	PutCall      types.PutCall
	Status       types.InstrumentStatus
}

func (m *InstrumentDefinition) MDTemplateID() uint16 { return TemplateInstrumentDefinition }

// Encode serializes InstrumentDefinition to SBE bytes.
func (m *InstrumentDefinition) Encode() ([]byte, error) {
	buf := allocMessage(TemplateInstrumentDefinition, SchemaIDApp, SchemaVersionApp, 199)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.DefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	binary.LittleEndian.PutUint32(b[32:36], m.Instrument)
	putFixedASCII(b, 36, 32, m.Symbol)
	b[68] = uint8(m.Kind)
	putFixedASCII(b, 69, 8, m.Underlying)
	putFixedASCII(b, 77, 8, m.Quote)
	putFixedASCII(b, 85, 8, m.Settlement)
	putDec128(b, 93, m.ContractSize)
	putDec128(b, 110, m.Tick)
	putDec128(b, 127, m.Lot)
	binary.LittleEndian.PutUint64(b[144:152], m.MinQty)
	binary.LittleEndian.PutUint64(b[152:160], m.MaxQty)
	binary.LittleEndian.PutUint32(b[160:164], m.FeeSchedule)
	binary.LittleEndian.PutUint64(b[164:172], m.Expiry)
	binary.LittleEndian.PutUint64(b[172:180], m.ListingTime)
	putDec128(b, 180, m.Strike)
	b[197] = uint8(m.PutCall)
	b[198] = uint8(m.Status)
	return buf, nil
}

// InstrumentStatus (template 9, blockLength 37).
type InstrumentStatus struct {
	FeedSeq    uint64
	ReleaseT   uint64
	DefSeq     uint64
	EventT     uint64
	Instrument uint32
	Status     types.InstrumentStatus
}

func (m *InstrumentStatus) MDTemplateID() uint16 { return TemplateInstrumentStatus }

// Encode serializes InstrumentStatus to SBE bytes.
func (m *InstrumentStatus) Encode() ([]byte, error) {
	buf := allocMessage(TemplateInstrumentStatus, SchemaIDApp, SchemaVersionApp, 37)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.DefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	binary.LittleEndian.PutUint32(b[32:36], m.Instrument)
	b[36] = uint8(m.Status)
	return buf, nil
}

// BookLevel is one repeating-group entry (25B) in BookSnapshot or BookDelta.
type BookLevel struct {
	Side  types.Side
	Price types.Uint128
	Qty   uint64
}

// BookSnapshot (template 10, blockLength 33) + group levels (25B each).
type BookSnapshot struct {
	FeedSeq    uint64
	ReleaseT   uint64
	Instrument uint32
	InstSeq    uint64
	Part       uint32
	LastPart   bool
	Levels     []BookLevel
}

func (m *BookSnapshot) MDTemplateID() uint16 { return TemplateBookSnapshot }

// Encode serializes BookSnapshot to SBE bytes.
func (m *BookSnapshot) Encode() ([]byte, error) {
	return encodeBook(TemplateBookSnapshot, m.FeedSeq, m.ReleaseT, m.Instrument, m.InstSeq, m.Part, m.LastPart, m.Levels)
}

// BookDelta (template 11, blockLength 33) + group levels (25B each).
type BookDelta struct {
	FeedSeq    uint64
	ReleaseT   uint64
	Instrument uint32
	InstSeq    uint64
	Part       uint32
	LastPart   bool
	Levels     []BookLevel
}

func (m *BookDelta) MDTemplateID() uint16 { return TemplateBookDelta }

// Encode serializes BookDelta to SBE bytes.
func (m *BookDelta) Encode() ([]byte, error) {
	return encodeBook(TemplateBookDelta, m.FeedSeq, m.ReleaseT, m.Instrument, m.InstSeq, m.Part, m.LastPart, m.Levels)
}

func encodeBook(templateID uint16, feedSeq, releaseT uint64, inst uint32, instSeq uint64, part uint32, lastPart bool, levels []BookLevel) ([]byte, error) {
	buf := allocMessage(templateID, SchemaIDApp, SchemaVersionApp, 33)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], feedSeq)
	binary.LittleEndian.PutUint64(b[8:16], releaseT)
	binary.LittleEndian.PutUint32(b[16:20], inst)
	binary.LittleEndian.PutUint64(b[20:28], instSeq)
	binary.LittleEndian.PutUint32(b[28:32], part)
	if lastPart {
		b[32] = 1
	}
	var err error
	buf, err = appendGroupHeader(buf, 25, len(levels))
	if err != nil {
		return nil, err
	}
	var entry [25]byte
	for _, lv := range levels {
		entry[0] = uint8(lv.Side)
		putTicks128(entry[:], 1, lv.Price)
		binary.LittleEndian.PutUint64(entry[17:25], lv.Qty)
		buf = append(buf, entry[:]...)
	}
	return buf, nil
}

// Trade (template 12, blockLength 69).
type Trade struct {
	FeedSeq    uint64
	ReleaseT   uint64
	Instrument uint32
	InstSeq    uint64
	EventT     uint64
	TradeID    uint64
	Price      types.Uint128
	Qty        uint64
	TakerSide  types.Side
}

func (m *Trade) MDTemplateID() uint16 { return TemplateTrade }

// Encode serializes Trade to SBE bytes.
func (m *Trade) Encode() ([]byte, error) {
	buf := allocMessage(TemplateTrade, SchemaIDApp, SchemaVersionApp, 69)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint32(b[16:20], m.Instrument)
	binary.LittleEndian.PutUint64(b[20:28], m.InstSeq)
	binary.LittleEndian.PutUint64(b[28:36], m.EventT)
	binary.LittleEndian.PutUint64(b[36:44], m.TradeID)
	putTicks128(b, 44, m.Price)
	binary.LittleEndian.PutUint64(b[60:68], m.Qty)
	b[68] = uint8(m.TakerSide)
	return buf, nil
}

// Mark (template 13, blockLength 62).
type Mark struct {
	FeedSeq         uint64
	ReleaseT        uint64
	Instrument      uint32
	InstSeq         uint64
	EventT          uint64
	Value           types.Dec128
	HasOpenInterest bool
	OpenInterest    uint64
}

func (m *Mark) MDTemplateID() uint16 { return TemplateMark }

// Encode serializes Mark to SBE bytes.
func (m *Mark) Encode() ([]byte, error) {
	buf := allocMessage(TemplateMark, SchemaIDApp, SchemaVersionApp, 62)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint32(b[16:20], m.Instrument)
	binary.LittleEndian.PutUint64(b[20:28], m.InstSeq)
	binary.LittleEndian.PutUint64(b[28:36], m.EventT)
	putDec128(b, 36, m.Value)
	if m.HasOpenInterest {
		b[53] = 1
	}
	binary.LittleEndian.PutUint64(b[54:62], m.OpenInterest)
	return buf, nil
}

// FundingRate (template 14, blockLength 104).
type FundingRate struct {
	FeedSeq    uint64
	ReleaseT   uint64
	Instrument uint32
	InstSeq    uint64
	EventT     uint64
	Rate       types.Dec128
	Premium    types.Dec128
	Interest   types.Dec128
	Mark       types.Dec128
}

func (m *FundingRate) MDTemplateID() uint16 { return TemplateFundingRate }

// Encode serializes FundingRate to SBE bytes.
func (m *FundingRate) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFundingRate, SchemaIDApp, SchemaVersionApp, 104)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint32(b[16:20], m.Instrument)
	binary.LittleEndian.PutUint64(b[20:28], m.InstSeq)
	binary.LittleEndian.PutUint64(b[28:36], m.EventT)
	putDec128(b, 36, m.Rate)
	putDec128(b, 53, m.Premium)
	putDec128(b, 70, m.Interest)
	putDec128(b, 87, m.Mark)
	return buf, nil
}

// IndexValue (template 15, blockLength 50).
type IndexValue struct {
	FeedSeq  uint64
	ReleaseT uint64
	RefSeq   uint64
	EventT   uint64
	Value    types.Dec128
	Stale    bool
}

func (m *IndexValue) MDTemplateID() uint16 { return TemplateIndexValue }

// Encode serializes IndexValue to SBE bytes.
func (m *IndexValue) Encode() ([]byte, error) {
	buf := allocMessage(TemplateIndexValue, SchemaIDApp, SchemaVersionApp, 50)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.RefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	putDec128(b, 32, m.Value)
	if m.Stale {
		b[49] = 1
	}
	return buf, nil
}

// OptionForward (template 16, blockLength 57).
type OptionForward struct {
	FeedSeq  uint64
	ReleaseT uint64
	RefSeq   uint64
	EventT   uint64
	Expiry   uint64
	Value    types.Dec128
}

func (m *OptionForward) MDTemplateID() uint16 { return TemplateOptionForward }

// Encode serializes OptionForward to SBE bytes.
func (m *OptionForward) Encode() ([]byte, error) {
	buf := allocMessage(TemplateOptionForward, SchemaIDApp, SchemaVersionApp, 57)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.RefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	binary.LittleEndian.PutUint64(b[32:40], m.Expiry)
	putDec128(b, 40, m.Value)
	return buf, nil
}

// Fixing (template 17, blockLength 65).
type Fixing struct {
	FeedSeq  uint64
	ReleaseT uint64
	RefSeq   uint64
	EventT   uint64
	Expiry   uint64
	K        uint64
	Value    types.Dec128
}

func (m *Fixing) MDTemplateID() uint16 { return TemplateFixing }

// Encode serializes Fixing to SBE bytes.
func (m *Fixing) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFixing, SchemaIDApp, SchemaVersionApp, 65)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.RefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	binary.LittleEndian.PutUint64(b[32:40], m.Expiry)
	binary.LittleEndian.PutUint64(b[40:48], m.K)
	putDec128(b, 48, m.Value)
	return buf, nil
}

// Settlement (template 18, blockLength 57).
type Settlement struct {
	FeedSeq  uint64
	ReleaseT uint64
	RefSeq   uint64
	EventT   uint64
	Expiry   uint64
	Price    types.Dec128
}

func (m *Settlement) MDTemplateID() uint16 { return TemplateSettlement }

// Encode serializes Settlement to SBE bytes.
func (m *Settlement) Encode() ([]byte, error) {
	buf := allocMessage(TemplateSettlement, SchemaIDApp, SchemaVersionApp, 57)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.RefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.EventT)
	binary.LittleEndian.PutUint64(b[32:40], m.Expiry)
	putDec128(b, 40, m.Price)
	return buf, nil
}

// RefForwardEntry is one entry (33B) in RefSnapshot.Forwards.
type RefForwardEntry struct {
	Expiry uint64
	EventT uint64
	Value  types.Dec128
}

// RefFixingEntry is one entry (33B) in RefSnapshot.Fixings.
type RefFixingEntry struct {
	Expiry uint64
	K      uint64
	Value  types.Dec128
}

// RefSnapshot (template 19, blockLength 51) + groups forwards (33B) & fixings (33B).
type RefSnapshot struct {
	FeedSeq     uint64
	ReleaseT    uint64
	RefSeq      uint64
	IndexEventT uint64
	IndexValue  types.Dec128
	IndexStale  bool
	HasIndex    bool
	Forwards    []RefForwardEntry
	Fixings     []RefFixingEntry
}

func (m *RefSnapshot) MDTemplateID() uint16 { return TemplateRefSnapshot }

// Encode serializes RefSnapshot to SBE bytes.
func (m *RefSnapshot) Encode() ([]byte, error) {
	buf := allocMessage(TemplateRefSnapshot, SchemaIDApp, SchemaVersionApp, 51)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint64(b[16:24], m.RefSeq)
	binary.LittleEndian.PutUint64(b[24:32], m.IndexEventT)
	putDec128(b, 32, m.IndexValue)
	if m.IndexStale {
		b[49] = 1
	}
	if m.HasIndex {
		b[50] = 1
	}
	var err error
	buf, err = appendGroupHeader(buf, 33, len(m.Forwards))
	if err != nil {
		return nil, err
	}
	var fwd [33]byte
	for _, f := range m.Forwards {
		binary.LittleEndian.PutUint64(fwd[0:8], f.Expiry)
		binary.LittleEndian.PutUint64(fwd[8:16], f.EventT)
		putDec128(fwd[:], 16, f.Value)
		buf = append(buf, fwd[:]...)
	}
	buf, err = appendGroupHeader(buf, 33, len(m.Fixings))
	if err != nil {
		return nil, err
	}
	var fix [33]byte
	for _, fx := range m.Fixings {
		binary.LittleEndian.PutUint64(fix[0:8], fx.Expiry)
		binary.LittleEndian.PutUint64(fix[8:16], fx.K)
		putDec128(fix[:], 16, fx.Value)
		buf = append(buf, fix[:]...)
	}
	return buf, nil
}

// ReleaseEnd (template 20, blockLength 16).
type ReleaseEnd struct {
	FeedSeq  uint64
	ReleaseT uint64
}

func (m *ReleaseEnd) MDTemplateID() uint16 { return TemplateReleaseEnd }

// Encode serializes ReleaseEnd to SBE bytes.
func (m *ReleaseEnd) Encode() ([]byte, error) {
	buf := allocMessage(TemplateReleaseEnd, SchemaIDApp, SchemaVersionApp, 16)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	return buf, nil
}

// Heartbeat (template 21, blockLength 16).
type Heartbeat struct {
	FeedSeq  uint64
	ReleaseT uint64
}

func (m *Heartbeat) MDTemplateID() uint16 { return TemplateHeartbeat }

// Encode serializes Heartbeat to SBE bytes.
func (m *Heartbeat) Encode() ([]byte, error) {
	buf := allocMessage(TemplateHeartbeat, SchemaIDApp, SchemaVersionApp, 16)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	return buf, nil
}

// RunStatus (template 22, blockLength 34).
type RunStatus struct {
	K         types.Dec128
	LagNs     uint64
	LateCount uint64
	Sealed    bool
}

func (m *RunStatus) MDTemplateID() uint16 { return TemplateRunStatus }

// Encode serializes RunStatus to SBE bytes.
func (m *RunStatus) Encode() ([]byte, error) {
	buf := allocMessage(TemplateRunStatus, SchemaIDApp, SchemaVersionApp, 34)
	b := buf[HeaderLength:]
	putDec128(b, 0, m.K)
	binary.LittleEndian.PutUint64(b[17:25], m.LagNs)
	binary.LittleEndian.PutUint64(b[25:33], m.LateCount)
	if m.Sealed {
		b[33] = 1
	}
	return buf, nil
}

// RunEnded (template 23, blockLength 8).
type RunEnded struct {
	FeedSeq uint64
}

func (m *RunEnded) MDTemplateID() uint16 { return TemplateRunEnded }

// Encode serializes RunEnded to SBE bytes.
func (m *RunEnded) Encode() ([]byte, error) {
	buf := allocMessage(TemplateRunEnded, SchemaIDApp, SchemaVersionApp, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.FeedSeq)
	return buf, nil
}

// DefinitionsEnd (template 24, blockLength 12).
type DefinitionsEnd struct {
	RequestID uint32
	DefSeq    uint64
}

func (m *DefinitionsEnd) MDTemplateID() uint16 { return TemplateDefinitionsEnd }

// Encode serializes DefinitionsEnd to SBE bytes.
func (m *DefinitionsEnd) Encode() ([]byte, error) {
	buf := allocMessage(TemplateDefinitionsEnd, SchemaIDApp, SchemaVersionApp, 12)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint32(b[0:4], m.RequestID)
	binary.LittleEndian.PutUint64(b[4:12], m.DefSeq)
	return buf, nil
}

// BookOrder is one repeating-group entry (33B) in BookOrders (template 25).
type BookOrder struct {
	Side    types.Side
	Price   types.Uint128
	OrderID uint64
	Qty     uint64
}

// BookOrders (template 25, blockLength 33, sinceVersion 6) + group orders (33B each).
type BookOrders struct {
	FeedSeq    uint64
	ReleaseT   uint64
	Instrument uint32
	InstSeq    uint64
	Part       uint32
	LastPart   bool
	Orders     []BookOrder
}

func (m *BookOrders) MDTemplateID() uint16 { return TemplateBookOrders }

// Encode serializes BookOrders to SBE bytes.
func (m *BookOrders) Encode() ([]byte, error) {
	buf := allocMessage(TemplateBookOrders, SchemaIDApp, SchemaVersionApp, 33)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FeedSeq)
	binary.LittleEndian.PutUint64(b[8:16], m.ReleaseT)
	binary.LittleEndian.PutUint32(b[16:20], m.Instrument)
	binary.LittleEndian.PutUint64(b[20:28], m.InstSeq)
	binary.LittleEndian.PutUint32(b[28:32], m.Part)
	if m.LastPart {
		b[32] = 1
	}
	var err error
	buf, err = appendGroupHeader(buf, 33, len(m.Orders))
	if err != nil {
		return nil, err
	}
	var entry [33]byte
	for _, ord := range m.Orders {
		entry[0] = uint8(ord.Side)
		putTicks128(entry[:], 1, ord.Price)
		binary.LittleEndian.PutUint64(entry[17:25], ord.OrderID)
		binary.LittleEndian.PutUint64(entry[25:33], ord.Qty)
		buf = append(buf, entry[:]...)
	}
	return buf, nil
}

// DecodeMD decodes any SBE Market Data message (schema 22617, templates 1..25).
func DecodeMD(src []byte) (MDMessage, error) {
	hdr, err := DecodeHeader(src)
	if err != nil {
		return nil, err
	}
	if hdr.SchemaID != SchemaIDApp {
		return nil, fmt.Errorf("%w: expected app schema %d, got %d", ErrUnexpectedHdr, SchemaIDApp, hdr.SchemaID)
	}

	switch hdr.TemplateID {
	case TemplateMdLogon:
		_, _, off, err := validateRootBlock(src, SchemaIDApp, TemplateMdLogon, 0)
		if err != nil {
			return nil, err
		}
		tok, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		return &MdLogon{Token: string(tok)}, nil

	case TemplateMdLogonAck:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateMdLogonAck, 37)
		if err != nil {
			return nil, err
		}
		return &MdLogonAck{
			Feed:               binary.LittleEndian.Uint32(b[0:4]),
			ProtocolVersion:    binary.LittleEndian.Uint32(b[4:8]),
			HeartbeatMs:        binary.LittleEndian.Uint32(b[8:12]),
			SnapshotPartLevels: binary.LittleEndian.Uint32(b[12:16]),
			CashDecimals:       binary.LittleEndian.Uint32(b[16:20]),
			XYZQuantum:         getDec128(b, 20),
		}, nil

	case TemplateMdLogonReject:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateMdLogonReject, 2)
		if err != nil {
			return nil, err
		}
		return &MdLogonReject{Reason: types.ReasonCode(binary.LittleEndian.Uint16(b[0:2]))}, nil

	case TemplateSubscribe, TemplateUnsubscribe:
		h, b, off, err := validateRootBlock(src, SchemaIDApp, hdr.TemplateID, 5)
		if err != nil {
			return nil, err
		}
		reqID := binary.LittleEndian.Uint32(b[0:4])
		scope := types.SubScope(b[4])
		orders := false
		if hdr.TemplateID == TemplateSubscribe && h.Version >= 6 && len(b) >= 6 {
			orders = b[5] != 0
		}
		blkLen, count, pos, err := readGroupHeader(src, off)
		if err != nil {
			return nil, err
		}
		if blkLen < 4 {
			return nil, ErrBufferTooShort
		}
		insts := make([]uint32, 0, count)
		for i := 0; i < count; i++ {
			if pos+blkLen > len(src) {
				return nil, ErrBufferTooShort
			}
			insts = append(insts, binary.LittleEndian.Uint32(src[pos:pos+4]))
			pos += blkLen
		}
		if hdr.TemplateID == TemplateSubscribe {
			return &Subscribe{RequestID: reqID, Scope: scope, Orders: orders, Instruments: insts}, nil
		}
		return &Unsubscribe{RequestID: reqID, Scope: scope, Instruments: insts}, nil

	case TemplateSubscribeAck:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateSubscribeAck, 4)
		if err != nil {
			return nil, err
		}
		return &SubscribeAck{RequestID: binary.LittleEndian.Uint32(b[0:4])}, nil

	case TemplateSubscribeReject:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateSubscribeReject, 10)
		if err != nil {
			return nil, err
		}
		return &SubscribeReject{
			RequestID:  binary.LittleEndian.Uint32(b[0:4]),
			Reason:     types.ReasonCode(binary.LittleEndian.Uint16(b[4:6])),
			Instrument: binary.LittleEndian.Uint32(b[6:10]),
		}, nil

	case TemplateInstrumentDefinition:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateInstrumentDefinition, 199)
		if err != nil {
			return nil, err
		}
		return &InstrumentDefinition{
			FeedSeq:      binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:     binary.LittleEndian.Uint64(b[8:16]),
			DefSeq:       binary.LittleEndian.Uint64(b[16:24]),
			EventT:       binary.LittleEndian.Uint64(b[24:32]),
			Instrument:   binary.LittleEndian.Uint32(b[32:36]),
			Symbol:       getFixedASCII(b, 36, 32),
			Kind:         types.InstrumentKind(b[68]),
			Underlying:   getFixedASCII(b, 69, 8),
			Quote:        getFixedASCII(b, 77, 8),
			Settlement:   getFixedASCII(b, 85, 8),
			ContractSize: getDec128(b, 93),
			Tick:         getDec128(b, 110),
			Lot:          getDec128(b, 127),
			MinQty:       binary.LittleEndian.Uint64(b[144:152]),
			MaxQty:       binary.LittleEndian.Uint64(b[152:160]),
			FeeSchedule:  binary.LittleEndian.Uint32(b[160:164]),
			Expiry:       binary.LittleEndian.Uint64(b[164:172]),
			ListingTime:  binary.LittleEndian.Uint64(b[172:180]),
			Strike:       getDec128(b, 180),
			PutCall:      types.PutCall(b[197]),
			Status:       types.InstrumentStatus(b[198]),
		}, nil

	case TemplateInstrumentStatus:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateInstrumentStatus, 37)
		if err != nil {
			return nil, err
		}
		return &InstrumentStatus{
			FeedSeq:    binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:   binary.LittleEndian.Uint64(b[8:16]),
			DefSeq:     binary.LittleEndian.Uint64(b[16:24]),
			EventT:     binary.LittleEndian.Uint64(b[24:32]),
			Instrument: binary.LittleEndian.Uint32(b[32:36]),
			Status:     types.InstrumentStatus(b[36]),
		}, nil

	case TemplateBookSnapshot, TemplateBookDelta:
		_, b, off, err := validateRootBlock(src, SchemaIDApp, hdr.TemplateID, 33)
		if err != nil {
			return nil, err
		}
		feedSeq := binary.LittleEndian.Uint64(b[0:8])
		releaseT := binary.LittleEndian.Uint64(b[8:16])
		inst := binary.LittleEndian.Uint32(b[16:20])
		instSeq := binary.LittleEndian.Uint64(b[20:28])
		part := binary.LittleEndian.Uint32(b[28:32])
		lastPart := b[32] != 0
		blkLen, count, pos, err := readGroupHeader(src, off)
		if err != nil {
			return nil, err
		}
		if blkLen < 25 {
			return nil, ErrBufferTooShort
		}
		levels := make([]BookLevel, 0, count)
		for i := 0; i < count; i++ {
			if pos+blkLen > len(src) {
				return nil, ErrBufferTooShort
			}
			eb := src[pos : pos+blkLen]
			levels = append(levels, BookLevel{
				Side:  types.Side(eb[0]),
				Price: getTicks128(eb, 1),
				Qty:   binary.LittleEndian.Uint64(eb[17:25]),
			})
			pos += blkLen
		}
		if hdr.TemplateID == TemplateBookSnapshot {
			return &BookSnapshot{
				FeedSeq: feedSeq, ReleaseT: releaseT, Instrument: inst,
				InstSeq: instSeq, Part: part, LastPart: lastPart, Levels: levels,
			}, nil
		}
		return &BookDelta{
			FeedSeq: feedSeq, ReleaseT: releaseT, Instrument: inst,
			InstSeq: instSeq, Part: part, LastPart: lastPart, Levels: levels,
		}, nil

	case TemplateTrade:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateTrade, 69)
		if err != nil {
			return nil, err
		}
		return &Trade{
			FeedSeq:    binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:   binary.LittleEndian.Uint64(b[8:16]),
			Instrument: binary.LittleEndian.Uint32(b[16:20]),
			InstSeq:    binary.LittleEndian.Uint64(b[20:28]),
			EventT:     binary.LittleEndian.Uint64(b[28:36]),
			TradeID:    binary.LittleEndian.Uint64(b[36:44]),
			Price:      getTicks128(b, 44),
			Qty:        binary.LittleEndian.Uint64(b[60:68]),
			TakerSide:  types.Side(b[68]),
		}, nil

	case TemplateMark:
		h, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateMark, 53)
		if err != nil {
			return nil, err
		}
		m := &Mark{
			FeedSeq:    binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:   binary.LittleEndian.Uint64(b[8:16]),
			Instrument: binary.LittleEndian.Uint32(b[16:20]),
			InstSeq:    binary.LittleEndian.Uint64(b[20:28]),
			EventT:     binary.LittleEndian.Uint64(b[28:36]),
			Value:      getDec128(b, 36),
		}
		if h.BlockLength >= 62 {
			m.HasOpenInterest = b[53] != 0
			m.OpenInterest = binary.LittleEndian.Uint64(b[54:62])
		}
		return m, nil

	case TemplateFundingRate:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateFundingRate, 104)
		if err != nil {
			return nil, err
		}
		return &FundingRate{
			FeedSeq:    binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:   binary.LittleEndian.Uint64(b[8:16]),
			Instrument: binary.LittleEndian.Uint32(b[16:20]),
			InstSeq:    binary.LittleEndian.Uint64(b[20:28]),
			EventT:     binary.LittleEndian.Uint64(b[28:36]),
			Rate:       getDec128(b, 36),
			Premium:    getDec128(b, 53),
			Interest:   getDec128(b, 70),
			Mark:       getDec128(b, 87),
		}, nil

	case TemplateIndexValue:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateIndexValue, 50)
		if err != nil {
			return nil, err
		}
		return &IndexValue{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
			RefSeq:   binary.LittleEndian.Uint64(b[16:24]),
			EventT:   binary.LittleEndian.Uint64(b[24:32]),
			Value:    getDec128(b, 32),
			Stale:    b[49] != 0,
		}, nil

	case TemplateOptionForward:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateOptionForward, 57)
		if err != nil {
			return nil, err
		}
		return &OptionForward{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
			RefSeq:   binary.LittleEndian.Uint64(b[16:24]),
			EventT:   binary.LittleEndian.Uint64(b[24:32]),
			Expiry:   binary.LittleEndian.Uint64(b[32:40]),
			Value:    getDec128(b, 40),
		}, nil

	case TemplateFixing:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateFixing, 65)
		if err != nil {
			return nil, err
		}
		return &Fixing{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
			RefSeq:   binary.LittleEndian.Uint64(b[16:24]),
			EventT:   binary.LittleEndian.Uint64(b[24:32]),
			Expiry:   binary.LittleEndian.Uint64(b[32:40]),
			K:        binary.LittleEndian.Uint64(b[40:48]),
			Value:    getDec128(b, 48),
		}, nil

	case TemplateSettlement:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateSettlement, 57)
		if err != nil {
			return nil, err
		}
		return &Settlement{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
			RefSeq:   binary.LittleEndian.Uint64(b[16:24]),
			EventT:   binary.LittleEndian.Uint64(b[24:32]),
			Expiry:   binary.LittleEndian.Uint64(b[32:40]),
			Price:    getDec128(b, 40),
		}, nil

	case TemplateRefSnapshot:
		_, b, off, err := validateRootBlock(src, SchemaIDApp, TemplateRefSnapshot, 51)
		if err != nil {
			return nil, err
		}
		snap := &RefSnapshot{
			FeedSeq:     binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT:    binary.LittleEndian.Uint64(b[8:16]),
			RefSeq:      binary.LittleEndian.Uint64(b[16:24]),
			IndexEventT: binary.LittleEndian.Uint64(b[24:32]),
			IndexValue:  getDec128(b, 32),
			IndexStale:  b[49] != 0,
			HasIndex:    b[50] != 0,
		}
		blkLen, count, pos, err := readGroupHeader(src, off)
		if err != nil {
			return nil, err
		}
		if blkLen < 33 {
			return nil, ErrBufferTooShort
		}
		snap.Forwards = make([]RefForwardEntry, 0, count)
		for i := 0; i < count; i++ {
			if pos+blkLen > len(src) {
				return nil, ErrBufferTooShort
			}
			eb := src[pos : pos+blkLen]
			snap.Forwards = append(snap.Forwards, RefForwardEntry{
				Expiry: binary.LittleEndian.Uint64(eb[0:8]),
				EventT: binary.LittleEndian.Uint64(eb[8:16]),
				Value:  getDec128(eb, 16),
			})
			pos += blkLen
		}
		blkLen, count, pos, err = readGroupHeader(src, pos)
		if err != nil {
			return nil, err
		}
		if blkLen < 33 {
			return nil, ErrBufferTooShort
		}
		snap.Fixings = make([]RefFixingEntry, 0, count)
		for i := 0; i < count; i++ {
			if pos+blkLen > len(src) {
				return nil, ErrBufferTooShort
			}
			eb := src[pos : pos+blkLen]
			snap.Fixings = append(snap.Fixings, RefFixingEntry{
				Expiry: binary.LittleEndian.Uint64(eb[0:8]),
				K:      binary.LittleEndian.Uint64(eb[8:16]),
				Value:  getDec128(eb, 16),
			})
			pos += blkLen
		}
		return snap, nil

	case TemplateReleaseEnd:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateReleaseEnd, 16)
		if err != nil {
			return nil, err
		}
		return &ReleaseEnd{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
		}, nil

	case TemplateHeartbeat:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateHeartbeat, 16)
		if err != nil {
			return nil, err
		}
		return &Heartbeat{
			FeedSeq:  binary.LittleEndian.Uint64(b[0:8]),
			ReleaseT: binary.LittleEndian.Uint64(b[8:16]),
		}, nil

	case TemplateRunStatus:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateRunStatus, 34)
		if err != nil {
			return nil, err
		}
		return &RunStatus{
			K:         getDec128(b, 0),
			LagNs:     binary.LittleEndian.Uint64(b[17:25]),
			LateCount: binary.LittleEndian.Uint64(b[25:33]),
			Sealed:    b[33] != 0,
		}, nil

	case TemplateRunEnded:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateRunEnded, 8)
		if err != nil {
			return nil, err
		}
		return &RunEnded{FeedSeq: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplateDefinitionsEnd:
		_, b, _, err := validateRootBlock(src, SchemaIDApp, TemplateDefinitionsEnd, 12)
		if err != nil {
			return nil, err
		}
		return &DefinitionsEnd{
			RequestID: binary.LittleEndian.Uint32(b[0:4]),
			DefSeq:    binary.LittleEndian.Uint64(b[4:12]),
		}, nil

	case TemplateBookOrders:
		_, b, off, err := validateRootBlock(src, SchemaIDApp, TemplateBookOrders, 33)
		if err != nil {
			return nil, err
		}
		feedSeq := binary.LittleEndian.Uint64(b[0:8])
		releaseT := binary.LittleEndian.Uint64(b[8:16])
		inst := binary.LittleEndian.Uint32(b[16:20])
		instSeq := binary.LittleEndian.Uint64(b[20:28])
		part := binary.LittleEndian.Uint32(b[28:32])
		lastPart := b[32] != 0
		blkLen, count, pos, err := readGroupHeader(src, off)
		if err != nil {
			return nil, err
		}
		if blkLen < 33 {
			return nil, ErrBufferTooShort
		}
		orders := make([]BookOrder, 0, count)
		for i := 0; i < count; i++ {
			if pos+blkLen > len(src) {
				return nil, ErrBufferTooShort
			}
			eb := src[pos : pos+blkLen]
			orders = append(orders, BookOrder{
				Side:    types.Side(eb[0]),
				Price:   getTicks128(eb, 1),
				OrderID: binary.LittleEndian.Uint64(eb[17:25]),
				Qty:     binary.LittleEndian.Uint64(eb[25:33]),
			})
			pos += blkLen
		}
		return &BookOrders{
			FeedSeq:    feedSeq,
			ReleaseT:   releaseT,
			Instrument: inst,
			InstSeq:    instSeq,
			Part:       part,
			LastPart:   lastPart,
			Orders:     orders,
		}, nil

	default:
		return nil, fmt.Errorf("%w: md template %d", ErrUnknownTemplate, hdr.TemplateID)
	}
}
