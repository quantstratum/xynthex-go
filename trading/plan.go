// SPDX-License-Identifier: MIT

// Package trading provides protocol-agnostic composite trading planners and
// high-level REST and WebSocket orchestration for closing positions,
// cancelling account orders across sessions, placing TP/SL OCO triggers,
// replacing triggers safely, and explicitly re-placing trigger groups.
//
// Important venue semantics:
//   - A trigger can only be cancelled from the same session that placed it
//     (the WebSocket session that placed it, or the REST session if placed
//     via REST).
//   - The oco field is a shared OCO group identifier across sibling trigger
//     legs (0 if none). Manually cancelling one leg of an OCO pair does not
//     cancel the other leg; only a firing leg causes the venue to cancel the
//     rest of the OCO group.
//   - PlaceTriggersAgain is strictly opt-in and never runs automatically.
package trading

import (
	"errors"
	"fmt"
	"strings"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
	"github.com/quantstratum/xynthex-go/ws"
)

// Validation errors returned by planners and composite trading actions.
var (
	ErrNilClient             = errors.New("trading: nil client")
	ErrZeroPosition          = errors.New("trading: no position to protect")
	ErrMissingTpSl           = errors.New("trading: at least one of take profit or stop loss level is required")
	ErrZeroTriggerLevel      = errors.New("trading: trigger level must be greater than zero")
	ErrInvalidQty            = errors.New("trading: invalid trigger quantity")
	ErrInvalidGroupSize      = errors.New("trading: trigger group must have 1 or 2 legs")
	ErrNotReduceOnly         = errors.New("trading: all replacement triggers must be reduce-only")
	ErrAmbiguousPositionSide = errors.New("trading: ambiguous position_side")
)

// PositionKey uniquely identifies a position leg in both one-way and hedge modes.
type PositionKey struct {
	Instrument   uint32
	PositionSide types.PositionSide
}

// Position identifies a signed position in lots on an instrument (and leg in hedge mode).
type Position struct {
	PositionID   string
	Instrument   uint32
	PositionSide types.PositionSide
	Lots         int64
}

// Key returns the (Instrument, PositionSide) key for this position so hedge-mode
// long and short legs never collide in local position maps.
func (p Position) Key() PositionKey {
	return PositionKey{
		Instrument:   p.Instrument,
		PositionSide: p.PositionSide,
	}
}

// PositionFromREST converts a rest.PositionView into a Position.
func PositionFromREST(p rest.PositionView) Position {
	return Position{
		PositionID:   p.PositionID,
		Instrument:   p.Instrument,
		PositionSide: p.PositionSide,
		Lots:         int64(p.Lots),
	}
}

// PositionFromWS converts a ws.SnapshotPosition into a Position.
func PositionFromWS(p ws.SnapshotPosition) Position {
	return Position{
		PositionID:   p.PositionID,
		Instrument:   p.Instrument,
		PositionSide: p.PositionSide,
		Lots:         int64(p.Lots),
	}
}

// PositionFromWSUpdate converts a ws.PositionMsg update into a Position.
func PositionFromWSUpdate(p *ws.PositionMsg) Position {
	if p == nil {
		return Position{}
	}
	return Position{
		PositionID:   p.PositionID,
		Instrument:   p.Instrument,
		PositionSide: p.PositionSide,
		Lots:         int64(p.Lots),
	}
}

// InstrumentMeta carries the instrument fields required for close planning.
type InstrumentMeta struct {
	Instrument uint32
	Symbol     string
	Kind       string
	MinQty     uint64
	MaxQty     uint64
}

// InstrumentMetaFromDef converts a rest.InstrumentDefinition into InstrumentMeta.
func InstrumentMetaFromDef(d rest.InstrumentDefinition) InstrumentMeta {
	return InstrumentMeta{
		Instrument: d.Instrument,
		Symbol:     d.Symbol,
		Kind:       d.Kind,
		MinQty:     uint64(d.MinQty),
		MaxQty:     uint64(d.MaxQty),
	}
}

// CloseSkipReason classifies why a position was skipped during close planning.
type CloseSkipReason string

const (
	CloseSkipFlatPosition      CloseSkipReason = "flat_position"
	CloseSkipUnknownInstrument CloseSkipReason = "unknown_instrument"
	CloseSkipSpotInstrument    CloseSkipReason = "spot_instrument"
	CloseSkipExceedsMaxQty     CloseSkipReason = "exceeds_max_qty"
)

// CloseOrderTicket is a planned reduce-only market close order.
type CloseOrderTicket struct {
	Instrument   uint32
	Side         types.Side
	PositionSide types.PositionSide
	Qty          uint64
	ReduceOnly   bool
}

// SkippedPosition explains why a position was not converted into close orders.
type SkippedPosition struct {
	Instrument   uint32
	PositionSide types.PositionSide
	Symbol       string
	Lots         int64
	Reason       CloseSkipReason
	Detail       string
}

// CloseOptions configures close planning and execution.
type CloseOptions struct {
	// SplitOversize splits positions larger than MaxQty into multiple
	// MaxQty orders plus a remainder instead of skipping them.
	SplitOversize bool
	// InstrumentFilter, when non-nil, restricts CloseAll planning and
	// execution to a single instrument ID.
	InstrumentFilter *uint32
	// PositionSide, when non-empty, restricts planning and execution to the
	// named hedge-mode leg ("long" or "short").
	PositionSide types.PositionSide
}

// CloseAllPlan holds the planned close order tickets and any skipped positions.
type CloseAllPlan struct {
	Tickets []CloseOrderTicket
	Skipped []SkippedPosition
}

// TriggerTicket is a protocol-agnostic conditional trigger order ticket.
//
// For market child triggers:
//   - REST omits price and tif.
//   - WebSocket sends price "0" and tif "".
type TriggerTicket struct {
	Instrument   uint32
	Side         types.Side
	PositionSide types.PositionSide
	Qty          uint64
	Source       types.TriggerSource
	Op           types.TriggerOp
	Level        types.Uint128
	OrdType      types.OrdType
	Price        types.Uint128
	Tif          string
	ReduceOnly   bool
}

// TpSlRequest configures BuildTpSlTickets and PlaceTpSl.
type TpSlRequest struct {
	Instrument   uint32
	PositionSide types.PositionSide
	PositionLots int64
	TakeProfit   *types.Uint128
	StopLoss     *types.Uint128
	// Source defaults to types.TriggerSourceMark when nil.
	Source *types.TriggerSource
	// Qty defaults to |PositionLots| when nil.
	Qty *uint64
	// MaxQty, when non-nil and greater than zero, enforces qty <= *MaxQty.
	MaxQty *uint64
}

// CloseOrderAttempt records an accepted close order.
type CloseOrderAttempt struct {
	Ticket  CloseOrderTicket
	ClOrdID uint64
	OrderID uint64
	Status  string
}

// CloseOrderFailure records a failed or rejected close order.
type CloseOrderFailure struct {
	Ticket  CloseOrderTicket
	ClOrdID uint64
	Reason  string
	Err     error
}

// ClosePositionResult is returned by ClosePosition.
type ClosePositionResult struct {
	Sent     []CloseOrderAttempt
	Skipped  *SkippedPosition
	Failures []CloseOrderFailure
}

// CloseAllResult is returned by CloseAllPositions.
type CloseAllResult struct {
	Sent     []CloseOrderAttempt
	Skipped  []SkippedPosition
	Failures []CloseOrderFailure
}

// CancelAllOptions configures CancelAllOrders.
type CancelAllOptions struct {
	Instrument *uint32
	Triggers   bool
}

// CancelFailure records a failure cancelling a specific order (or a mass
// cancel failure when OrderID is 0).
type CancelFailure struct {
	OrderID uint64
	Reason  string
	Err     error
}

// CancelAllResult is returned by CancelAllOrders.
type CancelAllResult struct {
	MassCancelledCount  uint32
	OwnSessionOrders    []uint64
	IndividualCancelled []uint64
	Failures            []CancelFailure
}

// PlacedTrigger records an accepted trigger leg.
type PlacedTrigger struct {
	Ticket    TriggerTicket
	ClOrdID   uint64
	TriggerID uint64
	// OCO is the shared OCO group identifier across sibling legs (0 if none).
	OCO uint64
}

// RejectedTriggerLeg records a trigger leg that was rejected or failed.
type RejectedTriggerLeg struct {
	LegIndex int
	Ticket   TriggerTicket
	ClOrdID  uint64
	Reason   string
	Err      error
}

// RollbackFailure records a failure cancelling a sibling or old trigger.
type RollbackFailure struct {
	ClOrdID uint64
	Reason  string
	Err     error
}

// TpSlResult is returned by PlaceTpSl.
//
// OCOGroup is a shared group identifier across sibling legs (equal to the
// first leg's ClOrdID for a 2-leg pair, or 0 for a single leg). Manually
// cancelling one leg does not cancel the other leg.
type TpSlResult struct {
	OCOGroup       uint64
	Placed         []PlacedTrigger
	RolledBack     []uint64
	RejectedLeg    *RejectedTriggerLeg
	RollbackErrors []RollbackFailure
}

// ReplaceTriggersResult is returned by ReplaceTriggers.
//
// New ReduceOnly triggers are always placed first. Old triggers are cancelled
// only when every new trigger is accepted; otherwise any accepted new sibling
// leg is rolled back and old triggers remain intact (OldKept is true).
type ReplaceTriggersResult struct {
	OCOGroup        uint64
	PlacedNew       []PlacedTrigger
	CancelledOld    []uint64
	OldKept         bool
	RejectedReason  string
	RollbackErrors  []RollbackFailure
	CancelOldErrors []RollbackFailure
}

// PlaceAgainGroupResult records the outcome of re-placing one trigger group.
type PlaceAgainGroupResult struct {
	GroupIndex     int
	OCOGroup       uint64
	Placed         []PlacedTrigger
	RolledBack     []uint64
	Reason         string
	Err            error
	RollbackErrors []RollbackFailure
}

func absInt64(v int64) uint64 {
	if v >= 0 {
		return uint64(v)
	}
	return uint64(-(v + 1)) + 1
}

// PlanClosePosition deterministically plans market reduce-only close orders
// for a single position using exact integer arithmetic.
//
// Dust positions (|Lots| < MinQty) are allowed because the venue admits dust
// closes at market. Spot instruments are skipped. Oversize positions
// (|Lots| > MaxQty when MaxQty > 0) are skipped unless splitOversize is true,
// in which case the position is split into MaxQty chunks plus any remainder.
func PlanClosePosition(pos Position, meta *InstrumentMeta, splitOversize bool) ([]CloseOrderTicket, *SkippedPosition) {
	symbol := ""
	if meta != nil {
		symbol = meta.Symbol
	}
	if pos.Lots == 0 {
		return nil, &SkippedPosition{
			Instrument:   pos.Instrument,
			PositionSide: pos.PositionSide,
			Symbol:       symbol,
			Lots:         0,
			Reason:       CloseSkipFlatPosition,
			Detail:       "position is flat",
		}
	}
	if meta == nil {
		return nil, &SkippedPosition{
			Instrument:   pos.Instrument,
			PositionSide: pos.PositionSide,
			Lots:         pos.Lots,
			Reason:       CloseSkipUnknownInstrument,
			Detail:       "instrument metadata not found",
		}
	}
	if strings.EqualFold(meta.Kind, "spot") {
		return nil, &SkippedPosition{
			Instrument:   pos.Instrument,
			PositionSide: pos.PositionSide,
			Symbol:       meta.Symbol,
			Lots:         pos.Lots,
			Reason:       CloseSkipSpotInstrument,
			Detail:       "spot instruments are excluded from position close",
		}
	}

	side := types.SideSell
	if pos.Lots < 0 {
		side = types.SideBuy
	}
	size := absInt64(pos.Lots)

	if meta.MaxQty > 0 && size > meta.MaxQty {
		if !splitOversize {
			return nil, &SkippedPosition{
				Instrument:   pos.Instrument,
				PositionSide: pos.PositionSide,
				Symbol:       meta.Symbol,
				Lots:         pos.Lots,
				Reason:       CloseSkipExceedsMaxQty,
				Detail:       "position exceeds max order size; close from ticket or enable split_oversize",
			}
		}
		chunks := size / meta.MaxQty
		rem := size % meta.MaxQty
		total := chunks
		if rem > 0 {
			total++
		}
		tickets := make([]CloseOrderTicket, 0, total)
		for i := uint64(0); i < chunks; i++ {
			tickets = append(tickets, CloseOrderTicket{
				Instrument:   pos.Instrument,
				Side:         side,
				PositionSide: pos.PositionSide,
				Qty:          meta.MaxQty,
				ReduceOnly:   true,
			})
		}
		if rem > 0 {
			tickets = append(tickets, CloseOrderTicket{
				Instrument:   pos.Instrument,
				Side:         side,
				PositionSide: pos.PositionSide,
				Qty:          rem,
				ReduceOnly:   true,
			})
		}
		return tickets, nil
	}

	return []CloseOrderTicket{
		{
			Instrument:   pos.Instrument,
			Side:         side,
			PositionSide: pos.PositionSide,
			Qty:          size,
			ReduceOnly:   true,
		},
	}, nil
}

// PlanCloseInstrument selects the single open position for instrumentID from
// positions (filtered by opts.PositionSide when non-empty) and plans its
// reduce-only market close order(s).
//
// In hedge mode, if more than one open leg (Lots != 0) exists for instrumentID
// and opts.PositionSide is empty, PlanCloseInstrument returns an error wrapping
// ErrAmbiguousPositionSide naming the instrument and asking for position_side,
// with no tickets. When only one leg is open (or in one-way mode), calling
// without opts.PositionSide plans the close for that leg.
func PlanCloseInstrument(instrumentID uint32, positions []Position, meta *InstrumentMeta, opts CloseOptions) ([]CloseOrderTicket, *SkippedPosition, error) {
	var open []Position
	for _, p := range positions {
		if p.Instrument != instrumentID {
			continue
		}
		if opts.PositionSide != "" && p.PositionSide != opts.PositionSide {
			continue
		}
		if p.Lots != 0 {
			open = append(open, p)
		}
	}
	if opts.PositionSide == "" && len(open) > 1 {
		instLabel := fmt.Sprintf("%d", instrumentID)
		if meta != nil && meta.Symbol != "" {
			instLabel = meta.Symbol
		}
		return nil, nil, fmt.Errorf("%w: multiple hedge legs open for instrument %s; specify position_side", ErrAmbiguousPositionSide, instLabel)
	}
	if len(open) == 0 {
		pos := Position{Instrument: instrumentID, PositionSide: opts.PositionSide, Lots: 0}
		_, skipped := PlanClosePosition(pos, meta, opts.SplitOversize)
		return nil, skipped, nil
	}
	tickets, skipped := PlanClosePosition(open[0], meta, opts.SplitOversize)
	return tickets, skipped, nil
}

// PlanCloseAll plans reduce-only market close orders across a slice of
// positions, applying opts.InstrumentFilter and opts.SplitOversize.
func PlanCloseAll(positions []Position, instruments map[uint32]InstrumentMeta, opts CloseOptions) CloseAllPlan {
	var plan CloseAllPlan
	for _, pos := range positions {
		if opts.InstrumentFilter != nil && pos.Instrument != *opts.InstrumentFilter {
			continue
		}
		if opts.PositionSide != "" && pos.PositionSide != opts.PositionSide {
			continue
		}
		var metaPtr *InstrumentMeta
		if instruments != nil {
			if m, ok := instruments[pos.Instrument]; ok {
				metaCopy := m
				metaPtr = &metaCopy
			}
		}
		tickets, skipped := PlanClosePosition(pos, metaPtr, opts.SplitOversize)
		if skipped != nil {
			plan.Skipped = append(plan.Skipped, *skipped)
			continue
		}
		plan.Tickets = append(plan.Tickets, tickets...)
	}
	return plan
}

// BuildTpSlTickets builds 1 or 2 reduce-only market TriggerTickets (take
// profit first if provided, then stop loss if provided) matching Xynthex
// trigger operator rules for long and short positions.
func BuildTpSlTickets(req TpSlRequest) ([]TriggerTicket, error) {
	if req.PositionLots == 0 {
		return nil, ErrZeroPosition
	}
	if req.TakeProfit != nil && req.TakeProfit.IsZero() {
		return nil, fmt.Errorf("%w: take profit level is zero", ErrZeroTriggerLevel)
	}
	if req.StopLoss != nil && req.StopLoss.IsZero() {
		return nil, fmt.Errorf("%w: stop loss level is zero", ErrZeroTriggerLevel)
	}
	hasTP := req.TakeProfit != nil
	hasSL := req.StopLoss != nil
	if !hasTP && !hasSL {
		return nil, ErrMissingTpSl
	}

	posSize := absInt64(req.PositionLots)
	qty := posSize
	if req.Qty != nil {
		if *req.Qty == 0 {
			return nil, fmt.Errorf("%w: quantity must be greater than zero", ErrInvalidQty)
		}
		if *req.Qty > posSize {
			return nil, fmt.Errorf("%w: quantity %d exceeds position size %d", ErrInvalidQty, *req.Qty, posSize)
		}
		qty = *req.Qty
	}
	if req.MaxQty != nil && *req.MaxQty > 0 && qty > *req.MaxQty {
		return nil, fmt.Errorf("%w: quantity %d exceeds max order size %d", ErrInvalidQty, qty, *req.MaxQty)
	}

	source := types.TriggerSourceMark
	if req.Source != nil {
		source = *req.Source
	}

	side := types.SideSell
	tpOp := types.TriggerOpAtOrAbove
	slOp := types.TriggerOpAtOrBelow
	if req.PositionLots < 0 {
		side = types.SideBuy
		tpOp = types.TriggerOpAtOrBelow
		slOp = types.TriggerOpAtOrAbove
	}

	tickets := make([]TriggerTicket, 0, 2)
	if hasTP {
		tickets = append(tickets, TriggerTicket{
			Instrument:   req.Instrument,
			Side:         side,
			PositionSide: req.PositionSide,
			Qty:          qty,
			Source:       source,
			Op:           tpOp,
			Level:        *req.TakeProfit,
			OrdType:      types.OrdTypeMarket,
			Price:        types.Uint128{},
			Tif:          "",
			ReduceOnly:   true,
		})
	}
	if hasSL {
		tickets = append(tickets, TriggerTicket{
			Instrument:   req.Instrument,
			Side:         side,
			PositionSide: req.PositionSide,
			Qty:          qty,
			Source:       source,
			Op:           slOp,
			Level:        *req.StopLoss,
			OrdType:      types.OrdTypeMarket,
			Price:        types.Uint128{},
			Tif:          "",
			ReduceOnly:   true,
		})
	}
	return tickets, nil
}
