// SPDX-License-Identifier: MIT

// Package ws implements a typed WebSocket client for the Xynthex /ws gateway
// covering market data, reference feeds, order entry, triggers, and account state.
package ws

import (
	"encoding/json"
	"fmt"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
)

// ProtocolVersion is the Xynthex WebSocket protocol version sent in Hello.
const ProtocolVersion uint32 = 1

// MaxClientFrameBytes is the maximum client frame size enforced by the server (64 KiB).
const MaxClientFrameBytes = 64 * 1024

// Client -> Server frames.

// HelloReq is the mandatory first frame sent within 5s of WebSocket connect.
type HelloReq struct {
	Type     string `json:"type"`
	Protocol uint32 `json:"protocol"`
	Token    string `json:"token"`
}

// SubscribeReq subscribes to a market-data or account scope.
type SubscribeReq struct {
	Type        string   `json:"type"`
	ID          uint32   `json:"id"`
	Scope       string   `json:"scope"`
	Instruments []uint32 `json:"instruments,omitempty"`
	Greeks      bool     `json:"greeks,omitempty"`
	Orders      bool     `json:"orders,omitempty"`
}

// UnsubscribeReq unsubscribes from a market-data scope.
type UnsubscribeReq struct {
	Type        string   `json:"type"`
	ID          uint32   `json:"id"`
	Scope       string   `json:"scope"`
	Instruments []uint32 `json:"instruments,omitempty"`
}

// OpenSessionReq opens an order-entry session on the WebSocket connection.
type OpenSessionReq struct {
	Type     string `json:"type"`
	ID       uint32 `json:"id"`
	Cod      string `json:"cod"`
	Takeover bool   `json:"takeover,omitempty"`
}

// CloseSessionReq closes the active order-entry session.
type CloseSessionReq struct {
	Type string `json:"type"`
}

// NewOrderReq submits a new order.
type NewOrderReq struct {
	Type         string             `json:"type"`
	ReqID        types.U64          `json:"reqId"`
	ClOrdID      types.U64          `json:"clOrdId"`
	Instrument   uint32             `json:"instrument"`
	Side         string             `json:"side"`
	Qty          types.U64          `json:"qty"`
	OrdType      string             `json:"ordType"`
	Price        types.Uint128      `json:"price"`
	Tif          string             `json:"tif"`
	PostOnly     bool               `json:"postOnly,omitempty"`
	ReduceOnly   bool               `json:"reduceOnly,omitempty"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	DisplayQty   types.U64          `json:"displayQty,omitempty"`
}

// CancelOrderReq cancels a live order by orderId or clOrdId.
type CancelOrderReq struct {
	Type    string    `json:"type"`
	ReqID   types.U64 `json:"reqId"`
	By      string    `json:"by"`
	OrderID types.U64 `json:"orderId"`
	ClOrdID types.U64 `json:"clOrdId"`
}

// ReplaceOrderReq modifies a live order's price and quantity.
type ReplaceOrderReq struct {
	Type    string        `json:"type"`
	ReqID   types.U64     `json:"reqId"`
	By      string        `json:"by"`
	OrderID types.U64     `json:"orderId"`
	ClOrdID types.U64     `json:"clOrdId"`
	Price   types.Uint128 `json:"price"`
	Qty     types.U64     `json:"qty"`
}

// ReportReplayReq requests execution report replay from an account sequence.
type ReportReplayReq struct {
	Type  string    `json:"type"`
	ReqID types.U64 `json:"reqId"`
	From  types.U64 `json:"from"`
}

// PlaceTriggerReq submits a conditional trigger order.
type PlaceTriggerReq struct {
	Type       string        `json:"type"`
	ReqID      types.U64     `json:"reqId"`
	ClOrdID    types.U64     `json:"clOrdId"`
	Instrument uint32        `json:"instrument"`
	Side       string        `json:"side"`
	Qty        types.U64     `json:"qty"`
	Source     string        `json:"source"`
	Op         string        `json:"op"`
	Level      types.Uint128 `json:"level"`
	OrdType    string        `json:"ordType"`
	Price      types.Uint128 `json:"price"`
	Tif        string        `json:"tif"`
	ReduceOnly bool          `json:"reduceOnly"`
	// OCO is a shared OCO group identifier across sibling trigger legs (0 if none).
	// Manually cancelling one leg does not cancel the other leg.
	OCO          types.U64          `json:"oco"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
}

// CancelTriggerReq cancels an open trigger order by clOrdId.
type CancelTriggerReq struct {
	Type    string    `json:"type"`
	ReqID   types.U64 `json:"reqId"`
	ClOrdID types.U64 `json:"clOrdId"`
}

// MassCancelReq cancels open orders (and optionally triggers) matching the filter.
type MassCancelReq struct {
	Type       string    `json:"type"`
	ReqID      types.U64 `json:"reqId"`
	Instrument *uint32   `json:"instrument,omitempty"`
	Side       string    `json:"side,omitempty"`
	Triggers   bool      `json:"triggers,omitempty"`
}

// SetPositionModeReq updates the account's position mode ("oneWay" or "hedge").
type SetPositionModeReq struct {
	Type  string             `json:"type"`
	ReqID types.U64          `json:"reqId"`
	Mode  types.PositionMode `json:"mode"`
}

// Server -> Client frames.

// ServerMessage is implemented by every decoded server WebSocket frame.
type ServerMessage interface {
	MessageType() string
}

type msgEnvelope struct {
	Type string `json:"type"`
}

// WelcomeMsg is returned in response to Hello.
type WelcomeMsg struct {
	Type         string          `json:"type"`
	Protocol     uint32          `json:"protocol"`
	Feed         uint32          `json:"feed"`
	HeartbeatMs  uint32          `json:"heartbeatMs"`
	Account      *uint32         `json:"account"`
	RunID        string          `json:"runId"`
	CashDecimals uint32          `json:"cashDecimals"`
	XYZQuantum   string          `json:"xyzQuantum"`
	StartT       *types.U64      `json:"startT,omitempty"`
	EndT         *types.U64      `json:"endT,omitempty"`
	Economics    *rest.Economics `json:"economics,omitempty"`
}

func (m *WelcomeMsg) MessageType() string { return "welcome" }

// ErrorMsg is a protocol or request error frame.
type ErrorMsg struct {
	Type       string     `json:"type"`
	Reason     string     `json:"reason"`
	ID         *uint32    `json:"id,omitempty"`
	Instrument *uint32    `json:"instrument,omitempty"`
	ReqID      *types.U64 `json:"reqId,omitempty"`
	ClOrdID    *types.U64 `json:"clOrdId,omitempty"`
}

func (m *ErrorMsg) MessageType() string { return "error" }

// SubscribedMsg acknowledges a subscribe or unsubscribe request.
type SubscribedMsg struct {
	Type string `json:"type"`
	ID   uint32 `json:"id"`
}

func (m *SubscribedMsg) MessageType() string { return "subscribed" }

// DefinitionsEndMsg marks the end of an instrument definitions batch.
type DefinitionsEndMsg struct {
	Type   string    `json:"type"`
	ID     uint32    `json:"id"`
	DefSeq types.U64 `json:"defSeq"`
}

func (m *DefinitionsEndMsg) MessageType() string { return "definitionsEnd" }

// InstrumentDefinitionMsg delivers an instrument definition.
type InstrumentDefinitionMsg struct {
	rest.InstrumentDefinition
}

func (m *InstrumentDefinitionMsg) MessageType() string { return "instrumentDefinition" }

// InstrumentStatusMsg announces an instrument lifecycle status change.
type InstrumentStatusMsg struct {
	Type       string    `json:"type"`
	FeedSeq    types.U64 `json:"feedSeq"`
	ReleaseT   types.U64 `json:"releaseT"`
	DefSeq     types.U64 `json:"defSeq"`
	EventT     types.U64 `json:"eventT"`
	Instrument uint32    `json:"instrument"`
	Status     string    `json:"status"`
}

func (m *InstrumentStatusMsg) MessageType() string { return "instrumentStatus" }

// BookSnapshotMsg delivers an L2 order book snapshot part.
type BookSnapshotMsg struct {
	rest.BookSnapshot
}

func (m *BookSnapshotMsg) MessageType() string { return "bookSnapshot" }

// BookDeltaMsg delivers an L2 order book delta.
type BookDeltaMsg struct {
	Type       string           `json:"type"`
	FeedSeq    types.U64        `json:"feedSeq"`
	ReleaseT   types.U64        `json:"releaseT"`
	Instrument uint32           `json:"instrument"`
	InstSeq    types.U64        `json:"instSeq"`
	Levels     []rest.BookLevel `json:"levels"`
}

func (m *BookDeltaMsg) MessageType() string { return "bookDelta" }

// TradeMsg delivers a public trade event.
type TradeMsg struct {
	Type       string        `json:"type"`
	FeedSeq    types.U64     `json:"feedSeq"`
	ReleaseT   types.U64     `json:"releaseT"`
	Instrument uint32        `json:"instrument"`
	InstSeq    types.U64     `json:"instSeq"`
	EventT     types.U64     `json:"eventT"`
	TradeID    types.U64     `json:"tradeId"`
	Price      types.Uint128 `json:"price"`
	Qty        types.U64     `json:"qty"`
	TakerSide  string        `json:"takerSide"`
}

func (m *TradeMsg) MessageType() string { return "trade" }

// MarkMsg delivers a mark price update.
type MarkMsg struct {
	Type             string                 `json:"type"`
	FeedSeq          types.U64              `json:"feedSeq"`
	ReleaseT         types.U64              `json:"releaseT"`
	Instrument       uint32                 `json:"instrument"`
	InstSeq          types.U64              `json:"instSeq"`
	EventT           types.U64              `json:"eventT"`
	Value            string                 `json:"value"`
	OpenInterest     *types.U64             `json:"openInterest,omitempty"`
	PredictedFunding *rest.PredictedFunding `json:"predictedFunding,omitempty"`
	Greeks           *rest.MarkGreeks       `json:"greeks,omitempty"`
}

func (m *MarkMsg) MessageType() string { return "mark" }

// FundingRateMsg delivers a funding rate update.
type FundingRateMsg struct {
	Type       string    `json:"type"`
	FeedSeq    types.U64 `json:"feedSeq"`
	ReleaseT   types.U64 `json:"releaseT"`
	Instrument uint32    `json:"instrument"`
	InstSeq    types.U64 `json:"instSeq"`
	EventT     types.U64 `json:"eventT"`
	Rate       string    `json:"rate"`
	Premium    string    `json:"premium"`
	Interest   string    `json:"interest"`
	Mark       string    `json:"mark"`
}

func (m *FundingRateMsg) MessageType() string { return "fundingRate" }

// IndexValueMsg delivers an underlying index tick.
type IndexValueMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
	RefSeq   types.U64 `json:"refSeq"`
	EventT   types.U64 `json:"eventT"`
	Value    string    `json:"value"`
	Stale    bool      `json:"stale"`
}

func (m *IndexValueMsg) MessageType() string { return "indexValue" }

// OptionForwardMsg delivers an option forward price update.
type OptionForwardMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
	RefSeq   types.U64 `json:"refSeq"`
	EventT   types.U64 `json:"eventT"`
	Expiry   types.U64 `json:"expiry"`
	Value    string    `json:"value"`
}

func (m *OptionForwardMsg) MessageType() string { return "optionForward" }

// FixingMsg delivers an expiry fixing sample.
type FixingMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
	RefSeq   types.U64 `json:"refSeq"`
	EventT   types.U64 `json:"eventT"`
	Expiry   types.U64 `json:"expiry"`
	K        types.U64 `json:"k"`
	Value    string    `json:"value"`
}

func (m *FixingMsg) MessageType() string { return "fixing" }

// SettlementMsg delivers a final settlement price.
type SettlementMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
	RefSeq   types.U64 `json:"refSeq"`
	EventT   types.U64 `json:"eventT"`
	Expiry   types.U64 `json:"expiry"`
	Price    string    `json:"price"`
}

func (m *SettlementMsg) MessageType() string { return "settlement" }

// RefSnapshotMsg delivers a full reference snapshot.
type RefSnapshotMsg struct {
	rest.RefSnapshot
}

func (m *RefSnapshotMsg) MessageType() string { return "refSnapshot" }

// ReleaseEndMsg marks the end of a market-data release cycle.
type ReleaseEndMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
}

func (m *ReleaseEndMsg) MessageType() string { return "releaseEnd" }

// HeartbeatMsg is a server heartbeat.
type HeartbeatMsg struct {
	Type     string    `json:"type"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
}

func (m *HeartbeatMsg) MessageType() string { return "heartbeat" }

// RunStatusMsg reports simulation pacing and seal state.
type RunStatusMsg struct {
	Type               string                  `json:"type"`
	K                  string                  `json:"k"`
	LagNs              types.U64               `json:"lagNs"`
	LateCount          types.U64               `json:"lateCount"`
	Sealed             bool                    `json:"sealed"`
	Phase              string                  `json:"phase,omitempty"`
	T                  *types.U64              `json:"t,omitempty"`
	StartT             *types.U64              `json:"startT,omitempty"`
	EndT               *types.U64              `json:"endT,omitempty"`
	StartWall          *types.U64              `json:"startWall,omitempty"`
	EndWall            *types.U64              `json:"endWall,omitempty"`
	Previous           *rest.PreviousRunStatus `json:"previous,omitempty"`
	VerifyMismatch     *uint64                 `json:"verifyMismatch,omitempty"`
	VerifyUnverifiable *uint64                 `json:"verifyUnverifiable,omitempty"`
}

func (m *RunStatusMsg) MessageType() string { return "runStatus" }

// RunEndedMsg announces that the active run has ended.
type RunEndedMsg struct {
	Type    string    `json:"type"`
	FeedSeq types.U64 `json:"feedSeq"`
}

func (m *RunEndedMsg) MessageType() string { return "runEnded" }

// SessionInfoMsg confirms an open order-entry session.
type SessionInfoMsg struct {
	Type         string `json:"type"`
	Session      uint32 `json:"session"`
	Account      uint32 `json:"account"`
	Cod          string `json:"cod"`
	CashDecimals uint32 `json:"cashDecimals"`
	XYZQuantum   string `json:"xyzQuantum"`
}

func (m *SessionInfoMsg) MessageType() string { return "sessionInfo" }

// ReportHeader holds fields common to account execution reports.
type ReportHeader struct {
	AcctSeq  types.U64 `json:"acctSeq"`
	Seq      types.U64 `json:"seq"`
	Index    uint32    `json:"index"`
	T        types.U64 `json:"t"`
	Session  uint32    `json:"session"`
	Replayed bool      `json:"replayed"`
}

// OrderHeader holds fields common to order lifecycle reports.
type OrderHeader struct {
	ReportHeader
	OrderID      types.U64          `json:"orderId"`
	ClOrdID      types.U64          `json:"clOrdId"`
	Instrument   uint32             `json:"instrument"`
	Side         string             `json:"side"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	CumQty       types.U64          `json:"cumQty"`
	CumCash      types.Int128       `json:"cumCash"`
	Leaves       types.U64          `json:"leaves"`
	Status       string             `json:"status"`
}

// OrderAcceptedMsg reports order acceptance.
type OrderAcceptedMsg struct {
	Type string `json:"type"`
	OrderHeader
	ReqRef     types.U64     `json:"reqRef"`
	ReqSession uint32        `json:"reqSession"`
	Limit      types.Uint128 `json:"limit"`
	DisplayQty types.U64     `json:"displayQty,omitempty"`
}

func (m *OrderAcceptedMsg) MessageType() string { return "orderAccepted" }

// OrderRejectedMsg reports order rejection by the matching core.
type OrderRejectedMsg struct {
	Type string `json:"type"`
	OrderHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	Reason     string    `json:"reason"`
	SubCode    uint32    `json:"subCode"`
	Text       string    `json:"text"`
}

func (m *OrderRejectedMsg) MessageType() string { return "orderRejected" }

// FillMsg reports a trade fill against an account order.
type FillMsg struct {
	Type string `json:"type"`
	OrderHeader
	TradeID   types.U64     `json:"tradeId"`
	Liquidity string        `json:"liquidity"`
	Price     types.Uint128 `json:"price"`
	Qty       types.U64     `json:"qty"`
	Fee       *types.Int128 `json:"fee,omitempty"`
}

func (m *FillMsg) MessageType() string { return "fill" }

// OrderDoneMsg reports terminal order completion (filled or cancelled).
type OrderDoneMsg struct {
	Type string `json:"type"`
	OrderHeader
	Terminal     string     `json:"terminal"`
	CancelReason *string    `json:"cancelReason"`
	ReqRef       *types.U64 `json:"reqRef,omitempty"`
	ReqSession   *uint32    `json:"reqSession,omitempty"`
}

func (m *OrderDoneMsg) MessageType() string { return "orderDone" }

// OrderReplacedMsg reports successful order replacement.
type OrderReplacedMsg struct {
	Type string `json:"type"`
	OrderHeader
	ReqRef     types.U64     `json:"reqRef"`
	ReqSession uint32        `json:"reqSession"`
	Price      types.Uint128 `json:"price"`
	Qty        types.U64     `json:"qty"`
}

func (m *OrderReplacedMsg) MessageType() string { return "orderReplaced" }

// ReplaceRejectedMsg reports rejection of a replace request.
type ReplaceRejectedMsg struct {
	Type string `json:"type"`
	OrderHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	Reason     string    `json:"reason"`
	SubCode    uint32    `json:"subCode"`
}

func (m *ReplaceRejectedMsg) MessageType() string { return "replaceRejected" }

// CancelRejectedMsg reports rejection of a cancel request.
type CancelRejectedMsg struct {
	Type string `json:"type"`
	OrderHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	Reason     string    `json:"reason"`
}

func (m *CancelRejectedMsg) MessageType() string { return "cancelRejected" }

// MassCancelReportMsg reports the result of an applied mass cancel request.
type MassCancelReportMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef            types.U64 `json:"reqRef"`
	ReqSession        uint32    `json:"reqSession"`
	Instrument        *uint32   `json:"instrument"`
	Side              *string   `json:"side"`
	Triggers          bool      `json:"triggers"`
	Orders            uint32    `json:"orders"`
	TriggersCancelled uint32    `json:"triggersCancelled"`
}

func (m *MassCancelReportMsg) MessageType() string { return "massCancelReport" }

// MassCancelRejectedMsg reports rejection of a mass cancel request.
type MassCancelRejectedMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	Instrument *uint32   `json:"instrument"`
	Side       *string   `json:"side"`
	Triggers   bool      `json:"triggers"`
	Reason     string    `json:"reason"`
}

func (m *MassCancelRejectedMsg) MessageType() string { return "massCancelRejected" }

// EdgeRejectMsg reports untaped gateway edge rejection of a client frame.
type EdgeRejectMsg struct {
	Type        string    `json:"type"`
	RefTemplate string    `json:"refTemplate"`
	ReqRef      types.U64 `json:"reqRef"`
	ClOrdID     types.U64 `json:"clOrdId"`
	OrderID     types.U64 `json:"orderId"`
	Reason      string    `json:"reason"`
	Text        string    `json:"text"`
}

func (m *EdgeRejectMsg) MessageType() string { return "edgeReject" }

// ReplayGapMsg reports that requested account replay starts before the oldest retained seq.
type ReplayGapMsg struct {
	Type   string    `json:"type"`
	Oldest types.U64 `json:"oldest"`
}

func (m *ReplayGapMsg) MessageType() string { return "replayGap" }

// ReplayCompleteMsg marks completion of an account report replay.
type ReplayCompleteMsg struct {
	Type    string    `json:"type"`
	Through types.U64 `json:"through"`
	Latest  types.U64 `json:"latest"`
}

func (m *ReplayCompleteMsg) MessageType() string { return "replayComplete" }

// SessionClosedMsg reports order-entry session termination.
type SessionClosedMsg struct {
	Type string `json:"type"`
	ReportHeader
	CloseReason string `json:"closeReason"`
	Cancelled   uint32 `json:"cancelled"`
}

func (m *SessionClosedMsg) MessageType() string { return "sessionClosed" }

// TriggerAcceptedMsg reports trigger acceptance.
type TriggerAcceptedMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef       types.U64          `json:"reqRef"`
	ReqSession   uint32             `json:"reqSession"`
	TriggerID    types.U64          `json:"triggerId"`
	ClOrdID      types.U64          `json:"clOrdId"`
	Instrument   uint32             `json:"instrument"`
	Side         string             `json:"side"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Qty          types.U64          `json:"qty"`
	Source       string             `json:"source"`
	Op           string             `json:"op"`
	Level        types.Uint128      `json:"level"`
	OrdType      string             `json:"ordType"`
	Price        types.Uint128      `json:"price"`
	Tif          string             `json:"tif"`
	ReduceOnly   bool               `json:"reduceOnly"`
	// OCO is a shared OCO group identifier across sibling trigger legs (0 if none).
	// Manually cancelling one leg does not cancel the other leg.
	OCO types.U64 `json:"oco"`
}

func (m *TriggerAcceptedMsg) MessageType() string { return "triggerAccepted" }

// TriggerRejectedMsg reports trigger rejection.
type TriggerRejectedMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	ClOrdID    types.U64 `json:"clOrdId"`
	Reason     string    `json:"reason"`
}

func (m *TriggerRejectedMsg) MessageType() string { return "triggerRejected" }

// TriggerFiredMsg reports that a trigger fired into the matching engine.
type TriggerFiredMsg struct {
	Type string `json:"type"`
	ReportHeader
	TriggerID types.U64 `json:"triggerId"`
	ClOrdID   types.U64 `json:"clOrdId"`
	Qty       types.U64 `json:"qty"`
}

func (m *TriggerFiredMsg) MessageType() string { return "triggerFired" }

// TriggerCancelledMsg reports trigger cancellation.
type TriggerCancelledMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef     types.U64 `json:"reqRef"`
	ReqSession uint32    `json:"reqSession"`
	TriggerID  types.U64 `json:"triggerId"`
	Reason     string    `json:"reason"`
}

func (m *TriggerCancelledMsg) MessageType() string { return "triggerCancelled" }

// TriggerDeferredMsg reports that a trigger firing was deferred.
type TriggerDeferredMsg struct {
	Type string `json:"type"`
	ReportHeader
	TriggerID types.U64 `json:"triggerId"`
}

func (m *TriggerDeferredMsg) MessageType() string { return "triggerDeferred" }

// AdlCloseMsg reports an auto-deleveraging position close.
type AdlCloseMsg struct {
	Type string `json:"type"`
	ReportHeader
	Instrument   uint32             `json:"instrument"`
	Side         string             `json:"side"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Lots         types.U64          `json:"lots"`
	Position     types.I64          `json:"position"`
	Cash         types.Int128       `json:"cash"`
	AtMark       bool               `json:"atMark"`
}

func (m *AdlCloseMsg) MessageType() string { return "adlClose" }

// PositionModeChangedMsg reports a successful account position mode change.
type PositionModeChangedMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef     types.U64          `json:"reqRef"`
	ReqSession uint32             `json:"reqSession"`
	Mode       types.PositionMode `json:"mode"`
}

func (m *PositionModeChangedMsg) MessageType() string { return "positionModeChanged" }

// PositionModeRejectedMsg reports rejection of a position mode change request.
type PositionModeRejectedMsg struct {
	Type string `json:"type"`
	ReportHeader
	ReqRef     types.U64                      `json:"reqRef"`
	ReqSession uint32                         `json:"reqSession"`
	Reason     types.PositionModeRejectReason `json:"reason"`
}

func (m *PositionModeRejectedMsg) MessageType() string { return "positionModeRejected" }

// LiquidationStatusMsg reports account liquidation state transitions.
type LiquidationStatusMsg struct {
	Type string `json:"type"`
	ReportHeader
	State   string `json:"state"`
	Outcome string `json:"outcome"`
}

func (m *LiquidationStatusMsg) MessageType() string { return "liquidationStatus" }

// SnapshotPosition is one position row inside AccountSnapshotMsg.
type SnapshotPosition struct {
	PositionID   string             `json:"positionId,omitempty"`
	Instrument   uint32             `json:"instrument"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Lots         types.I64          `json:"lots"`
}

// CollateralView holds the account's collateral and margin state.
type CollateralView struct {
	Seq        types.U64               `json:"seq"`
	T          types.U64               `json:"t"`
	Cash       types.Int128            `json:"cash"`
	XYZ        types.Int128            `json:"xyz"`
	Equity     types.Int128            `json:"equity"`
	Collateral types.Int128            `json:"collateral"`
	IM         types.Int128            `json:"im"`
	MM         types.Int128            `json:"mm"`
	Margins    []rest.PositionMargin   `json:"margins,omitempty"`
	Positions  []rest.PositionView     `json:"positions,omitempty"`
	Closed     *rest.ClosedTotals      `json:"closed,omitempty"`
	Greeks     []rest.UnderlyingGreeks `json:"greeks,omitempty"`
}

// AccountSnapshotMsg delivers the full account snapshot on account subscription.
type AccountSnapshotMsg struct {
	Type          string             `json:"type"`
	ID            uint32             `json:"id"`
	Seq           types.U64          `json:"seq"`
	T             types.U64          `json:"t"`
	PositionMode  types.PositionMode `json:"positionMode,omitempty"`
	Orders        []rest.OpenOrder   `json:"orders"`
	Triggers      []rest.TriggerRow  `json:"triggers,omitempty"`
	Positions     []SnapshotPosition `json:"positions"`
	Collateral    *CollateralView    `json:"collateral"`
	Liquidation   *rest.Liquidation  `json:"liquidation"`
	EquityHistory []rest.EquityPoint `json:"equityHistory,omitempty"`
	Settled       []rest.SettledRow  `json:"settled,omitempty"`
	Raw           json.RawMessage    `json:"-"`
}

func (m *AccountSnapshotMsg) MessageType() string { return "accountSnapshot" }

// OpenOrderMsg delivers an open order update in an account subscription.
type OpenOrderMsg struct {
	Type string    `json:"type"`
	Seq  types.U64 `json:"seq"`
	T    types.U64 `json:"t"`
	rest.OpenOrder
}

func (m *OpenOrderMsg) MessageType() string { return "openOrder" }

// OpenTriggerMsg delivers an open trigger update in an account subscription.
type OpenTriggerMsg struct {
	Type   string    `json:"type"`
	Seq    types.U64 `json:"seq"`
	T      types.U64 `json:"t"`
	Status string    `json:"status"`
	rest.TriggerRow
}

func (m *OpenTriggerMsg) MessageType() string { return "openTrigger" }

// PositionMsg delivers an account position update.
type PositionMsg struct {
	Type         string             `json:"type"`
	Seq          types.U64          `json:"seq"`
	T            types.U64          `json:"t"`
	PositionID   string             `json:"positionId,omitempty"`
	Instrument   uint32             `json:"instrument"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Lots         types.I64          `json:"lots"`
}

func (m *PositionMsg) MessageType() string { return "position" }

// SettledMsg delivers an expiry settlement cash flow for the account.
type SettledMsg struct {
	Type string `json:"type"`
	rest.SettledRow
}

func (m *SettledMsg) MessageType() string { return "settled" }

// CollateralMsg delivers a collateral balance and margin update.
type CollateralMsg struct {
	Type string `json:"type"`
	CollateralView
}

func (m *CollateralMsg) MessageType() string { return "collateral" }

// UnknownMsg preserves unrecognized server frame types for forward compatibility.
type UnknownMsg struct {
	Type string
	Raw  json.RawMessage
}

func (m *UnknownMsg) MessageType() string { return m.Type }

// DecodeServerMessage decodes a raw JSON text frame into its concrete ServerMessage type.
func DecodeServerMessage(data []byte) (ServerMessage, error) {
	var env msgEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("decode ws envelope: %w", err)
	}
	if env.Type == "" {
		return nil, fmt.Errorf("ws frame missing type discriminator")
	}

	var target ServerMessage
	switch env.Type {
	case "welcome":
		target = &WelcomeMsg{}
	case "error":
		target = &ErrorMsg{}
	case "subscribed":
		target = &SubscribedMsg{}
	case "definitionsEnd":
		target = &DefinitionsEndMsg{}
	case "instrumentDefinition":
		target = &InstrumentDefinitionMsg{}
	case "instrumentStatus":
		target = &InstrumentStatusMsg{}
	case "bookSnapshot":
		target = &BookSnapshotMsg{}
	case "bookDelta":
		target = &BookDeltaMsg{}
	case "trade":
		target = &TradeMsg{}
	case "mark":
		target = &MarkMsg{}
	case "fundingRate":
		target = &FundingRateMsg{}
	case "indexValue":
		target = &IndexValueMsg{}
	case "optionForward":
		target = &OptionForwardMsg{}
	case "fixing":
		target = &FixingMsg{}
	case "settlement":
		target = &SettlementMsg{}
	case "refSnapshot":
		target = &RefSnapshotMsg{}
	case "releaseEnd":
		target = &ReleaseEndMsg{}
	case "heartbeat":
		target = &HeartbeatMsg{}
	case "runStatus":
		target = &RunStatusMsg{}
	case "runEnded":
		target = &RunEndedMsg{}
	case "sessionInfo":
		target = &SessionInfoMsg{}
	case "orderAccepted":
		target = &OrderAcceptedMsg{}
	case "orderRejected":
		target = &OrderRejectedMsg{}
	case "fill":
		target = &FillMsg{}
	case "orderDone":
		target = &OrderDoneMsg{}
	case "orderReplaced":
		target = &OrderReplacedMsg{}
	case "replaceRejected":
		target = &ReplaceRejectedMsg{}
	case "cancelRejected":
		target = &CancelRejectedMsg{}
	case "massCancelReport":
		target = &MassCancelReportMsg{}
	case "massCancelRejected":
		target = &MassCancelRejectedMsg{}
	case "edgeReject":
		target = &EdgeRejectMsg{}
	case "replayGap":
		target = &ReplayGapMsg{}
	case "replayComplete":
		target = &ReplayCompleteMsg{}
	case "sessionClosed":
		target = &SessionClosedMsg{}
	case "triggerAccepted":
		target = &TriggerAcceptedMsg{}
	case "triggerRejected":
		target = &TriggerRejectedMsg{}
	case "triggerFired":
		target = &TriggerFiredMsg{}
	case "triggerCancelled":
		target = &TriggerCancelledMsg{}
	case "triggerDeferred":
		target = &TriggerDeferredMsg{}
	case "adlClose":
		target = &AdlCloseMsg{}
	case "positionModeChanged":
		target = &PositionModeChangedMsg{}
	case "positionModeRejected":
		target = &PositionModeRejectedMsg{}
	case "liquidationStatus":
		target = &LiquidationStatusMsg{}
	case "accountSnapshot":
		m := &AccountSnapshotMsg{Raw: append(json.RawMessage(nil), data...)}
		if err := json.Unmarshal(data, m); err != nil {
			return nil, fmt.Errorf("decode ws %s: %w", env.Type, err)
		}
		return m, nil
	case "openOrder":
		target = &OpenOrderMsg{}
	case "openTrigger":
		target = &OpenTriggerMsg{}
	case "position":
		target = &PositionMsg{}
	case "settled":
		target = &SettledMsg{}
	case "collateral":
		target = &CollateralMsg{}
	default:
		return &UnknownMsg{
			Type: env.Type,
			Raw:  append(json.RawMessage(nil), data...),
		}, nil
	}

	if err := json.Unmarshal(data, target); err != nil {
		return nil, fmt.Errorf("decode ws %s: %w", env.Type, err)
	}
	return target, nil
}
