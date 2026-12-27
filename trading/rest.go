// SPDX-License-Identifier: MIT

package trading

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
)

// Default read-retry settings for transient HTTP 503 IngressFull responses on
// composite REST reads (for example, immediately after creating a guest account
// or after a run change).
const (
	DefaultReadRetryMaxWait      = 5 * time.Second
	DefaultReadRetryInitialDelay = 200 * time.Millisecond
	DefaultReadRetryMaxDelay     = 1 * time.Second
)

// ReadRetryOptions configures bounded exponential backoff retries for read-only
// REST calls inside RestTrader when the venue answers HTTP 503 with a reason
// starting with "IngressFull". Write calls (placing orders, cancelling orders,
// placing or cancelling triggers) are never retried.
type ReadRetryOptions struct {
	// MaxWait is the total time budget across retry waits. Zero uses
	// DefaultReadRetryMaxWait; a negative value disables read retries.
	MaxWait time.Duration
	// InitialDelay is the wait before the first retry. Zero or negative uses
	// DefaultReadRetryInitialDelay.
	InitialDelay time.Duration
	// MaxDelay caps the backoff wait between retries. Zero or negative uses
	// DefaultReadRetryMaxDelay.
	MaxDelay time.Duration
}

func normalizeReadRetryOptions(opts ReadRetryOptions) ReadRetryOptions {
	if opts.MaxWait == 0 {
		opts.MaxWait = DefaultReadRetryMaxWait
	}
	if opts.InitialDelay <= 0 {
		opts.InitialDelay = DefaultReadRetryInitialDelay
	}
	if opts.MaxDelay <= 0 {
		opts.MaxDelay = DefaultReadRetryMaxDelay
	}
	if opts.InitialDelay > opts.MaxDelay {
		opts.InitialDelay = opts.MaxDelay
	}
	return opts
}

// RestTrader orchestrates composite trading actions over *rest.Client.
//
// Important venue semantics:
//   - REST market orders omit price and tif (per OpenAPI).
//   - REST market child triggers omit price and tif.
//   - A trigger can only be cancelled from the same session that placed it.
//   - Manually cancelling one leg of an OCO pair does not cancel the other leg.
//   - PlaceTriggersAgain is strictly opt-in and never runs automatically.
type RestTrader struct {
	client    *rest.Client
	clOrdID   atomic.Uint64
	retryMu   sync.RWMutex
	readRetry ReadRetryOptions
}

// NewRestTrader creates a RestTrader wrapping client with a monotonic clOrdId
// generator starting at startClOrdID (or 1 if startClOrdID is 0) and default
// read-retry options for transient 503 IngressFull responses.
func NewRestTrader(client *rest.Client, startClOrdID uint64) *RestTrader {
	return NewRestTraderWithOptions(client, startClOrdID, ReadRetryOptions{})
}

// NewRestTraderWithOptions creates a RestTrader with custom ReadRetryOptions
// for read-only REST calls.
func NewRestTraderWithOptions(client *rest.Client, startClOrdID uint64, retry ReadRetryOptions) *RestTrader {
	t := &RestTrader{
		client:    client,
		readRetry: normalizeReadRetryOptions(retry),
	}
	if startClOrdID > 0 {
		t.clOrdID.Store(startClOrdID - 1)
	}
	return t
}

// SetReadRetry updates the read-retry options used for read-only REST calls on
// transient 503 IngressFull responses.
func (t *RestTrader) SetReadRetry(opts ReadRetryOptions) {
	if t == nil {
		return
	}
	normalized := normalizeReadRetryOptions(opts)
	t.retryMu.Lock()
	t.readRetry = normalized
	t.retryMu.Unlock()
}

func (t *RestTrader) readRetryOptions() ReadRetryOptions {
	t.retryMu.RLock()
	opts := t.readRetry
	t.retryMu.RUnlock()
	return opts
}

func isRetryableIngressFull(err error) bool {
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.StatusCode == 503 && strings.HasPrefix(apiErr.Reason, "IngressFull")
}

func retryRead[T any](ctx context.Context, t *RestTrader, fn func(context.Context) (T, error)) (T, error) {
	val, err := fn(ctx)
	if err == nil || !isRetryableIngressFull(err) {
		return val, err
	}
	opts := t.readRetryOptions()
	if opts.MaxWait < 0 {
		return val, err
	}
	deadline := time.Now().Add(opts.MaxWait)
	delay := opts.InitialDelay
	var zero T
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return zero, err
		}
		sleep := delay
		if sleep > remaining {
			sleep = remaining
		}
		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()
		case <-timer.C:
		}
		val, err = fn(ctx)
		if err == nil || !isRetryableIngressFull(err) {
			return val, err
		}
		delay *= 2
		if delay > opts.MaxDelay {
			delay = opts.MaxDelay
		}
	}
}

// NextClOrdID allocates and returns the next monotonic client order ID.
func (t *RestTrader) NextClOrdID() uint64 {
	return t.clOrdID.Add(1)
}

func (t *RestTrader) checkClient() error {
	if t == nil || t.client == nil {
		return ErrNilClient
	}
	return nil
}

func restReasonFromError(err error) string {
	var apiErr *types.APIError
	if errors.As(err, &apiErr) && apiErr.Reason != "" {
		if apiErr.Detail != "" {
			return apiErr.Reason + ": " + apiErr.Detail
		}
		return apiErr.Reason
	}
	return err.Error()
}

func restOutcomeRejected(outcome, reason, detail string) (string, bool) {
	if strings.EqualFold(outcome, "rejected") ||
		strings.EqualFold(outcome, "error") ||
		strings.EqualFold(outcome, "failed") {
		if reason == "" {
			return "rejected", true
		}
		if detail != "" {
			return reason + ": " + detail, true
		}
		return reason, true
	}
	return "", false
}

func (t *RestTrader) fetchAllPositions(ctx context.Context, instrument *uint32) ([]Position, error) {
	var out []Position
	cursor := ""
	for {
		cur := cursor
		ans, err := retryRead(ctx, t, func(callCtx context.Context) (*rest.PositionsAnswer, error) {
			return t.client.Positions(callCtx, &rest.PositionsParams{
				Instrument: instrument,
				Cursor:     cur,
			})
		})
		if err != nil {
			return nil, fmt.Errorf("fetch positions: %w", err)
		}
		for _, p := range ans.Positions {
			out = append(out, PositionFromREST(p))
		}
		if ans.Next == nil || *ans.Next == "" {
			break
		}
		cursor = *ans.Next
	}
	return out, nil
}

func (t *RestTrader) fetchInstrumentMap(ctx context.Context) (map[uint32]InstrumentMeta, error) {
	ans, err := retryRead(ctx, t, func(callCtx context.Context) (*rest.InstrumentsAnswer, error) {
		return t.client.Instruments(callCtx, "active")
	})
	if err != nil {
		return nil, fmt.Errorf("fetch instruments: %w", err)
	}
	m := make(map[uint32]InstrumentMeta, len(ans.Instruments))
	for _, def := range ans.Instruments {
		m[def.Instrument] = InstrumentMetaFromDef(def)
	}
	return m, nil
}

func (t *RestTrader) submitCloseTickets(ctx context.Context, tickets []CloseOrderTicket) ([]CloseOrderAttempt, []CloseOrderFailure) {
	var sent []CloseOrderAttempt
	var failures []CloseOrderFailure
	for _, ticket := range tickets {
		clOrdID := t.NextClOrdID()
		inst := ticket.Instrument
		// REST market orders MUST omit price and tif per OpenAPI.
		body := rest.NewOrderBody{
			ClOrdID:      types.U64(clOrdID),
			Instrument:   &inst,
			Side:         ticket.Side.WSString(),
			Qty:          types.U64(ticket.Qty),
			OrdType:      types.OrdTypeMarket.WSString(),
			ReduceOnly:   ticket.ReduceOnly,
			PositionSide: ticket.PositionSide,
		}
		ans, err := t.client.PlaceOrder(ctx, body)
		if err != nil {
			failures = append(failures, CloseOrderFailure{
				Ticket:  ticket,
				ClOrdID: clOrdID,
				Reason:  restReasonFromError(err),
				Err:     err,
			})
			continue
		}
		if reason, rejected := restOutcomeRejected(ans.Outcome, ans.Reason, ans.Detail); rejected {
			failures = append(failures, CloseOrderFailure{
				Ticket:  ticket,
				ClOrdID: clOrdID,
				Reason:  reason,
			})
			continue
		}
		var orderID uint64
		if ans.OrderID != nil {
			orderID = uint64(*ans.OrderID)
		}
		sent = append(sent, CloseOrderAttempt{
			Ticket:  ticket,
			ClOrdID: clOrdID,
			OrderID: orderID,
			Status:  ans.Status,
		})
	}
	return sent, failures
}

// ClosePosition fetches the current position and instrument metadata for
// instrumentID, plans reduce-only market close order(s), and submits them
// over REST (omitting tif and price on market orders).
func (t *RestTrader) ClosePosition(ctx context.Context, instrumentID uint32, opts CloseOptions) (*ClosePositionResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	positions, err := t.fetchAllPositions(ctx, &instrumentID)
	if err != nil {
		return nil, err
	}
	metaMap, err := t.fetchInstrumentMap(ctx)
	if err != nil {
		return nil, err
	}

	var matched []Position
	for _, p := range positions {
		if p.Instrument != instrumentID {
			continue
		}
		if opts.PositionSide != "" && p.PositionSide != opts.PositionSide {
			continue
		}
		matched = append(matched, p)
	}
	var metaPtr *InstrumentMeta
	if m, ok := metaMap[instrumentID]; ok {
		metaCopy := m
		metaPtr = &metaCopy
	}

	if len(matched) == 0 {
		pos := Position{Instrument: instrumentID, PositionSide: opts.PositionSide, Lots: 0}
		_, skipped := PlanClosePosition(pos, metaPtr, opts.SplitOversize)
		return &ClosePositionResult{Skipped: skipped}, nil
	}

	var tickets []CloseOrderTicket
	var firstSkipped *SkippedPosition
	for _, pos := range matched {
		legTickets, skipped := PlanClosePosition(pos, metaPtr, opts.SplitOversize)
		if skipped != nil {
			if firstSkipped == nil {
				firstSkipped = skipped
			}
			continue
		}
		tickets = append(tickets, legTickets...)
	}
	if len(tickets) == 0 {
		return &ClosePositionResult{Skipped: firstSkipped}, nil
	}
	sent, failures := t.submitCloseTickets(ctx, tickets)
	return &ClosePositionResult{
		Sent:     sent,
		Skipped:  firstSkipped,
		Failures: failures,
	}, nil
}

// CloseAllPositions fetches open positions and active instruments, applies
// opts.InstrumentFilter and opts.SplitOversize, and submits reduce-only market
// close orders over REST.
func (t *RestTrader) CloseAllPositions(ctx context.Context, opts CloseOptions) (*CloseAllResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	positions, err := t.fetchAllPositions(ctx, opts.InstrumentFilter)
	if err != nil {
		return nil, err
	}
	metaMap, err := t.fetchInstrumentMap(ctx)
	if err != nil {
		return nil, err
	}

	plan := PlanCloseAll(positions, metaMap, opts)
	sent, failures := t.submitCloseTickets(ctx, plan.Tickets)
	return &CloseAllResult{
		Sent:     sent,
		Skipped:  plan.Skipped,
		Failures: failures,
	}, nil
}

// CancelAllOrders cancels all open orders for the authenticated account across
// sessions: orders belonging to the active REST session are cancelled with a
// single DELETE /api/v1/orders mass cancel, while orders belonging to other
// sessions are cancelled individually via DELETE /api/v1/orders/{orderId}.
func (t *RestTrader) CancelAllOrders(ctx context.Context, opts CancelAllOptions) (*CancelAllResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	ordersAns, err := retryRead(ctx, t, func(callCtx context.Context) (*rest.OrdersAnswer, error) {
		return t.client.Orders(callCtx)
	})
	if err != nil {
		return nil, fmt.Errorf("fetch open orders: %w", err)
	}
	sessAns, err := retryRead(ctx, t, func(callCtx context.Context) (*rest.SessionAnswer, error) {
		return t.client.Session(callCtx)
	})
	if err != nil {
		return nil, fmt.Errorf("fetch rest session: %w", err)
	}

	hasSession := sessAns.Session != nil
	var mySession uint32
	if hasSession {
		mySession = *sessAns.Session
	}

	res := &CancelAllResult{}
	var otherOrders []rest.OpenOrder
	for _, o := range ordersAns.Orders {
		if opts.Instrument != nil && o.Instrument != *opts.Instrument {
			continue
		}
		if hasSession && o.Session == mySession {
			res.OwnSessionOrders = append(res.OwnSessionOrders, uint64(o.OrderID))
		} else {
			otherOrders = append(otherOrders, o)
		}
	}

	if len(res.OwnSessionOrders) > 0 || opts.Triggers {
		triggers := opts.Triggers
		mcAns, mcErr := t.client.MassCancelOrders(ctx, &rest.MassCancelQuery{
			Instrument: opts.Instrument,
			Triggers:   &triggers,
		})
		if mcErr != nil {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: 0,
				Reason:  restReasonFromError(mcErr),
				Err:     mcErr,
			})
		} else if reason, rejected := restOutcomeRejected(mcAns.Outcome, mcAns.Reason, mcAns.Detail); rejected {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: 0,
				Reason:  reason,
			})
		} else if mcAns.Orders != nil {
			res.MassCancelledCount = *mcAns.Orders
		}
	}

	for _, o := range otherOrders {
		orderID := uint64(o.OrderID)
		ans, cErr := t.client.CancelOrderByID(ctx, orderID)
		if cErr != nil {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: orderID,
				Reason:  restReasonFromError(cErr),
				Err:     cErr,
			})
			continue
		}
		if reason, rejected := restOutcomeRejected(ans.Outcome, ans.Reason, ans.Detail); rejected {
			res.Failures = append(res.Failures, CancelFailure{
				OrderID: orderID,
				Reason:  reason,
			})
			continue
		}
		res.IndividualCancelled = append(res.IndividualCancelled, orderID)
	}

	return res, nil
}

func buildRestTriggerBody(ticket TriggerTicket, clOrdID uint64, ocoGroup uint64) rest.PlaceTriggerBody {
	body := rest.PlaceTriggerBody{
		ClOrdID:      types.U64(clOrdID),
		Instrument:   ticket.Instrument,
		Side:         ticket.Side.WSString(),
		Qty:          types.U64(ticket.Qty),
		Source:       ticket.Source.WSString(),
		Op:           ticket.Op.WSString(),
		Level:        ticket.Level,
		OrdType:      ticket.OrdType.WSString(),
		ReduceOnly:   ticket.ReduceOnly,
		PositionSide: ticket.PositionSide,
	}
	// REST market child triggers MUST omit price and tif.
	if ticket.OrdType == types.OrdTypeLimit {
		px := ticket.Price
		body.Price = &px
		body.Tif = ticket.Tif
	}
	if ocoGroup > 0 {
		oco := types.U64(ocoGroup)
		body.OCO = &oco
	}
	return body
}

func (t *RestTrader) cancelTriggerChecked(ctx context.Context, clOrdID uint64) *RollbackFailure {
	ans, err := t.client.CancelTrigger(ctx, clOrdID)
	if err != nil {
		return &RollbackFailure{
			ClOrdID: clOrdID,
			Reason:  restReasonFromError(err),
			Err:     err,
		}
	}
	if reason, rejected := restOutcomeRejected(ans.Outcome, ans.Reason, ans.Detail); rejected {
		return &RollbackFailure{
			ClOrdID: clOrdID,
			Reason:  reason,
		}
	}
	return nil
}

func (t *RestTrader) placeTriggerGroup(ctx context.Context, tickets []TriggerTicket) (*TpSlResult, error) {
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
	ans1, err1 := t.client.PlaceTrigger(ctx, buildRestTriggerBody(tickets[0], cl1, ocoGroup))
	if err1 != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 0,
			Ticket:   tickets[0],
			ClOrdID:  cl1,
			Reason:   restReasonFromError(err1),
			Err:      err1,
		}
		return res, nil
	}
	if reason, rejected := restOutcomeRejected(ans1.Outcome, ans1.Reason, ans1.Detail); rejected {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 0,
			Ticket:   tickets[0],
			ClOrdID:  cl1,
			Reason:   reason,
		}
		return res, nil
	}

	var tid1 uint64
	if ans1.TriggerID != nil {
		tid1 = uint64(*ans1.TriggerID)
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
	ans2, err2 := t.client.PlaceTrigger(ctx, buildRestTriggerBody(tickets[1], cl2, ocoGroup))
	if err2 != nil {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 1,
			Ticket:   tickets[1],
			ClOrdID:  cl2,
			Reason:   restReasonFromError(err2),
			Err:      err2,
		}
		if rbErr := t.cancelTriggerChecked(ctx, cl1); rbErr != nil {
			res.RollbackErrors = append(res.RollbackErrors, *rbErr)
		} else {
			res.RolledBack = append(res.RolledBack, cl1)
		}
		return res, nil
	}
	if reason, rejected := restOutcomeRejected(ans2.Outcome, ans2.Reason, ans2.Detail); rejected {
		res.RejectedLeg = &RejectedTriggerLeg{
			LegIndex: 1,
			Ticket:   tickets[1],
			ClOrdID:  cl2,
			Reason:   reason,
		}
		if rbErr := t.cancelTriggerChecked(ctx, cl1); rbErr != nil {
			res.RollbackErrors = append(res.RollbackErrors, *rbErr)
		} else {
			res.RolledBack = append(res.RolledBack, cl1)
		}
		return res, nil
	}

	var tid2 uint64
	if ans2.TriggerID != nil {
		tid2 = uint64(*ans2.TriggerID)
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

// PlaceTpSl builds and submits 1 or 2 reduce-only market triggers over REST.
//
// For a 2-leg TP+SL pair, both legs share oco = firstClOrdID. If leg 1 is
// accepted and leg 2 is rejected or fails, leg 1 is automatically cancelled
// and recorded in TpSlResult.RolledBack.
//
// Note: a trigger can only be cancelled from the same session that placed it,
// and manually cancelling one OCO leg does not cancel the other leg.
func (t *RestTrader) PlaceTpSl(ctx context.Context, req TpSlRequest) (*TpSlResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
	tickets, err := BuildTpSlTickets(req)
	if err != nil {
		return nil, err
	}
	return t.placeTriggerGroup(ctx, tickets)
}

// ReplaceTriggers safely replaces existing triggers by placing the new
// ReduceOnly triggers first and cancelling oldClOrdIDs only when every new
// trigger is accepted. If any new trigger is rejected, any accepted sibling
// new leg is rolled back and all old triggers remain untouched.
//
// Note: oldClOrdIDs can only be cancelled from the same session that placed them.
func (t *RestTrader) ReplaceTriggers(ctx context.Context, oldClOrdIDs []uint64, newTickets []TriggerTicket) (*ReplaceTriggersResult, error) {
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

	placeRes, err := t.placeTriggerGroup(ctx, newTickets)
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
// length 1 or 2) with fresh clOrdIds and OCO rollback on 2-leg groups.
//
// This method is strictly opt-in and is never invoked automatically.
func (t *RestTrader) PlaceTriggersAgain(ctx context.Context, groups [][]TriggerTicket) ([]PlaceAgainGroupResult, error) {
	if err := t.checkClient(); err != nil {
		return nil, err
	}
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
		placeRes, err := t.placeTriggerGroup(ctx, group)
		if err != nil {
			results = append(results, PlaceAgainGroupResult{
				GroupIndex: i,
				Reason:     err.Error(),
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
