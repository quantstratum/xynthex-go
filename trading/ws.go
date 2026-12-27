// SPDX-License-Identifier: MIT

package trading

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
	"github.com/quantstratum/xynthex-go/ws"
)

// WsTraderOptions configures a WsTrader.
type WsTraderOptions struct {
	// StartReqID sets the first reqId allocated (defaults to 1 when 0).
	StartReqID uint64
	// StartClOrdID sets the first clOrdId allocated (defaults to 1 when 0).
	StartClOrdID uint64
	// OnMessage, when non-nil, receives unrelated server frames read while
	// awaiting a request response (for example heartbeats or market updates).
	OnMessage func(ws.ServerMessage)
}

// WsTrader orchestrates composite trading actions over *ws.Client with
// monotonic reqId and clOrdId counters.
//
// Important venue semantics:
//   - WebSocket market orders send price "0" and tif "ioc".
//   - WebSocket market child triggers send price "0" and tif "" (empty string).
//   - A trigger can only be cancelled from the same session that placed it.
//   - Manually cancelling one leg of an OCO pair does not cancel the other leg.
//   - PlaceTriggersAgain is strictly opt-in and never runs automatically.
type WsTrader struct {
	client    *ws.Client
	reqID     atomic.Uint64
	clOrdID   atomic.Uint64
	opMu      sync.Mutex
	onMessage func(ws.ServerMessage)
}

// NewWsTrader creates a WsTrader wrapping client.
func NewWsTrader(client *ws.Client, opts *WsTraderOptions) *WsTrader {
	t := &WsTrader{client: client}
	if opts != nil {
		if opts.StartReqID > 0 {
			t.reqID.Store(opts.StartReqID - 1)
		}
		if opts.StartClOrdID > 0 {
			t.clOrdID.Store(opts.StartClOrdID - 1)
		}
		t.onMessage = opts.OnMessage
	}
	return t
}

// NextReqID allocates and returns the next monotonic WebSocket request ID.
func (t *WsTrader) NextReqID() uint64 {
	return t.reqID.Add(1)
}

// NextClOrdID allocates and returns the next monotonic client order ID.
func (t *WsTrader) NextClOrdID() uint64 {
	return t.clOrdID.Add(1)
}

func (t *WsTrader) checkClient() error {
	if t == nil || t.client == nil {
		return ErrNilClient
	}
	return nil
}

func formatWsReject(reason, text string) string {
	if reason == "" {
		if text != "" {
			return text
		}
		return "rejected"
	}
	if text != "" {
		return reason + ": " + text
	}
	return reason
}

func (t *WsTrader) awaitOrderAck(ctx context.Context, reqID uint64) (orderID uint64, status string, rejectReason string, err error) {
	for {
		msg, rErr := t.client.ReadMessage(ctx)
		if rErr != nil {
			return 0, "", "", rErr
		}
		switch m := msg.(type) {
		case *ws.OrderAcceptedMsg:
			if uint64(m.ReqRef) == reqID {
				return uint64(m.OrderID), m.Status, "", nil
			}
		case *ws.OrderRejectedMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, "", formatWsReject(m.Reason, m.Text), nil
			}
		case *ws.EdgeRejectMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, "", formatWsReject(m.Reason, m.Text), nil
			}
		}
		if t.onMessage != nil {
			t.onMessage(msg)
		}
	}
}

func (t *WsTrader) awaitMassCancelAck(ctx context.Context, reqID uint64) (orders uint32, rejectReason string, err error) {
	for {
		msg, rErr := t.client.ReadMessage(ctx)
		if rErr != nil {
			return 0, "", rErr
		}
		switch m := msg.(type) {
		case *ws.MassCancelReportMsg:
			if uint64(m.ReqRef) == reqID {
				return m.Orders, "", nil
			}
		case *ws.MassCancelRejectedMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, formatWsReject(m.Reason, ""), nil
			}
		case *ws.EdgeRejectMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, formatWsReject(m.Reason, m.Text), nil
			}
		}
		if t.onMessage != nil {
			t.onMessage(msg)
		}
	}
}

func (t *WsTrader) awaitCancelOrderAck(ctx context.Context, reqID, orderID uint64) (rejectReason string, err error) {
	for {
		msg, rErr := t.client.ReadMessage(ctx)
		if rErr != nil {
			return "", rErr
		}
		switch m := msg.(type) {
		case *ws.OrderDoneMsg:
			if uint64(m.OrderID) == orderID {
				return "", nil
			}
		case *ws.CancelRejectedMsg:
			if uint64(m.ReqRef) == reqID || uint64(m.OrderID) == orderID {
				return formatWsReject(m.Reason, ""), nil
			}
		case *ws.EdgeRejectMsg:
			if uint64(m.ReqRef) == reqID {
				return formatWsReject(m.Reason, m.Text), nil
			}
		}
		if t.onMessage != nil {
			t.onMessage(msg)
		}
	}
}

func (t *WsTrader) awaitPlaceTriggerAck(ctx context.Context, reqID uint64) (triggerID uint64, rejectReason string, err error) {
	for {
		msg, rErr := t.client.ReadMessage(ctx)
		if rErr != nil {
			return 0, "", rErr
		}
		switch m := msg.(type) {
		case *ws.TriggerAcceptedMsg:
			if uint64(m.ReqRef) == reqID {
				return uint64(m.TriggerID), "", nil
			}
		case *ws.TriggerRejectedMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, formatWsReject(m.Reason, ""), nil
			}
		case *ws.EdgeRejectMsg:
			if uint64(m.ReqRef) == reqID {
				return 0, formatWsReject(m.Reason, m.Text), nil
			}
		}
		if t.onMessage != nil {
			t.onMessage(msg)
		}
	}
}

func (t *WsTrader) awaitCancelTriggerAck(ctx context.Context, reqID uint64) (rejectReason string, err error) {
	for {
		msg, rErr := t.client.ReadMessage(ctx)
		if rErr != nil {
			return "", rErr
		}
		switch m := msg.(type) {
		case *ws.TriggerCancelledMsg:
			if uint64(m.ReqRef) == reqID {
				return "", nil
			}
		case *ws.TriggerRejectedMsg:
			if uint64(m.ReqRef) == reqID {
				return formatWsReject(m.Reason, ""), nil
			}
		case *ws.EdgeRejectMsg:
			if uint64(m.ReqRef) == reqID {
				return formatWsReject(m.Reason, m.Text), nil
			}
		}
		if t.onMessage != nil {
			t.onMessage(msg)
		}
	}
}

func (t *WsTrader) submitCloseTickets(ctx context.Context, tickets []CloseOrderTicket) ([]CloseOrderAttempt, []CloseOrderFailure) {
	var sent []CloseOrderAttempt
	var failures []CloseOrderFailure
	for _, ticket := range tickets {
		reqID := t.NextReqID()
		clOrdID := t.NextClOrdID()
		// WebSocket market orders send price "0" and tif "ioc".
		req := ws.NewOrderReq{
			ReqID:        types.U64(reqID),
			ClOrdID:      types.U64(clOrdID),
			Instrument:   ticket.Instrument,
			Side:         ticket.Side.WSString(),
			Qty:          types.U64(ticket.Qty),
			OrdType:      types.OrdTypeMarket.WSString(),
			Price:        types.Uint128{},
			Tif:          types.TifIOC.WSString(),
			ReduceOnly:   ticket.ReduceOnly,
			PositionSide: ticket.PositionSide,
		}
		if err := t.client.NewOrder(ctx, req); err != nil {
			failures = append(failures, CloseOrderFailure{
				Ticket:  ticket,
				ClOrdID: clOrdID,
				Reason:  err.Error(),
				Err:     err,
			})
			continue
		}
		orderID, status, rejectReason, err := t.awaitOrderAck(ctx, reqID)
		if err != nil {
			failures = append(failures, CloseOrderFailure{
				Ticket:  ticket,
				ClOrdID: clOrdID,
				Reason:  err.Error(),
				Err:     err,
			})
			continue
		}
		if rejectReason != "" {
			failures = append(failures, CloseOrderFailure{
				Ticket:  ticket,
				ClOrdID: clOrdID,
				Reason:  rejectReason,
			})
			continue
		}
		sent = append(sent, CloseOrderAttempt{
			Ticket:  ticket,
			ClOrdID: clOrdID,
			OrderID: orderID,
			Status:  status,
		})
	}
	return sent, failures
}

// ClosePosition plans and submits reduce-only market close order(s) for a
// single position over WebSocket (sending price "0" and tif "ioc"), awaiting
// each order's acceptance or rejection.
//
// Because ClosePosition operates on a single Position value, use
// CloseInstrumentPosition when selecting from a slice of account positions in
// hedge mode so ambiguous dual-leg closes return ErrAmbiguousPositionSide
// instead of closing both legs. If opts.PositionSide is set and does not match
// pos.PositionSide, ClosePosition skips the position as flat and sends no order.
func (t *WsTrader) ClosePosition(ctx context.Context, pos Position, meta *InstrumentMeta, opts CloseOptions) (*ClosePositionResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	tickets, skipped, err := PlanCloseInstrument(pos.Instrument, []Position{pos}, meta, opts)
	if err != nil {
		return nil, err
	}
	if skipped != nil {
		return &ClosePositionResult{Skipped: skipped}, nil
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	sent, failures := t.submitCloseTickets(ctx, tickets)
	return &ClosePositionResult{
		Sent:     sent,
		Failures: failures,
	}, nil
}

// CloseInstrumentPosition selects the single open position for instrumentID
// from positions, plans reduce-only market close order(s), and submits them
// over WebSocket (sending price "0" and tif "ioc"), awaiting each order's
// acceptance or rejection.
//
// In hedge mode, if more than one open leg exists for instrumentID and
// opts.PositionSide is empty, CloseInstrumentPosition returns an error wrapping
// ErrAmbiguousPositionSide naming the instrument and asking for position_side,
// and sends no order. When only one leg is open (or in one-way mode), calling
// without opts.PositionSide closes that leg. To close all open legs on purpose,
// use CloseAllPositions.
func (t *WsTrader) CloseInstrumentPosition(ctx context.Context, instrumentID uint32, positions []Position, meta *InstrumentMeta, opts CloseOptions) (*ClosePositionResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	tickets, skipped, err := PlanCloseInstrument(instrumentID, positions, meta, opts)
	if err != nil {
		return nil, err
	}
	if skipped != nil {
		return &ClosePositionResult{Skipped: skipped}, nil
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	sent, failures := t.submitCloseTickets(ctx, tickets)
	return &ClosePositionResult{
		Sent:     sent,
		Failures: failures,
	}, nil
}

// CloseAllPositions plans and submits reduce-only market close orders across
// positions over WebSocket, applying opts.InstrumentFilter and
// opts.SplitOversize.
func (t *WsTrader) CloseAllPositions(ctx context.Context, positions []Position, instruments map[uint32]InstrumentMeta, opts CloseOptions) (*CloseAllResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	plan := PlanCloseAll(positions, instruments, opts)

	t.opMu.Lock()
	defer t.opMu.Unlock()

	sent, failures := t.submitCloseTickets(ctx, plan.Tickets)
	return &CloseAllResult{
		Sent:     sent,
		Skipped:  plan.Skipped,
		Failures: failures,
	}, nil
}

// CancelAllOrders cancels open orders across sessions over WebSocket: if any
// matching order belongs to ownSessionID (or opts.Triggers is true), one
// massCancel frame is sent; every order belonging to another session is
// cancelled individually via cancelOrder by orderId.
func (t *WsTrader) CancelAllOrders(ctx context.Context, openOrders []rest.OpenOrder, ownSessionID uint32, opts CancelAllOptions) (*CancelAllResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	res := &CancelAllResult{}
	var otherOrders []rest.OpenOrder
	for _, o := range openOrders {
		if opts.Instrument != nil && o.Instrument != *opts.Instrument {
			continue
		}
		if o.Session == ownSessionID {
			res.OwnSessionOrders = append(res.OwnSessionOrders, uint64(o.OrderID))
		} else {
			otherOrders = append(otherOrders, o)
		}
	}

	if len(res.OwnSessionOrders) > 0 || opts.Triggers {
		reqID := t.NextReqID()
		mcReq := ws.MassCancelReq{
			ReqID:      types.U64(reqID),
			Instrument: opts.Instrument,
			Triggers:   opts.Triggers,
		}
		if err := t.client.MassCancel(ctx, mcReq); err != nil {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: 0,
				Reason:  err.Error(),
				Err:     err,
			})
		} else {
			count, rejectReason, err := t.awaitMassCancelAck(ctx, reqID)
			if err != nil {
				res.Failures = append(res.Failures, CancelFailure{
					OrderID: 0,
					Reason:  err.Error(),
					Err:     err,
				})
			} else if rejectReason != "" {
				res.Failures = append(res.Failures, CancelFailure{
					OrderID: 0,
					Reason:  rejectReason,
				})
			} else {
				res.MassCancelledCount = count
			}
		}
	}

	for _, o := range otherOrders {
		orderID := uint64(o.OrderID)
		reqID := t.NextReqID()
		cReq := ws.CancelOrderReq{
			ReqID:   types.U64(reqID),
			By:      types.CancelByOrderID.WSString(),
			OrderID: o.OrderID,
		}
		if err := t.client.CancelOrder(ctx, cReq); err != nil {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: orderID,
				Reason:  err.Error(),
				Err:     err,
			})
			continue
		}
		rejectReason, err := t.awaitCancelOrderAck(ctx, reqID, orderID)
		if err != nil {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: orderID,
				Reason:  err.Error(),
				Err:     err,
			})
			continue
		}
		if rejectReason != "" {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: orderID,
				Reason:  rejectReason,
			})
			continue
		}
		res.IndividualCancelled = append(res.IndividualCancelled, orderID)
	}

	return res, nil
}

func buildWsTriggerReq(ticket TriggerTicket, reqID, clOrdID, ocoGroup uint64) ws.PlaceTriggerReq {
	// WebSocket market child triggers MUST send price "0" and tif "".
	price := types.Uint128{}
	tif := ""
	if ticket.OrdType == types.OrdTypeLimit {
		price = ticket.Price
		tif = ticket.Tif
	}
	return ws.PlaceTriggerReq{
		ReqID:        types.U64(reqID),
		ClOrdID:      types.U64(clOrdID),
		Instrument:   ticket.Instrument,
		Side:         ticket.Side.WSString(),
		Qty:          types.U64(ticket.Qty),
		Source:       ticket.Source.WSString(),
		Op:           ticket.Op.WSString(),
		Level:        ticket.Level,
		OrdType:      ticket.OrdType.WSString(),
		Price:        price,
		Tif:          tif,
		ReduceOnly:   ticket.ReduceOnly,
		OCO:          types.U64(ocoGroup),
		PositionSide: ticket.PositionSide,
	}
}

func (t *WsTrader) cancelTriggerChecked(ctx context.Context, clOrdID uint64) *RollbackFailure {
	reqID := t.NextReqID()
	if err := t.client.CancelTrigger(ctx, reqID, clOrdID); err != nil {
		return &RollbackFailure{
			ClOrdID: clOrdID,
			Reason:  err.Error(),
			Err:     err,
		}
	}
	rejectReason, err := t.awaitCancelTriggerAck(ctx, reqID)
	if err != nil {
		return &RollbackFailure{
			ClOrdID: clOrdID,
			Reason:  err.Error(),
			Err:     err,
		}
	}
	if rejectReason != "" {
		return &RollbackFailure{
			ClOrdID: clOrdID,
			Reason:  rejectReason,
		}
	}
	return nil
}

func (t *WsTrader) placeTriggerGroupLocked(ctx context.Context, tickets []TriggerTicket) (*TpSlResult, error) {
	if len(tickets) != 1 && len(tickets) != 2 {
		return nil, ErrInvalidGroupSize
	}

	cl1 := t.NextClOrdID()
	var cl2 uint64
	var ocoGroup uint64
	if len(tickets) == 2 {
		cl2 = t.NextClOrdID()
		ocoGroup = cl1
	}

	res := &TpSlResult{OCOGroup: ocoGroup}

	// Leg 1.
	reqID1 := t.NextReqID()
	if err := t.client.PlaceTrigger(ctx, buildWsTriggerReq(tickets[0], reqID1, cl1, ocoGroup)); err != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 0,
			Ticket:   tickets[0],
			ClOrdID:  cl1,
			Reason:   err.Error(),
			Err:      err,
		}
		return res, nil
	}
	tid1, reject1, err1 := t.awaitPlaceTriggerAck(ctx, reqID1)
	if err1 != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 0,
			Ticket:   tickets[0],
			ClOrdID:  cl1,
			Reason:   err1.Error(),
			Err:      err1,
		}
		return res, nil
	}
	if reject1 != "" {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 0,
			Ticket:   tickets[0],
			ClOrdID:  cl1,
			Reason:   reject1,
		}
		return res, nil
	}

	leg1 := PlacedTrigger{
		Ticket:    tickets[0],
		ClOrdID:   cl1,
		TriggerID: tid1,
		OCO:       ocoGroup,
	}
	if len(tickets) == 1 {
		res.Placed = []PlacedTrigger{leg1}
		return res, nil
	}

	// Leg 2 (shares oco = cl1).
	reqID2 := t.NextReqID()
	if err := t.client.PlaceTrigger(ctx, buildWsTriggerReq(tickets[1], reqID2, cl2, ocoGroup)); err != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 1,
			Ticket:   tickets[1],
			ClOrdID:  cl2,
			Reason:   err.Error(),
			Err:      err,
		}
		if rbErr := t.cancelTriggerChecked(ctx, cl1); rbErr != nil {
			res.RollbackErrors = append(res.RollbackErrors, *rbErr)
		} else {
			res.RolledBack = append(res.RolledBack, cl1)
		}
		return res, nil
	}
	tid2, reject2, err2 := t.awaitPlaceTriggerAck(ctx, reqID2)
	if err2 != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 1,
			Ticket:   tickets[1],
			ClOrdID:  cl2,
			Reason:   err2.Error(),
			Err:      err2,
		}
		if rbErr := t.cancelTriggerChecked(ctx, cl1); rbErr != nil {
			res.RollbackErrors = append(res.RollbackErrors, *rbErr)
		} else {
			res.RolledBack = append(res.RolledBack, cl1)
		}
		return res, nil
	}
	if reject2 != "" {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 1,
			Ticket:   tickets[1],
			ClOrdID:  cl2,
			Reason:   reject2,
		}
		if rbErr := t.cancelTriggerChecked(ctx, cl1); rbErr != nil {
			res.RollbackErrors = append(res.RollbackErrors, *rbErr)
		} else {
			res.RolledBack = append(res.RolledBack, cl1)
		}
		return res, nil
	}

	leg2 := PlacedTrigger{
		Ticket:    tickets[1],
		ClOrdID:   cl2,
		TriggerID: tid2,
		OCO:       ocoGroup,
	}
	res.Placed = []PlacedTrigger{leg1, leg2}
	return res, nil
}

// PlaceTpSl builds and submits 1 or 2 reduce-only market triggers over
// WebSocket (sending price "0" and tif "").
//
// For a 2-leg TP+SL pair, both legs share oco = firstClOrdID. If leg 1 is
// accepted and leg 2 is rejected or fails, leg 1 is automatically cancelled
// and recorded in TpSlResult.RolledBack.
//
// Note: a trigger can only be cancelled from the same session that placed it,
// and manually cancelling one OCO leg does not cancel the other leg.
func (t *WsTrader) PlaceTpSl(ctx context.Context, req TpSlRequest) (*TpSlResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	tickets, err := BuildTpSlTickets(req)
	if err != nil {
		return nil, err
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	return t.placeTriggerGroupLocked(ctx, tickets)
}

// ReplaceTriggers safely replaces existing triggers over WebSocket by placing
// the new ReduceOnly triggers first and cancelling oldClOrdIDs only when every
// new trigger is accepted. If any new trigger is rejected, any accepted
// sibling new leg is rolled back and all old triggers remain untouched.
//
// Note: oldClOrdIDs can only be cancelled from the same session that placed them.
func (t *WsTrader) ReplaceTriggers(ctx context.Context, oldClOrdIDs []uint64, newTickets []TriggerTicket) (*ReplaceTriggersResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	if len(newTickets) != 1 && len(newTickets) != 2 {
		return nil, ErrInvalidGroupSize
	}
	for _, ticket := range newTickets {
		if !ticket.ReduceOnly {
			return nil, ErrNotReduceOnly
		}
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	placeRes, err := t.placeTriggerGroupLocked(ctx, newTickets)
	if err != nil {
		return nil, err
	}
	if placeRes.RejectedLeg != nil {
		return &ReplaceTriggersResult{
			OCOGroup:       placeRes.OCOGroup,
			OldKept:        true,
			RejectedReason: placeRes.RejectedLeg.Reason,
			RollbackErrors: placeRes.RollbackErrors,
		}, nil
	}

	res := &ReplaceTriggersResult{
		OCOGroup:  placeRes.OCOGroup,
		PlacedNew: placeRes.Placed,
	}
	for _, oldID := range oldClOrdIDs {
		if cErr := t.cancelTriggerChecked(ctx, oldID); cErr != nil {
			res.CancelOldErrors = append(res.CancelOldErrors, *cErr)
		} else {
			res.CancelledOld = append(res.CancelledOld, oldID)
		}
	}
	return res, nil
}

// PlaceTriggersAgain explicitly re-places one or more trigger groups (each of
// length 1 or 2) over WebSocket with fresh clOrdIds and OCO rollback on 2-leg
// groups.
//
// This method is strictly opt-in and is never invoked automatically.
func (t *WsTrader) PlaceTriggersAgain(ctx context.Context, groups [][]TriggerTicket) ([]PlaceAgainGroupResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}

	t.opMu.Lock()
	defer t.opMu.Unlock()

	results := make([]PlaceAgainGroupResult, 0, len(groups))
	for i, group := range groups {
		if len(group) != 1 && len(group) != 2 {
			results = append(results, PlaceAgainGroupResult{
				GroupIndex: i,
				Reason:     "not a single trigger or a pair",
				Err:        ErrInvalidGroupSize,
			})
			continue
		}
		placeRes, err := t.placeTriggerGroupLocked(ctx, group)
		if err != nil {
			results = append(results, PlaceAgainGroupResult{
				GroupIndex: i,
				Reason:     fmt.Sprintf("place group %d: %v", i, err),
				Err:        err,
			})
			continue
		}
		if placeRes.RejectedLeg != nil {
			results = append(results, PlaceAgainGroupResult{
				GroupIndex:     i,
				OCOGroup:       placeRes.OCOGroup,
				RolledBack:     placeRes.RolledBack,
				Reason:         placeRes.RejectedLeg.Reason,
				Err:            placeRes.RejectedLeg.Err,
				RollbackErrors: placeRes.RollbackErrors,
			})
			continue
		}
		results = append(results, PlaceAgainGroupResult{
			GroupIndex: i,
			OCOGroup:   placeRes.OCOGroup,
			Placed:     placeRes.Placed,
		})
	}
	return results, nil
}
