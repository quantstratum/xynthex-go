// SPDX-License-Identifier: MIT

package rest

import (
	"encoding/json"

	"github.com/quantstratum/xynthex-go/types"
)

// AuthConfig is returned by GET /auth/config.
type AuthConfig struct {
	APIOrigin     string `json:"apiOrigin"`
	FIXEndpoint   string `json:"fixEndpoint"`
	GoogleEnabled bool   `json:"googleEnabled"`
	GuestEnabled  bool   `json:"guestEnabled"`
	SBEMDEndpoint string `json:"sbeMdEndpoint"`
	SBEOEEndpoint string `json:"sbeOeEndpoint"`
}

// HistoryStatus describes the persistent history store's writer status.
type HistoryStatus struct {
	State          string     `json:"state"`
	Written        types.U64  `json:"written"`
	Dropped        types.U64  `json:"dropped"`
	Skipped        types.U64  `json:"skipped"`
	RestartStreak  types.U64  `json:"restartStreak"`
	Failed         *string    `json:"failed"`
	AccountDropped *types.U64 `json:"accountDropped,omitempty"`
}

// PreviousRunStatus describes the run before this one and its verification state.
type PreviousRunStatus struct {
	RunID        string `json:"runId"`
	Verification string `json:"verification"`
	OutputHash   string `json:"outputHash,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// Fee describes a fee schedule for one instrument class.
type Fee struct {
	MakerBps string `json:"makerBps"`
	TakerBps string `json:"takerBps"`
	Basis    string `json:"basis"`
	Cap      string `json:"cap,omitempty"`
}

// Fees holds the run's fee schedules per instrument class.
type Fees struct {
	Linear Fee `json:"linear"`
	Option Fee `json:"option"`
}

// Pm holds the scenario (portfolio margin) rule grids and floors.
type Pm struct {
	IMPriceMoves        []string `json:"imPriceMoves"`
	MMPriceMoves        []string `json:"mmPriceMoves"`
	VolMoves            []string `json:"volMoves"`
	ShortOptionFloorIM  string   `json:"shortOptionFloorIm"`
	ShortOptionFloorMM  string   `json:"shortOptionFloorMm"`
	LinearSpreadFloorIM string   `json:"linearSpreadFloorIm"`
	LinearSpreadFloorMM string   `json:"linearSpreadFloorMm"`
}

// Margin holds the run's margin rule and parameters.
type Margin struct {
	Rule     string `json:"rule"`
	IMRate   string `json:"imRate"`
	MMRate   string `json:"mmRate"`
	OptIM    string `json:"optIm"`
	OptFloor string `json:"optFloor"`
	Pm       *Pm    `json:"pm,omitempty"`
}

// Economics holds the run's constant fee schedules and margin parameters.
type Economics struct {
	Fees   Fees   `json:"fees"`
	Margin Margin `json:"margin"`
}

// ArbitragePackages holds counts of arbitrageur packages started and executed in the current run.
type ArbitragePackages struct {
	Started  types.U64 `json:"started"`
	Executed types.U64 `json:"executed"`
}

// StatusAnswer is returned by GET /api/v1/status.
type StatusAnswer struct {
	RunID              string             `json:"runId"`
	Phase              string             `json:"phase"`
	Sealed             bool               `json:"sealed"`
	K                  string             `json:"k,omitempty"`
	T                  *types.U64         `json:"t,omitempty"`
	StartT             *types.U64         `json:"startT,omitempty"`
	EndT               *types.U64         `json:"endT,omitempty"`
	StartWall          *types.U64         `json:"startWall,omitempty"`
	EndWall            *types.U64         `json:"endWall,omitempty"`
	Previous           *PreviousRunStatus `json:"previous,omitempty"`
	VerifyMismatch     *uint64            `json:"verifyMismatch,omitempty"`
	VerifyUnverifiable *uint64            `json:"verifyUnverifiable,omitempty"`
	WaitingFor         string             `json:"waitingFor,omitempty"`
	WaitingOn          string             `json:"waitingOn,omitempty"`
	Arbitrage          *ArbitragePackages `json:"arbitrage,omitempty"`
	History            *HistoryStatus     `json:"history,omitempty"`
}

// RunRow describes a historical or active exchange run returned by GET /api/v1/runs.
type RunRow struct {
	RunID     string     `json:"runId"`
	Status    string     `json:"status"`
	StartWall types.U64  `json:"startWall"`
	EndWall   *types.U64 `json:"endWall"`
	StartT    types.U64  `json:"startT"`
	EndT      *types.U64 `json:"endT"`
}

// RunsParams carries optional query parameters for GET /api/v1/runs.
type RunsParams struct {
	Before *uint64
	Limit  *uint32
}

// RunsAnswer is returned by GET /api/v1/runs.
type RunsAnswer struct {
	Runs []RunRow   `json:"runs"`
	Next *types.U64 `json:"next"`
}

// RunAnswer is returned by GET /api/v1/run.
type RunAnswer struct {
	RunID              string             `json:"runId"`
	Phase              string             `json:"phase"`
	Sealed             bool               `json:"sealed"`
	K                  string             `json:"k,omitempty"`
	T                  *types.U64         `json:"t,omitempty"`
	StartT             *types.U64         `json:"startT,omitempty"`
	EndT               *types.U64         `json:"endT,omitempty"`
	StartWall          *types.U64         `json:"startWall,omitempty"`
	EndWall            *types.U64         `json:"endWall,omitempty"`
	Previous           *PreviousRunStatus `json:"previous,omitempty"`
	VerifyMismatch     *uint64            `json:"verifyMismatch,omitempty"`
	VerifyUnverifiable *uint64            `json:"verifyUnverifiable,omitempty"`
	WaitingFor         string             `json:"waitingFor,omitempty"`
	WaitingOn          string             `json:"waitingOn,omitempty"`
	CashDecimals       uint32             `json:"cashDecimals"`
	XYZQuantum         string             `json:"xyzQuantum"`
	Economics          *Economics         `json:"economics,omitempty"`
	LagNs              types.U64          `json:"lagNs"`
	LateCount          types.U64          `json:"lateCount"`
	FeedSeq            types.U64          `json:"feedSeq"`
	ReleaseT           types.U64          `json:"releaseT"`
}

// InstrumentDefinition describes a listed instrument.
type InstrumentDefinition struct {
	Type             string     `json:"type"`
	FeedSeq          types.U64  `json:"feedSeq"`
	ReleaseT         types.U64  `json:"releaseT"`
	DefSeq           types.U64  `json:"defSeq"`
	EventT           types.U64  `json:"eventT"`
	Instrument       uint32     `json:"instrument"`
	Symbol           string     `json:"symbol"`
	Kind             string     `json:"kind"`
	Underlying       string     `json:"underlying"`
	Quote            string     `json:"quote"`
	Settlement       string     `json:"settlement"`
	ContractSize     string     `json:"contractSize"`
	Tick             string     `json:"tick"`
	Lot              string     `json:"lot"`
	MinQty           types.U64  `json:"minQty"`
	MaxQty           types.U64  `json:"maxQty"`
	FeeSchedule      uint32     `json:"feeSchedule"`
	Expiry           types.U64  `json:"expiry"`
	ListingTime      types.U64  `json:"listingTime"`
	SettlementWindow *types.U64 `json:"settlementWindow,omitempty"`
	Strike           string     `json:"strike"`
	PutCall          string     `json:"putCall"`
	Status           string     `json:"status"`
}

// PastInstrument represents a previously expired or delisted instrument.
type PastInstrument struct {
	Symbol         string     `json:"symbol"`
	Kind           string     `json:"kind"`
	Underlying     string     `json:"underlying"`
	Quote          string     `json:"quote"`
	Settlement     string     `json:"settlement"`
	Expiry         types.U64  `json:"expiry"`
	Strike         string     `json:"strike"`
	PutCall        string     `json:"putCall"`
	Tick           string     `json:"tick"`
	Lot            string     `json:"lot"`
	ContractSize   string     `json:"contractSize"`
	Status         *string    `json:"status"`
	StatusT        *types.U64 `json:"statusT"`
	LastInstrument uint32     `json:"lastInstrument"`
}

// InstrumentsAnswer is returned by GET /api/v1/instruments.
type InstrumentsAnswer struct {
	RunID       string                 `json:"runId,omitempty"`
	DefSeq      types.U64              `json:"defSeq"`
	Instruments []InstrumentDefinition `json:"instruments"`
	Past        []PastInstrument       `json:"past,omitempty"`
	FeedSeq     types.U64              `json:"feedSeq"`
	ReleaseT    types.U64              `json:"releaseT"`
}

// InstrumentAnswer is returned by GET /api/v1/instruments/{id}.
type InstrumentAnswer struct {
	Instrument InstrumentDefinition `json:"instrument"`
	FeedSeq    types.U64            `json:"feedSeq"`
	ReleaseT   types.U64            `json:"releaseT"`
}

// OptionForwardEntry is a forward price point inside RefSnapshot.
type OptionForwardEntry struct {
	Expiry types.U64 `json:"expiry"`
	EventT types.U64 `json:"eventT"`
	Value  string    `json:"value"`
}

// FixingEntry is a fixing price point inside RefSnapshot.
type FixingEntry struct {
	Expiry types.U64 `json:"expiry"`
	K      types.U64 `json:"k"`
	Value  string    `json:"value"`
}

// RefSnapshot holds the index, option forwards, and fixings snapshot.
type RefSnapshot struct {
	Type     string               `json:"type,omitempty"`
	FeedSeq  types.U64            `json:"feedSeq,omitempty"`
	ReleaseT types.U64            `json:"releaseT,omitempty"`
	RefSeq   types.U64            `json:"refSeq"`
	Index    *IndexPoint          `json:"index,omitempty"`
	Forwards []OptionForwardEntry `json:"forwards"`
	Fixings  []FixingEntry        `json:"fixings"`
}

// IndexPoint is the underlying index value.
type IndexPoint struct {
	EventT types.U64 `json:"eventT"`
	Value  string    `json:"value"`
	Stale  bool      `json:"stale"`
}

// SettlementPrice is a settlement price for an expiry.
type SettlementPrice struct {
	Expiry types.U64 `json:"expiry"`
	Price  string    `json:"price"`
}

// ReferenceAnswer is returned by GET /api/v1/reference.
type ReferenceAnswer struct {
	Reference   RefSnapshot       `json:"reference"`
	Settlements []SettlementPrice `json:"settlements"`
	FeedSeq     types.U64         `json:"feedSeq"`
	ReleaseT    types.U64         `json:"releaseT"`
}

// MarkGreeks holds an option's per-unit Black-76 Greeks at its mark price.
// IV is nil when the mark is at the intrinsic limit.
type MarkGreeks struct {
	Forward string  `json:"forward"`
	IV      *string `json:"iv,omitempty"`
	Delta   string  `json:"delta"`
	Gamma   string  `json:"gamma"`
	Vega    string  `json:"vega"`
	Theta   string  `json:"theta"`
}

// MarksOptions carries optional query parameters for GET /api/v1/marks.
type MarksOptions struct {
	// IncludeGreeks requests Black-76 option Greeks on each option mark row.
	// When false, includeGreeks is omitted from the query string.
	IncludeGreeks bool
}

// Mark represents an instrument's last mark price in GET /api/v1/marks.
type Mark struct {
	Instrument   uint32      `json:"instrument"`
	InstSeq      types.U64   `json:"instSeq"`
	Value        string      `json:"value"`
	OpenInterest *types.U64  `json:"openInterest"`
	Status       string      `json:"status"`
	Greeks       *MarkGreeks `json:"greeks,omitempty"`
}

// MarksAnswer is returned by GET /api/v1/marks.
type MarksAnswer struct {
	Marks    []Mark    `json:"marks"`
	FeedSeq  types.U64 `json:"feedSeq"`
	ReleaseT types.U64 `json:"releaseT"`
}

// Funding holds a published funding rate entry in GET /api/v1/funding/{id}.
type Funding struct {
	T        types.U64 `json:"t"`
	Rate     string    `json:"rate"`
	Premium  string    `json:"premium"`
	Interest string    `json:"interest"`
	Mark     string    `json:"mark"`
}

// PredictedFunding holds the predicted next funding rate.
type PredictedFunding struct {
	Rate         string    `json:"rate"`
	Premium      string    `json:"premium"`
	Interest     string    `json:"interest"`
	NextFundingT types.U64 `json:"nextFundingT"`
}

// FundingAnswer is returned by GET /api/v1/funding/{id}.
type FundingAnswer struct {
	Instrument uint32            `json:"instrument"`
	Funding    *Funding          `json:"funding"`
	Predicted  *PredictedFunding `json:"predicted"`
	FeedSeq    types.U64         `json:"feedSeq"`
	ReleaseT   types.U64         `json:"releaseT"`
}

// LevelOrder is one resting order in a book level's FIFO queue (ADR 0032).
type LevelOrder struct {
	OrderID types.U64 `json:"orderId"`
	Qty     types.U64 `json:"qty"`
}

// BookOptions carries optional query parameters for GET /api/v1/book/{id}.
type BookOptions struct {
	// Orders requests each price level's FIFO order queue (orders=true).
	// When false, orders is omitted from the query string.
	Orders bool
}

// BookLevel is one price level in an order book snapshot or delta.
type BookLevel struct {
	Side   string        `json:"side"`
	Price  types.Uint128 `json:"price"`
	Qty    types.U64     `json:"qty"`
	Orders []LevelOrder  `json:"orders,omitempty"`
}

// BookSnapshot is an L2 order book snapshot.
type BookSnapshot struct {
	Type       string      `json:"type,omitempty"`
	FeedSeq    types.U64   `json:"feedSeq,omitempty"`
	ReleaseT   types.U64   `json:"releaseT,omitempty"`
	Instrument uint32      `json:"instrument"`
	InstSeq    types.U64   `json:"instSeq"`
	Part       uint32      `json:"part"`
	LastPart   bool        `json:"lastPart"`
	Levels     []BookLevel `json:"levels"`
}

// BookAnswer is returned by GET /api/v1/book/{id}.
type BookAnswer struct {
	Book     BookSnapshot `json:"book"`
	FeedSeq  types.U64    `json:"feedSeq"`
	ReleaseT types.U64    `json:"releaseT"`
}

// Trade represents a public trade print in GET /api/v1/trades/{id}.
type Trade struct {
	TradeID   types.U64     `json:"tradeId"`
	Price     types.Uint128 `json:"price"`
	Qty       types.U64     `json:"qty"`
	TakerSide string        `json:"takerSide"`
}

// TradesAnswer is returned by GET /api/v1/trades/{id}.
type TradesAnswer struct {
	Instrument uint32    `json:"instrument"`
	Trades     []Trade   `json:"trades"`
	FeedSeq    types.U64 `json:"feedSeq"`
	ReleaseT   types.U64 `json:"releaseT"`
}

// Bar is an OHLCV candle bar in exact ticks and lots.
type Bar struct {
	T      types.U64     `json:"t"`
	Open   types.Uint128 `json:"open"`
	High   types.Uint128 `json:"high"`
	Low    types.Uint128 `json:"low"`
	Close  types.Uint128 `json:"close"`
	Volume types.U64     `json:"volume"`
	PQ     types.Uint128 `json:"pq"`
	Trades uint32        `json:"trades"`
}

// Gap describes a discontinuity in candle history.
type Gap struct {
	From     types.U64 `json:"from"`
	To       types.U64 `json:"to"`
	Reason   string    `json:"reason"`
	Releases types.U64 `json:"releases"`
}

// CandlesAnswer is returned by GET /api/v1/candles/{key}.
type CandlesAnswer struct {
	Instrument  *uint32       `json:"instrument"`
	Symbol      string        `json:"symbol,omitempty"`
	TF          string        `json:"tf"`
	Bars        []Bar         `json:"bars"`
	Older       bool          `json:"older"`
	InstSeq     types.U64     `json:"instSeq"`
	TradeID     types.U64     `json:"tradeId"`
	SinceT      types.U64     `json:"sinceT"`
	TotalVolume types.U64     `json:"totalVolume"`
	TotalPQ     types.Uint128 `json:"totalPq"`
	ViewSeq     *types.U64    `json:"viewSeq,omitempty"`
	Complete    *bool         `json:"complete,omitempty"`
	Dropped     *types.U64    `json:"dropped,omitempty"`
	RunID       string        `json:"runId,omitempty"`
	RunStart    *types.U64    `json:"runStart,omitempty"`
	Gaps        []Gap         `json:"gaps"`
	Segment     string        `json:"segment,omitempty"`
	FeedSeq     *types.U64    `json:"feedSeq,omitempty"`
	ReleaseT    *types.U64    `json:"releaseT,omitempty"`
}

// IndexBar is an OHLC index bar in exact decimal strings.
type IndexBar struct {
	T     types.U64 `json:"t"`
	Open  string    `json:"open"`
	High  string    `json:"high"`
	Low   string    `json:"low"`
	Close string    `json:"close"`
}

// IndexAnswer is returned by GET /api/v1/index.
type IndexAnswer struct {
	TF    string     `json:"tf"`
	Bars  []IndexBar `json:"bars"`
	Older bool       `json:"older"`
	Gaps  []Gap      `json:"gaps"`
}

// TriggerRow is an open trigger returned by GET /api/v1/triggers.
type TriggerRow struct {
	TriggerID    types.U64          `json:"triggerId"`
	ClOrdID      types.U64          `json:"clOrdId"`
	Session      uint32             `json:"session"`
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

// TriggersAnswer is returned by GET /api/v1/triggers.
type TriggersAnswer struct {
	Triggers []TriggerRow `json:"triggers"`
}

// EquityPoint is one point in the account equity time series.
type EquityPoint struct {
	T      types.U64    `json:"t"`
	Equity types.Int128 `json:"equity"`
}

// EquityAnswer is returned by GET /api/v1/equity.
type EquityAnswer struct {
	Equity []EquityPoint `json:"equity"`
}

// CandleQuery carries optional query parameters for /api/v1/candles/{key} and /api/v1/index.
type CandleQuery struct {
	TF      string
	From    *uint64
	To      *uint64
	Limit   *uint32
	Segment string
}

// OpenOrder is an active resting order returned by order endpoints.
type OpenOrder struct {
	OrderID      types.U64          `json:"orderId"`
	ClOrdID      types.U64          `json:"clOrdId"`
	Session      uint32             `json:"session"`
	Instrument   uint32             `json:"instrument"`
	Side         string             `json:"side"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	DisplayQty   types.U64          `json:"displayQty,omitempty"`
	Price        types.Uint128      `json:"price"`
	Leaves       types.U64          `json:"leaves"`
	CumQty       types.U64          `json:"cumQty"`
	Status       string             `json:"status"`
}

// OrdersAnswer is returned by GET /api/v1/orders.
type OrdersAnswer struct {
	Orders []OpenOrder `json:"orders"`
}

// NewOrderBody is the request body for POST /api/v1/orders.
type NewOrderBody struct {
	ClOrdID      types.U64          `json:"clOrdId"`
	Instrument   *uint32            `json:"instrument,omitempty"`
	Symbol       string             `json:"symbol,omitempty"`
	Side         string             `json:"side"`
	Qty          types.U64          `json:"qty"`
	OrdType      string             `json:"ordType"`
	Price        *types.Uint128     `json:"price,omitempty"`
	Tif          string             `json:"tif,omitempty"`
	PostOnly     bool               `json:"postOnly,omitempty"`
	ReduceOnly   bool               `json:"reduceOnly,omitempty"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	DisplayQty   types.U64          `json:"displayQty,omitempty"`
}

// ReplaceBody is the request body for PUT /api/v1/orders/{orderId} and PUT /api/v1/client-orders/{clOrdId}.
type ReplaceBody struct {
	Price types.Uint128 `json:"price"`
	Qty   types.U64     `json:"qty"`
}

// MassCancelQuery carries optional query parameters for DELETE /api/v1/orders.
type MassCancelQuery struct {
	Instrument *uint32
	Side       string // optional "buy" or "sell"
	Triggers   *bool
}

// OrderAnswer is returned by POST/PUT/DELETE order and trigger endpoints (HTTP 200 or 202).
type OrderAnswer struct {
	Outcome      string             `json:"outcome"`
	Reason       string             `json:"reason,omitempty"`
	Param        string             `json:"param,omitempty"`
	Detail       string             `json:"detail,omitempty"`
	OrderID      *types.U64         `json:"orderId,omitempty"`
	ClOrdID      *types.U64         `json:"clOrdId,omitempty"`
	TriggerID    *types.U64         `json:"triggerId,omitempty"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Status       string             `json:"status,omitempty"`
	CumQty       *types.U64         `json:"cumQty,omitempty"`
	Leaves       *types.U64         `json:"leaves,omitempty"`
	Reports      []json.RawMessage  `json:"reports"`
}

// MassCancelAnswer is returned by DELETE /api/v1/orders (HTTP 200 or 202).
type MassCancelAnswer struct {
	Outcome           string            `json:"outcome"`
	Reason            string            `json:"reason,omitempty"`
	Param             string            `json:"param,omitempty"`
	Detail            string            `json:"detail,omitempty"`
	Orders            *uint32           `json:"orders,omitempty"`
	TriggersCancelled *uint32           `json:"triggersCancelled,omitempty"`
	Reports           []json.RawMessage `json:"reports"`
}

// OrderView is returned by GET /api/v1/orders/{orderId} and GET /api/v1/client-orders/{clOrdId}.
type OrderView struct {
	Order   *OpenOrder        `json:"order"`
	Reports []json.RawMessage `json:"reports"`
}

// PlaceTriggerBody is the request body for POST /api/v1/triggers.
type PlaceTriggerBody struct {
	ClOrdID    types.U64      `json:"clOrdId"`
	Instrument uint32         `json:"instrument"`
	Side       string         `json:"side"`
	Qty        types.U64      `json:"qty"`
	Source     string         `json:"source"`
	Op         string         `json:"op"`
	Level      types.Uint128  `json:"level"`
	OrdType    string         `json:"ordType"`
	Price      *types.Uint128 `json:"price,omitempty"`
	Tif        string         `json:"tif,omitempty"`
	ReduceOnly bool           `json:"reduceOnly,omitempty"`
	// OCO is a shared OCO group identifier across sibling trigger legs (nil or 0 if none).
	// Manually cancelling one leg does not cancel the other leg.
	OCO          *types.U64         `json:"oco,omitempty"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
}

// FillsQuery carries optional query parameters for GET /api/v1/fills.
type FillsQuery struct {
	From  *uint64
	Limit *uint32
	ADL   *bool
	RunID string
}

// FillsAnswer is returned by GET /api/v1/fills.
type FillsAnswer struct {
	RunID   string            `json:"runId,omitempty"`
	Fills   []json.RawMessage `json:"fills"`
	Through types.U64         `json:"through"`
	Latest  types.U64         `json:"latest"`
	Oldest  *types.U64        `json:"oldest,omitempty"`
}

// SessionAnswer is returned by GET /api/v1/session and DELETE /api/v1/session.
type SessionAnswer struct {
	Session *uint32 `json:"session"`
	Cod     *string `json:"cod"`
	Closed  *bool   `json:"closed,omitempty"`
}

// ClosedTotals holds cumulative realised PnL, fees, and funding from closed positions in the current run.
type ClosedTotals struct {
	Realised types.Int128 `json:"realised"`
	Fees     types.Int128 `json:"fees"`
	Funding  types.Int128 `json:"funding"`
}

// PositionMargin holds one position's initial and maintenance margin under the M2 rule.
type PositionMargin struct {
	Instrument uint32       `json:"instrument"`
	IM         types.Int128 `json:"im"`
	MM         types.Int128 `json:"mm"`
}

// CollateralTotals holds account-level collateral and margin totals.
type CollateralTotals struct {
	Seq        types.U64     `json:"seq"`
	T          types.U64     `json:"t"`
	Cash       types.Int128  `json:"cash"`
	XYZ        types.Int128  `json:"xyz"`
	Equity     types.Int128  `json:"equity"`
	Collateral types.Int128  `json:"collateral"`
	IM         types.Int128  `json:"im"`
	MM         types.Int128  `json:"mm"`
	Closed     *ClosedTotals `json:"closed,omitempty"`
}

// Liquidation describes the latest account liquidation state.
type Liquidation struct {
	State   string    `json:"state"`
	Outcome string    `json:"outcome"`
	Seq     types.U64 `json:"seq"`
	T       types.U64 `json:"t"`
}

// SettledRow describes a settled expiry position row for the account.
type SettledRow struct {
	Seq          types.U64          `json:"seq"`
	T            types.U64          `json:"t"`
	Instrument   uint32             `json:"instrument"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Lots         types.I64          `json:"lots"`
	Price        string             `json:"price"`
	Cash         types.Int128       `json:"cash"`
	AtRunStart   string             `json:"atRunStart,omitempty"`
}

// Greeks holds first- and second-order option sensitivities as exact decimal strings.
type Greeks struct {
	Delta string `json:"delta"`
	Gamma string `json:"gamma"`
	Vega  string `json:"vega"`
	Theta string `json:"theta"`
}

// PositionGreeks holds option pricing and sensitivity data for a position.
type PositionGreeks struct {
	Forward  string  `json:"forward"`
	IV       *string `json:"iv,omitempty"`
	Unit     Greeks  `json:"unit"`
	Position Greeks  `json:"position"`
}

// UnderlyingGreeks holds aggregated Greeks for one underlying asset.
type UnderlyingGreeks struct {
	Underlying string `json:"underlying"`
	Delta      string `json:"delta"`
	Gamma      string `json:"gamma"`
	Vega       string `json:"vega"`
	Theta      string `json:"theta"`
}

// PositionView represents a single open account position with optional mark, margin, and Greeks.
type PositionView struct {
	PositionID   string             `json:"positionId"`
	Instrument   uint32             `json:"instrument"`
	PositionSide types.PositionSide `json:"positionSide,omitempty"`
	Lots         types.I64          `json:"lots"`
	Basis        types.Int128       `json:"basis"`
	Realised     types.Int128       `json:"realised"`
	Fees         types.Int128       `json:"fees"`
	Funding      types.Int128       `json:"funding"`
	EntryPrice   *string            `json:"entryPrice,omitempty"`
	Mark         *string            `json:"mark,omitempty"`
	UPnL         *types.Int128      `json:"upnl,omitempty"`
	IM           *types.Int128      `json:"im,omitempty"`
	MM           *types.Int128      `json:"mm,omitempty"`
	Greeks       *PositionGreeks    `json:"greeks,omitempty"`
}

// AccountPreviousRun summarizes realised PnL, fees, and funding from the previous run.
type AccountPreviousRun struct {
	RunID    string       `json:"runId"`
	Realised types.Int128 `json:"realised"`
	Fees     types.Int128 `json:"fees"`
	Funding  types.Int128 `json:"funding"`
}

// PositionModeBody is the request and response body for GET and PUT /api/v1/account/position-mode.
type PositionModeBody struct {
	Mode types.PositionMode `json:"mode"`
}

// AccountAnswer is returned by GET /api/v1/account.
type AccountAnswer struct {
	Seq           types.U64           `json:"seq"`
	T             types.U64           `json:"t"`
	PositionMode  types.PositionMode  `json:"positionMode,omitempty"`
	PositionCount uint64              `json:"positionCount"`
	Collateral    *CollateralTotals   `json:"collateral"`
	Liquidation   *Liquidation        `json:"liquidation"`
	Settled       []SettledRow        `json:"settled"`
	PreviousRun   *AccountPreviousRun `json:"previousRun,omitempty"`
}

// PositionsParams carries optional query parameters for GET /api/v1/positions.
type PositionsParams struct {
	Instrument    *uint32
	Underlying    string
	Kind          string
	PositionIDs   []string
	IDs           string
	Limit         *uint32
	Cursor        string
	IncludeGreeks *bool
}

// PositionsAnswer is returned by GET /api/v1/positions.
type PositionsAnswer struct {
	Seq       types.U64          `json:"seq"`
	T         types.U64          `json:"t"`
	Positions []PositionView     `json:"positions"`
	Next      *string            `json:"next"`
	Missing   []string           `json:"missing,omitempty"`
	Greeks    []UnderlyingGreeks `json:"greeks,omitempty"`
}

// PositionAnswer is returned by GET /api/v1/positions/{positionId}.
type PositionAnswer struct {
	Seq      types.U64    `json:"seq"`
	T        types.U64    `json:"t"`
	Position PositionView `json:"position"`
}
