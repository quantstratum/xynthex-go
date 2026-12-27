// SPDX-License-Identifier: MIT

package trading

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/quantstratum/xynthex-go/rest"
	"github.com/quantstratum/xynthex-go/types"
	"github.com/quantstratum/xynthex-go/ws"
)

func u64Ptr(v uint64) *uint64                           { return &v }
func u32Ptr(v uint32) *uint32                           { return &v }
func u128Ptr(v uint64) *types.Uint128                   { x := types.Uint128FromUint64(v); return &x }
func srcPtr(s types.TriggerSource) *types.TriggerSource { return &s }

func TestPlanClosePosition(t *testing.T) {
	perp := InstrumentMeta{Instrument: 1, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 10, MaxQty: 100}
	spot := InstrumentMeta{Instrument: 2, Symbol: "XYZ-SPOT", Kind: "spot", MinQty: 1, MaxQty: 1000}

	t.Run("long position", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: 25}, &perp, false)
		if skipped != nil {
			t.Fatalf("unexpected skip: %+v", skipped)
		}
		if len(tickets) != 1 || tickets[0].Side != types.SideSell || tickets[0].Qty != 25 || !tickets[0].ReduceOnly {
			t.Fatalf("unexpected tickets: %+v", tickets)
		}
	})

	t.Run("short position", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: -40}, &perp, false)
		if skipped != nil {
			t.Fatalf("unexpected skip: %+v", skipped)
		}
		if len(tickets) != 1 || tickets[0].Side != types.SideBuy || tickets[0].Qty != 40 || !tickets[0].ReduceOnly {
			t.Fatalf("unexpected tickets: %+v", tickets)
		}
	})

	t.Run("flat position skipped", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: 0}, &perp, false)
		if len(tickets) != 0 || skipped == nil || skipped.Reason != CloseSkipFlatPosition {
			t.Fatalf("expected flat skip, got tickets=%+v skipped=%+v", tickets, skipped)
		}
	})

	t.Run("unknown instrument skipped", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 99, Lots: 5}, nil, false)
		if len(tickets) != 0 || skipped == nil || skipped.Reason != CloseSkipUnknownInstrument {
			t.Fatalf("expected unknown skip, got tickets=%+v skipped=%+v", tickets, skipped)
		}
	})

	t.Run("spot instrument skipped", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 2, Lots: 50}, &spot, false)
		if len(tickets) != 0 || skipped == nil || skipped.Reason != CloseSkipSpotInstrument {
			t.Fatalf("expected spot skip, got tickets=%+v skipped=%+v", tickets, skipped)
		}
	})

	t.Run("dust below minQty allowed", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: 3}, &perp, false)
		if skipped != nil {
			t.Fatalf("dust close must be allowed, got skip: %+v", skipped)
		}
		if len(tickets) != 1 || tickets[0].Qty != 3 || tickets[0].Side != types.SideSell {
			t.Fatalf("unexpected dust tickets: %+v", tickets)
		}
	})

	t.Run("oversize skipped without split", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: 250}, &perp, false)
		if len(tickets) != 0 || skipped == nil || skipped.Reason != CloseSkipExceedsMaxQty {
			t.Fatalf("expected oversize skip, got tickets=%+v skipped=%+v", tickets, skipped)
		}
		if !strings.Contains(skipped.Detail, "split_oversize") {
			t.Fatalf("expected detail mentioning split_oversize, got %q", skipped.Detail)
		}
	})

	t.Run("oversize split with remainder", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: -250}, &perp, true)
		if skipped != nil {
			t.Fatalf("unexpected skip: %+v", skipped)
		}
		if len(tickets) != 3 {
			t.Fatalf("expected 3 tickets, got %d: %+v", len(tickets), tickets)
		}
		wantQtys := []uint64{100, 100, 50}
		for i, want := range wantQtys {
			if tickets[i].Qty != want || tickets[i].Side != types.SideBuy || !tickets[i].ReduceOnly {
				t.Fatalf("ticket[%d] = %+v, want qty=%d buy reduceOnly", i, tickets[i], want)
			}
		}
	})

	t.Run("oversize split exact multiple", func(t *testing.T) {
		tickets, skipped := PlanClosePosition(Position{Instrument: 1, Lots: 200}, &perp, true)
		if skipped != nil || len(tickets) != 2 || tickets[0].Qty != 100 || tickets[1].Qty != 100 {
			t.Fatalf("unexpected exact split: tickets=%+v skipped=%+v", tickets, skipped)
		}
	})
}

func TestPlanCloseAll(t *testing.T) {
	insts := map[uint32]InstrumentMeta{
		1: {Instrument: 1, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 10, MaxQty: 100},
		2: {Instrument: 2, Symbol: "XYZ-SPOT", Kind: "spot", MinQty: 1, MaxQty: 1000},
		3: {Instrument: 3, Symbol: "XYZ-FUT", Kind: "future", MinQty: 5, MaxQty: 50},
	}
	positions := []Position{
		{Instrument: 1, Lots: 5},   // dust -> allowed
		{Instrument: 2, Lots: 10},  // spot -> skipped
		{Instrument: 3, Lots: -80}, // oversize -> skipped or split
		{Instrument: 4, Lots: 12},  // unknown -> skipped
		{Instrument: 1, Lots: 0},   // flat -> skipped
	}

	plan := PlanCloseAll(positions, insts, CloseOptions{SplitOversize: false})
	if len(plan.Tickets) != 1 || plan.Tickets[0].Instrument != 1 || plan.Tickets[0].Qty != 5 {
		t.Fatalf("unexpected tickets: %+v", plan.Tickets)
	}
	if len(plan.Skipped) != 4 {
		t.Fatalf("expected 4 skipped, got %d: %+v", len(plan.Skipped), plan.Skipped)
	}

	planSplit := PlanCloseAll(positions, insts, CloseOptions{
		SplitOversize:    true,
		InstrumentFilter: u32Ptr(3),
	})
	if len(planSplit.Skipped) != 0 || len(planSplit.Tickets) != 2 || planSplit.Tickets[0].Qty != 50 || planSplit.Tickets[1].Qty != 30 {
		t.Fatalf("unexpected filtered split plan: %+v", planSplit)
	}
}

func TestBuildTpSlTickets(t *testing.T) {
	t.Run("long both TP and SL", func(t *testing.T) {
		tickets, err := BuildTpSlTickets(TpSlRequest{
			Instrument:   1,
			PositionLots: 15,
			TakeProfit:   u128Ptr(12000),
			StopLoss:     u128Ptr(9500),
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(tickets) != 2 {
			t.Fatalf("expected 2 tickets, got %d", len(tickets))
		}
		// TP leg
		if tickets[0].Side != types.SideSell || tickets[0].Op != types.TriggerOpAtOrAbove ||
			tickets[0].Level != types.Uint128FromUint64(12000) || tickets[0].Qty != 15 ||
			tickets[0].Source != types.TriggerSourceMark || tickets[0].OrdType != types.OrdTypeMarket ||
			!tickets[0].Price.IsZero() || tickets[0].Tif != "" || !tickets[0].ReduceOnly {
			t.Fatalf("unexpected long TP ticket: %+v", tickets[0])
		}
		// SL leg
		if tickets[1].Side != types.SideSell || tickets[1].Op != types.TriggerOpAtOrBelow ||
			tickets[1].Level != types.Uint128FromUint64(9500) || tickets[1].Qty != 15 {
			t.Fatalf("unexpected long SL ticket: %+v", tickets[1])
		}
	})

	t.Run("short both TP and SL with custom source and qty", func(t *testing.T) {
		tickets, err := BuildTpSlTickets(TpSlRequest{
			Instrument:   2,
			PositionLots: -20,
			TakeProfit:   u128Ptr(8000),
			StopLoss:     u128Ptr(11000),
			Source:       srcPtr(types.TriggerSourceLast),
			Qty:          u64Ptr(10),
			MaxQty:       u64Ptr(50),
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(tickets) != 2 {
			t.Fatalf("expected 2 tickets, got %d", len(tickets))
		}
		if tickets[0].Side != types.SideBuy || tickets[0].Op != types.TriggerOpAtOrBelow || tickets[0].Source != types.TriggerSourceLast || tickets[0].Qty != 10 {
			t.Fatalf("unexpected short TP ticket: %+v", tickets[0])
		}
		if tickets[1].Side != types.SideBuy || tickets[1].Op != types.TriggerOpAtOrAbove || tickets[1].Source != types.TriggerSourceLast || tickets[1].Qty != 10 {
			t.Fatalf("unexpected short SL ticket: %+v", tickets[1])
		}
	})

	t.Run("single leg SL only", func(t *testing.T) {
		tickets, err := BuildTpSlTickets(TpSlRequest{
			Instrument:   1,
			PositionLots: 10,
			StopLoss:     u128Ptr(9000),
		})
		if err != nil || len(tickets) != 1 || tickets[0].Op != types.TriggerOpAtOrBelow {
			t.Fatalf("unexpected single SL ticket: tickets=%+v err=%v", tickets, err)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		cases := []struct {
			name string
			req  TpSlRequest
			want error
		}{
			{"zero position", TpSlRequest{Instrument: 1, PositionLots: 0, TakeProfit: u128Ptr(100)}, ErrZeroPosition},
			{"missing both", TpSlRequest{Instrument: 1, PositionLots: 5}, ErrMissingTpSl},
			{"zero TP", TpSlRequest{Instrument: 1, PositionLots: 5, TakeProfit: u128Ptr(0)}, ErrZeroTriggerLevel},
			{"zero SL", TpSlRequest{Instrument: 1, PositionLots: 5, StopLoss: u128Ptr(0)}, ErrZeroTriggerLevel},
			{"zero qty", TpSlRequest{Instrument: 1, PositionLots: 5, TakeProfit: u128Ptr(100), Qty: u64Ptr(0)}, ErrInvalidQty},
			{"qty exceeds pos", TpSlRequest{Instrument: 1, PositionLots: 5, TakeProfit: u128Ptr(100), Qty: u64Ptr(6)}, ErrInvalidQty},
			{"qty exceeds maxQty", TpSlRequest{Instrument: 1, PositionLots: 10, TakeProfit: u128Ptr(100), MaxQty: u64Ptr(5)}, ErrInvalidQty},
		}
		for _, tc := range cases {
			_, err := BuildTpSlTickets(tc.req)
			if !errors.Is(err, tc.want) {
				t.Errorf("%s: got err=%v, want %v", tc.name, err, tc.want)
			}
		}
	})
}

func TestRestTraderClosePositionAndCloseAll(t *testing.T) {
	var mu sync.Mutex
	var rawOrders []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
			_, _ = w.Write([]byte(`{"seq":"1","t":"1","positions":[` +
				`{"positionId":"1","instrument":1,"lots":"25","basis":"0","realised":"0","fees":"0","funding":"0"},` +
				`{"positionId":"2","instrument":2,"lots":"50","basis":"0","realised":"0","fees":"0","funding":"0"},` +
				`{"positionId":"3","instrument":3,"lots":"-150","basis":"0","realised":"0","fees":"0","funding":"0"}` +
				`],"next":null}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instruments":
			_, _ = w.Write([]byte(`{"defSeq":"1","feedSeq":"1","releaseT":"1","instruments":[` +
				`{"type":"instrumentDefinition","feedSeq":"1","releaseT":"1","defSeq":"1","eventT":"1","instrument":1,"symbol":"XYZ-PERP","kind":"perpetual","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"1","minQty":"10","maxQty":"100","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"none","status":"active"},` +
				`{"type":"instrumentDefinition","feedSeq":"1","releaseT":"1","defSeq":"1","eventT":"1","instrument":2,"symbol":"XYZ-SPOT","kind":"spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"1","minQty":"1","maxQty":"1000","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"none","status":"active"},` +
				`{"type":"instrumentDefinition","feedSeq":"1","releaseT":"1","defSeq":"1","eventT":"1","instrument":3,"symbol":"XYZ-FUT","kind":"future","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"1","minQty":"5","maxQty":"100","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"none","status":"active"}` +
				`]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			rawOrders = append(rawOrders, body)
			idx := len(rawOrders)
			mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"outcome":"accepted","orderId":"%d","status":"filled","reports":[]}`, 500+idx)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithToken("tok"))
	trader := NewRestTrader(client, 1000)

	// ClosePosition on instrument 1.
	res, err := trader.ClosePosition(context.Background(), 1, CloseOptions{})
	if err != nil {
		t.Fatalf("ClosePosition err: %v", err)
	}
	if res.Skipped != nil || len(res.Failures) != 0 || len(res.Sent) != 1 {
		t.Fatalf("unexpected ClosePosition result: %+v", res)
	}
	if res.Sent[0].ClOrdID != 1000 || res.Sent[0].Ticket.Side != types.SideSell || res.Sent[0].Ticket.Qty != 25 {
		t.Fatalf("unexpected sent order: %+v", res.Sent[0])
	}

	// Verify REST market order omitted "tif" and "price".
	mu.Lock()
	firstBody := rawOrders[0]
	mu.Unlock()
	if _, hasTif := firstBody["tif"]; hasTif {
		t.Fatalf("REST market order must omit tif, got: %+v", firstBody)
	}
	if _, hasPrice := firstBody["price"]; hasPrice {
		t.Fatalf("REST market order must omit price, got: %+v", firstBody)
	}
	if firstBody["ordType"] != "market" || firstBody["reduceOnly"] != true {
		t.Fatalf("unexpected REST market order fields: %+v", firstBody)
	}

	// CloseAllPositions with SplitOversize=true: spot skipped, inst 1 (1 order) + inst 3 (2 orders: 100 + 50).
	allRes, err := trader.CloseAllPositions(context.Background(), CloseOptions{SplitOversize: true})
	if err != nil {
		t.Fatalf("CloseAllPositions err: %v", err)
	}
	if len(allRes.Sent) != 3 || len(allRes.Skipped) != 1 || allRes.Skipped[0].Reason != CloseSkipSpotInstrument {
		t.Fatalf("unexpected CloseAllPositions result: %+v", allRes)
	}
}

func TestRestTraderCancelAllOrders(t *testing.T) {
	var mu sync.Mutex
	var massCancelCalls int
	var massCancelQuery string
	var individualIDs []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orders":
			_, _ = w.Write([]byte(`{"orders":[` +
				`{"orderId":"101","clOrdId":"1","session":7,"instrument":1,"side":"buy","price":"100","leaves":"5","cumQty":"0","status":"new"},` +
				`{"orderId":"102","clOrdId":"2","session":7,"instrument":1,"side":"sell","price":"105","leaves":"5","cumQty":"0","status":"new"},` +
				`{"orderId":"201","clOrdId":"3","session":9,"instrument":1,"side":"buy","price":"99","leaves":"5","cumQty":"0","status":"new"},` +
				`{"orderId":"202","clOrdId":"4","session":9,"instrument":1,"side":"buy","price":"98","leaves":"5","cumQty":"0","status":"new"},` +
				`{"orderId":"301","clOrdId":"5","session":9,"instrument":2,"side":"buy","price":"50","leaves":"5","cumQty":"0","status":"new"}` +
				`]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/session":
			_, _ = w.Write([]byte(`{"session":7,"cod":"on"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/orders":
			mu.Lock()
			massCancelCalls++
			massCancelQuery = r.URL.RawQuery
			mu.Unlock()
			_, _ = w.Write([]byte(`{"outcome":"applied","orders":2,"triggersCancelled":0,"reports":[]}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/orders/"):
			id := strings.TrimPrefix(r.URL.Path, "/api/v1/orders/")
			mu.Lock()
			individualIDs = append(individualIDs, id)
			mu.Unlock()
			if id == "202" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"reason":"UnknownOrder"}`))
				return
			}
			_, _ = w.Write([]byte(`{"outcome":"cancelled","reports":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithToken("tok"))
	trader := NewRestTrader(client, 1)

	res, err := trader.CancelAllOrders(context.Background(), CancelAllOptions{Instrument: u32Ptr(1)})
	if err != nil {
		t.Fatalf("CancelAllOrders err: %v", err)
	}
	if massCancelCalls != 1 {
		t.Fatalf("expected 1 mass cancel call, got %d", massCancelCalls)
	}
	if !strings.Contains(massCancelQuery, "instrument=1") || !strings.Contains(massCancelQuery, "triggers=false") {
		t.Fatalf("unexpected mass cancel query: %q", massCancelQuery)
	}
	if res.MassCancelledCount != 2 || len(res.OwnSessionOrders) != 2 {
		t.Fatalf("unexpected own session cancel counts: %+v", res)
	}
	if len(res.IndividualCancelled) != 1 || res.IndividualCancelled[0] != 201 {
		t.Fatalf("unexpected individual cancelled: %+v", res.IndividualCancelled)
	}
	if len(res.Failures) != 1 || res.Failures[0].OrderID != 202 || res.Failures[0].Reason != "UnknownOrder" {
		t.Fatalf("unexpected cancel failures: %+v", res.Failures)
	}
	if len(individualIDs) != 2 {
		t.Fatalf("expected 2 individual cancels (order 301 filtered out), got %v", individualIDs)
	}
}

func TestRestTraderTpSlReplaceAndPlaceAgain(t *testing.T) {
	var mu sync.Mutex
	var events []string
	var rawTriggers []map[string]any
	rejectClOrdID := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/triggers":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			clStr, _ := body["clOrdId"].(string)
			mu.Lock()
			rawTriggers = append(rawTriggers, body)
			events = append(events, "place:"+clStr)
			rejReason, shouldReject := rejectClOrdID[clStr]
			mu.Unlock()
			if shouldReject {
				_, _ = fmt.Fprintf(w, `{"outcome":"rejected","reason":%q,"reports":[]}`, rejReason)
				return
			}
			_, _ = fmt.Fprintf(w, `{"outcome":"accepted","triggerId":"%s","clOrdId":"%s","reports":[]}`, clStr, clStr)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/triggers/"):
			clStr := strings.TrimPrefix(r.URL.Path, "/api/v1/triggers/")
			mu.Lock()
			events = append(events, "cancel:"+clStr)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"outcome":"cancelled","reports":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithToken("tok"))
	trader := NewRestTrader(client, 100)

	// 1. PlaceTpSl 2-leg OCO happy path (clOrdId 100, 101; both oco = 100).
	tpSlRes, err := trader.PlaceTpSl(context.Background(), TpSlRequest{
		Instrument:   1,
		PositionLots: 10,
		TakeProfit:   u128Ptr(11000),
		StopLoss:     u128Ptr(9500),
	})
	if err != nil {
		t.Fatalf("PlaceTpSl err: %v", err)
	}
	if tpSlRes.OCOGroup != 100 || len(tpSlRes.Placed) != 2 || tpSlRes.RejectedLeg != nil {
		t.Fatalf("unexpected PlaceTpSl result: %+v", tpSlRes)
	}
	if rawTriggers[0]["oco"] != "100" || rawTriggers[1]["oco"] != "100" {
		t.Fatalf("expected shared oco=100 on both legs, got %+v and %+v", rawTriggers[0], rawTriggers[1])
	}
	if _, hasTif := rawTriggers[0]["tif"]; hasTif {
		t.Fatalf("REST market trigger must omit tif, got %+v", rawTriggers[0])
	}
	if _, hasPrice := rawTriggers[0]["price"]; hasPrice {
		t.Fatalf("REST market trigger must omit price, got %+v", rawTriggers[0])
	}

	// 2. PlaceTpSl leg 2 rejected -> automatic rollback of leg 1 (clOrdId 102 placed, 103 rejected -> cancel 102).
	mu.Lock()
	rejectClOrdID["103"] = "PriceBand"
	mu.Unlock()
	rbRes, err := trader.PlaceTpSl(context.Background(), TpSlRequest{
		Instrument:   1,
		PositionLots: 10,
		TakeProfit:   u128Ptr(11000),
		StopLoss:     u128Ptr(9500),
	})
	if err != nil {
		t.Fatalf("PlaceTpSl rollback err: %v", err)
	}
	if rbRes.RejectedLeg == nil || rbRes.RejectedLeg.LegIndex != 1 || rbRes.RejectedLeg.Reason != "PriceBand" {
		t.Fatalf("expected leg 1 rejection, got %+v", rbRes)
	}
	if len(rbRes.RolledBack) != 1 || rbRes.RolledBack[0] != 102 || len(rbRes.Placed) != 0 {
		t.Fatalf("expected rollback of 102, got %+v", rbRes)
	}

	// 3. ReplaceTriggers non-reduceOnly rejected before network calls.
	badTicket := TriggerTicket{Instrument: 1, Side: types.SideSell, Qty: 10, Source: types.TriggerSourceMark, Op: types.TriggerOpAtOrAbove, Level: types.Uint128FromUint64(12000), OrdType: types.OrdTypeMarket, ReduceOnly: false}
	if _, err := trader.ReplaceTriggers(context.Background(), []uint64{100, 101}, []TriggerTicket{badTicket}); !errors.Is(err, ErrNotReduceOnly) {
		t.Fatalf("expected ErrNotReduceOnly, got %v", err)
	}

	// 4. ReplaceTriggers happy path: new (104, 105) placed BEFORE old (100, 101) cancelled.
	mu.Lock()
	events = nil
	mu.Unlock()
	newTickets, _ := BuildTpSlTickets(TpSlRequest{Instrument: 1, PositionLots: 10, TakeProfit: u128Ptr(12000), StopLoss: u128Ptr(9600)})
	repRes, err := trader.ReplaceTriggers(context.Background(), []uint64{100, 101}, newTickets)
	if err != nil {
		t.Fatalf("ReplaceTriggers err: %v", err)
	}
	if repRes.OldKept || len(repRes.PlacedNew) != 2 || len(repRes.CancelledOld) != 2 {
		t.Fatalf("unexpected ReplaceTriggers result: %+v", repRes)
	}
	wantOrder := []string{"place:104", "place:105", "cancel:100", "cancel:101"}
	if strings.Join(events, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("replace event order = %v, want %v", events, wantOrder)
	}

	// 5. ReplaceTriggers rejection path: new leg 2 (107) rejected -> leg 1 (106) rolled back, old (104, 105) NOT cancelled!
	mu.Lock()
	events = nil
	rejectClOrdID["107"] = "ReduceOnly"
	mu.Unlock()
	repFail, err := trader.ReplaceTriggers(context.Background(), []uint64{104, 105}, newTickets)
	if err != nil {
		t.Fatalf("ReplaceTriggers fail path err: %v", err)
	}
	if !repFail.OldKept || repFail.RejectedReason != "ReduceOnly" || len(repFail.CancelledOld) != 0 {
		t.Fatalf("expected OldKept=true and no old cancels, got %+v", repFail)
	}
	wantFailOrder := []string{"place:106", "place:107", "cancel:106"}
	if strings.Join(events, ",") != strings.Join(wantFailOrder, ",") {
		t.Fatalf("replace fail event order = %v, want %v", events, wantFailOrder)
	}

	// 6. PlaceTriggersAgain: 1-leg, invalid (empty), 2-leg with rollback on leg 2 (clOrdId 109 placed, 110 rejected), 2-leg success (111, 112).
	mu.Lock()
	rejectClOrdID["110"] = "RateLimited"
	mu.Unlock()
	againRes, err := trader.PlaceTriggersAgain(context.Background(), [][]TriggerTicket{
		{newTickets[0]},
		{},
		newTickets,
		newTickets,
	})
	if err != nil {
		t.Fatalf("PlaceTriggersAgain err: %v", err)
	}
	if len(againRes) != 4 {
		t.Fatalf("expected 4 group results, got %d", len(againRes))
	}
	if len(againRes[0].Placed) != 1 || againRes[0].OCOGroup != 0 {
		t.Fatalf("group 0 unexpected: %+v", againRes[0])
	}
	if !errors.Is(againRes[1].Err, ErrInvalidGroupSize) || againRes[1].Reason != "not a single trigger or a pair" {
		t.Fatalf("group 1 unexpected: %+v", againRes[1])
	}
	if againRes[2].Reason != "RateLimited" || len(againRes[2].RolledBack) != 1 || againRes[2].RolledBack[0] != 109 {
		t.Fatalf("group 2 unexpected: %+v", againRes[2])
	}
	if len(againRes[3].Placed) != 2 || againRes[3].OCOGroup != 111 {
		t.Fatalf("group 3 unexpected: %+v", againRes[3])
	}
}

func startMockWsServer(t *testing.T, handler func(ctx context.Context, conn *websocket.Conn)) (*ws.Client, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		ctx := r.Context()
		// Read Hello and reply with Welcome.
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		welcome := `{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`
		if err := conn.Write(ctx, websocket.MessageText, []byte(welcome)); err != nil {
			return
		}
		handler(ctx, conn)
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := ws.Dial(ctx, ws.DialOptions{URL: wsURL, Token: "tok"})
	if err != nil {
		srv.Close()
		t.Fatalf("ws.Dial failed: %v", err)
	}
	cleanup := func() {
		_ = client.Close()
		srv.Close()
	}
	return client, cleanup
}

func TestWsTraderCloseAndCancelAll(t *testing.T) {
	var mu sync.Mutex
	var received []map[string]any

	client, cleanup := startMockWsServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var frame map[string]any
			if err := json.Unmarshal(data, &frame); err != nil {
				return
			}
			mu.Lock()
			received = append(received, frame)
			mu.Unlock()

			// Send an interleaved heartbeat first to test frame filtering.
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"heartbeat","feedSeq":"1","releaseT":"1"}`))

			reqID, _ := frame["reqId"].(string)
			switch frame["type"] {
			case "newOrder":
				clOrdID, _ := frame["clOrdId"].(string)
				resp := fmt.Sprintf(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"1","session":7,"replayed":false,"orderId":"900","clOrdId":%q,"instrument":1,"side":"sell","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":%q,"reqSession":7,"limit":"0"}`, clOrdID, reqID)
				_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
			case "massCancel":
				resp := fmt.Sprintf(`{"type":"massCancelReport","acctSeq":"2","seq":"2","index":0,"t":"2","session":7,"replayed":false,"reqRef":%q,"reqSession":7,"instrument":1,"side":null,"triggers":false,"orders":2,"triggersCancelled":0}`, reqID)
				_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
			case "cancelOrder":
				oid, _ := frame["orderId"].(string)
				if oid == "202" {
					resp := fmt.Sprintf(`{"type":"cancelRejected","acctSeq":"3","seq":"3","index":0,"t":"3","session":7,"replayed":false,"orderId":"202","clOrdId":"0","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"0","status":"done","reqRef":%q,"reqSession":7,"reason":"UnknownOrder"}`, reqID)
					_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
				} else {
					resp := fmt.Sprintf(`{"type":"orderDone","acctSeq":"3","seq":"3","index":0,"t":"3","session":9,"replayed":false,"orderId":%q,"clOrdId":"3","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"0","status":"cancelled","terminal":"cancelled","cancelReason":"requested"}`, oid)
					_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
				}
			}
		}
	})
	defer cleanup()

	var heartbeats int
	trader := NewWsTrader(client, &WsTraderOptions{
		StartReqID:   10,
		StartClOrdID: 500,
		OnMessage: func(m ws.ServerMessage) {
			if m.MessageType() == "heartbeat" {
				heartbeats++
			}
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	perp := InstrumentMeta{Instrument: 1, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 1, MaxQty: 100}
	closeRes, err := trader.ClosePosition(ctx, Position{Instrument: 1, Lots: 10}, &perp, CloseOptions{})
	if err != nil {
		t.Fatalf("ws ClosePosition err: %v", err)
	}
	if len(closeRes.Sent) != 1 || closeRes.Sent[0].OrderID != 900 {
		t.Fatalf("unexpected ws ClosePosition result: %+v", closeRes)
	}

	// Verify WS market order sent tif="ioc" and price="0".
	mu.Lock()
	orderFrame := received[0]
	mu.Unlock()
	if orderFrame["ordType"] != "market" || orderFrame["tif"] != "ioc" || orderFrame["price"] != "0" || orderFrame["reduceOnly"] != true {
		t.Fatalf("unexpected WS market order frame: %+v", orderFrame)
	}

	// CancelAllOrders over WS.
	openOrders := []rest.OpenOrder{
		{OrderID: 101, Session: 7, Instrument: 1},
		{OrderID: 102, Session: 7, Instrument: 1},
		{OrderID: 201, Session: 9, Instrument: 1},
		{OrderID: 202, Session: 9, Instrument: 1},
		{OrderID: 301, Session: 9, Instrument: 2}, // filtered out
	}
	cancelRes, err := trader.CancelAllOrders(ctx, openOrders, 7, CancelAllOptions{Instrument: u32Ptr(1)})
	if err != nil {
		t.Fatalf("ws CancelAllOrders err: %v", err)
	}
	if cancelRes.MassCancelledCount != 2 || len(cancelRes.OwnSessionOrders) != 2 {
		t.Fatalf("unexpected ws mass cancel result: %+v", cancelRes)
	}
	if len(cancelRes.IndividualCancelled) != 1 || cancelRes.IndividualCancelled[0] != 201 {
		t.Fatalf("unexpected ws individual cancelled: %+v", cancelRes.IndividualCancelled)
	}
	if len(cancelRes.Failures) != 1 || cancelRes.Failures[0].OrderID != 202 || cancelRes.Failures[0].Reason != "UnknownOrder" {
		t.Fatalf("unexpected ws cancel failures: %+v", cancelRes.Failures)
	}
	if heartbeats == 0 {
		t.Fatalf("expected OnMessage to receive interleaved heartbeats")
	}
}

func TestWsTraderTpSlReplaceAndPlaceAgain(t *testing.T) {
	var mu sync.Mutex
	var events []string
	var triggerFrames []map[string]any
	rejectClOrdID := map[string]string{}

	client, cleanup := startMockWsServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var frame map[string]any
			if err := json.Unmarshal(data, &frame); err != nil {
				return
			}
			reqID, _ := frame["reqId"].(string)
			clOrdID, _ := frame["clOrdId"].(string)

			switch frame["type"] {
			case "placeTrigger":
				mu.Lock()
				triggerFrames = append(triggerFrames, frame)
				events = append(events, "place:"+clOrdID)
				rej, shouldReject := rejectClOrdID[clOrdID]
				mu.Unlock()
				if shouldReject {
					resp := fmt.Sprintf(`{"type":"triggerRejected","acctSeq":"1","seq":"1","index":0,"t":"1","session":7,"replayed":false,"reqRef":%q,"reqSession":7,"clOrdId":%q,"reason":%q}`, reqID, clOrdID, rej)
					_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
				} else {
					resp := fmt.Sprintf(`{"type":"triggerAccepted","acctSeq":"1","seq":"1","index":0,"t":"1","session":7,"replayed":false,"reqRef":%q,"reqSession":7,"triggerId":%q,"clOrdId":%q,"instrument":1,"side":"sell","qty":"10","source":"mark","op":"atOrAbove","level":"11000","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}`, reqID, clOrdID, clOrdID)
					_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
				}
			case "cancelTrigger":
				mu.Lock()
				events = append(events, "cancel:"+clOrdID)
				mu.Unlock()
				resp := fmt.Sprintf(`{"type":"triggerCancelled","acctSeq":"2","seq":"2","index":0,"t":"2","session":7,"replayed":false,"reqRef":%q,"reqSession":7,"triggerId":%q,"reason":"requested"}`, reqID, clOrdID)
				_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
			}
		}
	})
	defer cleanup()

	trader := NewWsTrader(client, &WsTraderOptions{StartReqID: 1, StartClOrdID: 200})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. PlaceTpSl 2-leg OCO (clOrdId 200, 201; both oco = "200", tif = "", price = "0").
	res, err := trader.PlaceTpSl(ctx, TpSlRequest{
		Instrument:   1,
		PositionLots: 10,
		TakeProfit:   u128Ptr(11000),
		StopLoss:     u128Ptr(9500),
	})
	if err != nil {
		t.Fatalf("ws PlaceTpSl err: %v", err)
	}
	if res.OCOGroup != 200 || len(res.Placed) != 2 {
		t.Fatalf("unexpected ws PlaceTpSl result: %+v", res)
	}
	mu.Lock()
	f0, f1 := triggerFrames[0], triggerFrames[1]
	mu.Unlock()
	if f0["oco"] != "200" || f1["oco"] != "200" || f0["tif"] != "" || f0["price"] != "0" {
		t.Fatalf("unexpected ws trigger frames: f0=%+v f1=%+v", f0, f1)
	}

	// 2. PlaceTpSl rollback on leg 2 rejection (202 placed, 203 rejected -> cancel 202).
	mu.Lock()
	rejectClOrdID["203"] = "PriceBand"
	mu.Unlock()
	rbRes, err := trader.PlaceTpSl(ctx, TpSlRequest{
		Instrument:   1,
		PositionLots: 10,
		TakeProfit:   u128Ptr(11000),
		StopLoss:     u128Ptr(9500),
	})
	if err != nil {
		t.Fatalf("ws PlaceTpSl rollback err: %v", err)
	}
	if rbRes.RejectedLeg == nil || rbRes.RejectedLeg.Reason != "PriceBand" || len(rbRes.RolledBack) != 1 || rbRes.RolledBack[0] != 202 {
		t.Fatalf("unexpected ws rollback result: %+v", rbRes)
	}

	// 3. ReplaceTriggers happy path (204, 205 placed then 200, 201 cancelled).
	mu.Lock()
	events = nil
	mu.Unlock()
	newTickets, _ := BuildTpSlTickets(TpSlRequest{Instrument: 1, PositionLots: 10, TakeProfit: u128Ptr(12000), StopLoss: u128Ptr(9600)})
	repRes, err := trader.ReplaceTriggers(ctx, []uint64{200, 201}, newTickets)
	if err != nil {
		t.Fatalf("ws ReplaceTriggers err: %v", err)
	}
	if repRes.OldKept || len(repRes.PlacedNew) != 2 || len(repRes.CancelledOld) != 2 {
		t.Fatalf("unexpected ws ReplaceTriggers result: %+v", repRes)
	}
	wantEvents := []string{"place:204", "place:205", "cancel:200", "cancel:201"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("ws replace order = %v, want %v", events, wantEvents)
	}

	// 4. ReplaceTriggers rejection path (206 placed, 207 rejected -> cancel 206, old 204/205 untouched).
	mu.Lock()
	events = nil
	rejectClOrdID["207"] = "InsufficientCollateral"
	mu.Unlock()
	repFail, err := trader.ReplaceTriggers(ctx, []uint64{204, 205}, newTickets)
	if err != nil {
		t.Fatalf("ws ReplaceTriggers fail err: %v", err)
	}
	if !repFail.OldKept || repFail.RejectedReason != "InsufficientCollateral" || len(repFail.CancelledOld) != 0 {
		t.Fatalf("unexpected ws replace fail result: %+v", repFail)
	}
	wantFail := []string{"place:206", "place:207", "cancel:206"}
	if strings.Join(events, ",") != strings.Join(wantFail, ",") {
		t.Fatalf("ws replace fail order = %v, want %v", events, wantFail)
	}

	// 5. PlaceTriggersAgain over WS.
	againRes, err := trader.PlaceTriggersAgain(ctx, [][]TriggerTicket{
		{newTickets[0]},
		{newTickets[0], newTickets[1], newTickets[0]}, // invalid len 3
		newTickets,
	})
	if err != nil {
		t.Fatalf("ws PlaceTriggersAgain err: %v", err)
	}
	if len(againRes) != 3 || len(againRes[0].Placed) != 1 || !errors.Is(againRes[1].Err, ErrInvalidGroupSize) || len(againRes[2].Placed) != 2 {
		t.Fatalf("unexpected ws PlaceTriggersAgain result: %+v", againRes)
	}
}

func TestRestTraderReadRetryOn503IngressFull(t *testing.T) {
	t.Run("503_then_200_succeeds", func(t *testing.T) {
		var posCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
				if posCalls.Add(1) <= 2 {
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(`{"reason":"IngressFull:hub"}`))
					return
				}
				_, _ = w.Write([]byte(`{"runId":"run-1","account":7,"positions":[{"positionId":"7:1","instrument":1,"symbol":"XYZ-PERP","lots":"5","avgCost":"10000","realized":"0"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instruments":
				_, _ = w.Write([]byte(`{"runId":"run-1","instruments":[{"instrument":1,"symbol":"XYZ-PERP","kind":"perpetual","status":"active","lotMin":"1","lotMax":"100"}]}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
				_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"77","clOrdId":"100","status":"filled"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		rc := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithHTTPClient(srv.Client()))
		trader := NewRestTraderWithOptions(rc, 100, ReadRetryOptions{
			MaxWait:      2 * time.Second,
			InitialDelay: 10 * time.Millisecond,
			MaxDelay:     40 * time.Millisecond,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		res, err := trader.CloseAllPositions(ctx, CloseOptions{})
		if err != nil {
			t.Fatalf("CloseAllPositions failed after transient 503: %v", err)
		}
		if got := posCalls.Load(); got != 3 {
			t.Fatalf("expected 3 GET /positions attempts, got %d", got)
		}
		if len(res.Sent) != 1 || res.Sent[0].OrderID != 77 {
			t.Fatalf("unexpected CloseAllPositions result: %+v", res)
		}
	})

	t.Run("persistent_503_preserves_api_error", func(t *testing.T) {
		var posCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions" {
				posCalls.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"reason":"IngressFull:hub"}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		rc := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithHTTPClient(srv.Client()))
		trader := NewRestTrader(rc, 100)
		trader.SetReadRetry(ReadRetryOptions{
			MaxWait:      60 * time.Millisecond,
			InitialDelay: 15 * time.Millisecond,
			MaxDelay:     30 * time.Millisecond,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := trader.CloseAllPositions(ctx, CloseOptions{})
		if err == nil {
			t.Fatalf("expected error on persistent 503")
		}
		var apiErr *types.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("expected *types.APIError, got %T: %v", err, err)
		}
		if apiErr.StatusCode != http.StatusServiceUnavailable || apiErr.Reason != "IngressFull:hub" {
			t.Fatalf("unexpected APIError: status=%d reason=%q", apiErr.StatusCode, apiErr.Reason)
		}
		if posCalls.Load() < 2 {
			t.Fatalf("expected at least 2 attempts before budget exhaustion, got %d", posCalls.Load())
		}
	})

	t.Run("503_on_order_write_never_retried", func(t *testing.T) {
		var orderCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
				_, _ = w.Write([]byte(`{"runId":"run-1","account":7,"positions":[{"positionId":"7:1","instrument":1,"symbol":"XYZ-PERP","lots":"5","avgCost":"10000","realized":"0"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instruments":
				_, _ = w.Write([]byte(`{"runId":"run-1","instruments":[{"instrument":1,"symbol":"XYZ-PERP","kind":"perpetual","status":"active","lotMin":"1","lotMax":"100"}]}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
				orderCalls.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"reason":"IngressFull:hub"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		rc := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithHTTPClient(srv.Client()))
		trader := NewRestTraderWithOptions(rc, 200, ReadRetryOptions{
			MaxWait:      2 * time.Second,
			InitialDelay: 10 * time.Millisecond,
			MaxDelay:     40 * time.Millisecond,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		res, err := trader.CloseAllPositions(ctx, CloseOptions{})
		if err != nil {
			t.Fatalf("CloseAllPositions returned unexpected top-level error: %v", err)
		}
		if got := orderCalls.Load(); got != 1 {
			t.Fatalf("POST /api/v1/orders must never be retried; got %d attempts", got)
		}
		if len(res.Sent) != 0 || len(res.Failures) != 1 {
			t.Fatalf("expected 1 close failure, got %+v", res)
		}
		var apiErr *types.APIError
		if !errors.As(res.Failures[0].Err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable || apiErr.Reason != "IngressFull:hub" {
			t.Fatalf("unexpected close failure error: %v", res.Failures[0].Err)
		}
	})
}

func TestHedgeModePlanningAndExecution(t *testing.T) {
	// 1. Local position keys distinguish long and short legs on the same instrument.
	longPos := PositionFromREST(rest.PositionView{
		PositionID:   "2:long",
		Instrument:   2,
		PositionSide: types.PositionSideLong,
		Lots:         10,
	})
	shortPos := PositionFromREST(rest.PositionView{
		PositionID:   "2:short",
		Instrument:   2,
		PositionSide: types.PositionSideShort,
		Lots:         -6,
	})
	posMap := map[PositionKey]Position{
		longPos.Key():  longPos,
		shortPos.Key(): shortPos,
	}
	if len(posMap) != 2 {
		t.Fatalf("expected 2 distinct keys in hedge mode, got %d", len(posMap))
	}

	// 2. PlanCloseAll plans both legs with their respective closing side and positionSide.
	instMap := map[uint32]InstrumentMeta{
		2: {Instrument: 2, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 1, MaxQty: 100},
	}
	plan := PlanCloseAll([]Position{longPos, shortPos}, instMap, CloseOptions{})
	if len(plan.Skipped) != 0 || len(plan.Tickets) != 2 {
		t.Fatalf("unexpected hedge PlanCloseAll: %+v", plan)
	}
	if plan.Tickets[0].Side != types.SideSell || plan.Tickets[0].PositionSide != types.PositionSideLong || plan.Tickets[0].Qty != 10 {
		t.Fatalf("unexpected long close ticket: %+v", plan.Tickets[0])
	}
	if plan.Tickets[1].Side != types.SideBuy || plan.Tickets[1].PositionSide != types.PositionSideShort || plan.Tickets[1].Qty != 6 {
		t.Fatalf("unexpected short close ticket: %+v", plan.Tickets[1])
	}

	// Filter to a single leg via CloseOptions.PositionSide.
	shortOnly := PlanCloseAll([]Position{longPos, shortPos}, instMap, CloseOptions{PositionSide: types.PositionSideShort})
	if len(shortOnly.Tickets) != 1 || shortOnly.Tickets[0].PositionSide != types.PositionSideShort {
		t.Fatalf("expected only short leg ticket, got %+v", shortOnly.Tickets)
	}

	// 3. BuildTpSlTickets propagates PositionSide to both legs.
	tp := types.Uint128FromUint64(9000)
	sl := types.Uint128FromUint64(11000)
	tpslTickets, err := BuildTpSlTickets(TpSlRequest{
		Instrument:   2,
		PositionSide: types.PositionSideShort,
		PositionLots: -6,
		TakeProfit:   &tp,
		StopLoss:     &sl,
	})
	if err != nil {
		t.Fatalf("BuildTpSlTickets: %v", err)
	}
	if len(tpslTickets) != 2 || tpslTickets[0].PositionSide != types.PositionSideShort || tpslTickets[1].PositionSide != types.PositionSideShort {
		t.Fatalf("expected positionSide=short on both TP/SL tickets: %+v", tpslTickets)
	}

	// 4. RestTrader requires positionSide when both hedge legs are open on ClosePosition,
	// closes a single named leg, closes both on CloseAllPositions, and propagates positionSide on PlaceTpSl.
	var mu sync.Mutex
	var gotOrders []rest.NewOrderBody
	var gotTriggers []rest.PlaceTriggerBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
			_, _ = w.Write([]byte(`{"seq":"1","t":"1","positions":[{"positionId":"2:long","instrument":2,"positionSide":"long","lots":"10","basis":"0","realised":"0","fees":"0","funding":"0"},{"positionId":"2:short","instrument":2,"positionSide":"short","lots":"-6","basis":"0","realised":"0","fees":"0","funding":"0"}],"next":null}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instruments":
			_, _ = w.Write([]byte(`{"defSeq":"1","instruments":[{"instrument":2,"symbol":"XYZ-PERP","kind":"Perpetual","minQty":"1","maxQty":"100"}],"feedSeq":"1","releaseT":"1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
			var body rest.NewOrderBody
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotOrders = append(gotOrders, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"55","status":"filled","reports":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/triggers":
			var body rest.PlaceTriggerBody
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			gotTriggers = append(gotTriggers, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"outcome":"accepted","triggerId":"77","status":"new","reports":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rc := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithHTTPClient(srv.Client()))
	trader := NewRestTrader(rc, 500)

	// Calling ClosePosition without PositionSide when both legs are open must fail and send no order.
	if res, err := trader.ClosePosition(context.Background(), 2, CloseOptions{}); !errors.Is(err, ErrAmbiguousPositionSide) || res != nil {
		t.Fatalf("expected ErrAmbiguousPositionSide and nil result, got res=%+v err=%v", res, err)
	}
	if len(gotOrders) != 0 {
		t.Fatalf("expected 0 orders on ambiguous ClosePosition, got %d", len(gotOrders))
	}

	// Naming a single leg closes only that leg.
	closeLongRes, err := trader.ClosePosition(context.Background(), 2, CloseOptions{PositionSide: types.PositionSideLong})
	if err != nil {
		t.Fatalf("RestTrader.ClosePosition(long): %v", err)
	}
	if len(closeLongRes.Sent) != 1 || len(gotOrders) != 1 || gotOrders[0].PositionSide != types.PositionSideLong {
		t.Fatalf("unexpected single-leg REST ClosePosition: res=%+v orders=%+v", closeLongRes, gotOrders)
	}

	// CloseAllPositions still closes both legs on purpose.
	mu.Lock()
	gotOrders = nil
	mu.Unlock()
	closeAllRes, err := trader.CloseAllPositions(context.Background(), CloseOptions{})
	if err != nil {
		t.Fatalf("RestTrader.CloseAllPositions: %v", err)
	}
	if len(closeAllRes.Sent) != 2 || len(gotOrders) != 2 {
		t.Fatalf("expected 2 close orders from CloseAllPositions, got sent=%d orders=%d", len(closeAllRes.Sent), len(gotOrders))
	}
	if gotOrders[0].PositionSide != types.PositionSideLong || gotOrders[1].PositionSide != types.PositionSideShort {
		t.Fatalf("unexpected REST CloseAllPositions positionSides: %+v", gotOrders)
	}

	tpRes, err := trader.PlaceTpSl(context.Background(), TpSlRequest{
		Instrument:   2,
		PositionSide: types.PositionSideLong,
		PositionLots: 10,
		TakeProfit:   &sl,
	})
	if err != nil || len(tpRes.Placed) != 1 || len(gotTriggers) != 1 || gotTriggers[0].PositionSide != types.PositionSideLong {
		t.Fatalf("unexpected RestTrader.PlaceTpSl: res=%+v err=%v triggers=%+v", tpRes, err, gotTriggers)
	}
}

func TestRestTraderClosePositionHedgeAmbiguity(t *testing.T) {
	var mu sync.Mutex
	longLots := int64(3)
	shortLots := int64(-2)
	var gotOrders []rest.NewOrderBody

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
			mu.Lock()
			l, s := longLots, shortLots
			mu.Unlock()
			var parts []string
			if l != 0 {
				parts = append(parts, fmt.Sprintf(`{"positionId":"2:long","instrument":2,"positionSide":"long","lots":"%d","basis":"0","realised":"0","fees":"0","funding":"0"}`, l))
			}
			if s != 0 {
				parts = append(parts, fmt.Sprintf(`{"positionId":"2:short","instrument":2,"positionSide":"short","lots":"%d","basis":"0","realised":"0","fees":"0","funding":"0"}`, s))
			}
			_, _ = fmt.Fprintf(w, `{"seq":"1","t":"1","positions":[%s],"next":null}`, strings.Join(parts, ","))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instruments":
			_, _ = w.Write([]byte(`{"defSeq":"1","instruments":[{"instrument":2,"symbol":"XYZ-PERP","kind":"perpetual","minQty":"1","maxQty":"100"}],"feedSeq":"1","releaseT":"1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
			var body rest.NewOrderBody
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			gotOrders = append(gotOrders, body)
			switch body.PositionSide {
			case types.PositionSideLong:
				if body.Side == types.SideSell.WSString() {
					longLots -= int64(body.Qty)
				}
			case types.PositionSideShort:
				if body.Side == types.SideBuy.WSString() {
					shortLots += int64(body.Qty)
				}
			}
			oid := 700 + len(gotOrders)
			mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"outcome":"accepted","orderId":"%d","status":"filled","reports":[]}`, oid)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rc := rest.NewClient(rest.WithBaseURL(srv.URL), rest.WithHTTPClient(srv.Client()))
	trader := NewRestTrader(rc, 100)
	ctx := context.Background()

	// 1. Both legs open (long 3, short -2) in XYZ-PERP: calling without a leg errors and sends no order.
	res, err := trader.ClosePosition(ctx, 2, CloseOptions{})
	if err == nil {
		t.Fatalf("expected error when both hedge legs are open, got res=%+v", res)
	}
	if !errors.Is(err, ErrAmbiguousPositionSide) {
		t.Fatalf("expected ErrAmbiguousPositionSide, got %v", err)
	}
	if !strings.Contains(err.Error(), "XYZ-PERP") || !strings.Contains(err.Error(), "position_side") {
		t.Fatalf("error must name instrument and ask for position_side, got %q", err.Error())
	}
	mu.Lock()
	if len(gotOrders) != 0 || longLots != 3 || shortLots != -2 {
		mu.Unlock()
		t.Fatalf("expected no orders and unchanged positions (long=3, short=-2), got orders=%d long=%d short=%d", len(gotOrders), longLots, shortLots)
	}
	mu.Unlock()

	// 2. Same call with long leg named closes long only; short stays at 2 (-2).
	res, err = trader.ClosePosition(ctx, 2, CloseOptions{PositionSide: types.PositionSideLong})
	if err != nil {
		t.Fatalf("ClosePosition(long) err: %v", err)
	}
	if len(res.Sent) != 1 || res.Sent[0].Ticket.Side != types.SideSell || res.Sent[0].Ticket.Qty != 3 || res.Sent[0].Ticket.PositionSide != types.PositionSideLong {
		t.Fatalf("unexpected ClosePosition(long) result: %+v", res)
	}
	mu.Lock()
	if len(gotOrders) != 1 || longLots != 0 || shortLots != -2 {
		mu.Unlock()
		t.Fatalf("expected long=0 and short=-2 after closing long, got orders=%d long=%d short=%d", len(gotOrders), longLots, shortLots)
	}
	mu.Unlock()

	// 3. With only one leg open (short -2), calling without a leg closes it.
	res, err = trader.ClosePosition(ctx, 2, CloseOptions{})
	if err != nil {
		t.Fatalf("ClosePosition(single remaining leg) err: %v", err)
	}
	if len(res.Sent) != 1 || res.Sent[0].Ticket.Side != types.SideBuy || res.Sent[0].Ticket.Qty != 2 || res.Sent[0].Ticket.PositionSide != types.PositionSideShort {
		t.Fatalf("unexpected ClosePosition(single leg) result: %+v", res)
	}
	mu.Lock()
	if len(gotOrders) != 2 || longLots != 0 || shortLots != 0 {
		mu.Unlock()
		t.Fatalf("expected both positions flat after closing sole remaining leg, got orders=%d long=%d short=%d", len(gotOrders), longLots, shortLots)
	}
	mu.Unlock()
}

func TestWsTraderClosePositionHedgeAmbiguity(t *testing.T) {
	var mu sync.Mutex
	var received []map[string]any
	longLots := int64(3)
	shortLots := int64(-2)

	client, cleanup := startMockWsServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var frame map[string]any
			if err := json.Unmarshal(data, &frame); err != nil {
				return
			}
			mu.Lock()
			received = append(received, frame)
			if frame["type"] == "newOrder" {
				ps, _ := frame["positionSide"].(string)
				side, _ := frame["side"].(string)
				qtyStr, _ := frame["qty"].(string)
				var qty int64
				_, _ = fmt.Sscanf(qtyStr, "%d", &qty)
				switch types.PositionSide(ps) {
				case types.PositionSideLong:
					if side == types.SideSell.WSString() {
						longLots -= qty
					}
				case types.PositionSideShort:
					if side == types.SideBuy.WSString() {
						shortLots += qty
					}
				}
			}
			oid := 900 + len(received)
			mu.Unlock()

			if frame["type"] == "newOrder" {
				reqID, _ := frame["reqId"].(string)
				clOrdID, _ := frame["clOrdId"].(string)
				side, _ := frame["side"].(string)
				resp := fmt.Sprintf(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"1","session":7,"replayed":false,"orderId":"%d","clOrdId":%q,"instrument":2,"side":%q,"cumQty":"0","cumCash":"0","leaves":"0","status":"filled","reqRef":%q,"reqSession":7,"limit":"0"}`, oid, clOrdID, side, reqID)
				_ = conn.Write(ctx, websocket.MessageText, []byte(resp))
			}
		}
	})
	defer cleanup()

	trader := NewWsTrader(client, &WsTraderOptions{StartReqID: 1, StartClOrdID: 100})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	meta := InstrumentMeta{Instrument: 2, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 1, MaxQty: 100}
	snapshotPositions := func() []Position {
		mu.Lock()
		defer mu.Unlock()
		var out []Position
		if longLots != 0 {
			out = append(out, Position{PositionID: "2:long", Instrument: 2, PositionSide: types.PositionSideLong, Lots: longLots})
		}
		if shortLots != 0 {
			out = append(out, Position{PositionID: "2:short", Instrument: 2, PositionSide: types.PositionSideShort, Lots: shortLots})
		}
		return out
	}

	// 1. Both legs open (long 3, short -2) in XYZ-PERP: calling without a leg errors and sends no order.
	res, err := trader.CloseInstrumentPosition(ctx, 2, snapshotPositions(), &meta, CloseOptions{})
	if err == nil {
		t.Fatalf("expected error when both hedge legs are open over WS, got res=%+v", res)
	}
	if !errors.Is(err, ErrAmbiguousPositionSide) {
		t.Fatalf("expected ErrAmbiguousPositionSide, got %v", err)
	}
	if !strings.Contains(err.Error(), "XYZ-PERP") || !strings.Contains(err.Error(), "position_side") {
		t.Fatalf("error must name instrument and ask for position_side, got %q", err.Error())
	}
	mu.Lock()
	if len(received) != 0 || longLots != 3 || shortLots != -2 {
		mu.Unlock()
		t.Fatalf("expected no WS frames and unchanged positions (long=3, short=-2), got frames=%d long=%d short=%d", len(received), longLots, shortLots)
	}
	mu.Unlock()

	// 2. Same call with long leg named closes long only; short stays at 2 (-2).
	res, err = trader.CloseInstrumentPosition(ctx, 2, snapshotPositions(), &meta, CloseOptions{PositionSide: types.PositionSideLong})
	if err != nil {
		t.Fatalf("WsTrader.CloseInstrumentPosition(long) err: %v", err)
	}
	if len(res.Sent) != 1 || res.Sent[0].Ticket.Side != types.SideSell || res.Sent[0].Ticket.Qty != 3 || res.Sent[0].Ticket.PositionSide != types.PositionSideLong {
		t.Fatalf("unexpected WS CloseInstrumentPosition(long) result: %+v", res)
	}
	mu.Lock()
	if len(received) != 1 || received[0]["positionSide"] != "long" || longLots != 0 || shortLots != -2 {
		mu.Unlock()
		t.Fatalf("expected long=0 and short=-2 after WS closing long, got frames=%d long=%d short=%d", len(received), longLots, shortLots)
	}
	mu.Unlock()

	// 3. With only one leg open (short -2), calling without a leg closes it.
	res, err = trader.CloseInstrumentPosition(ctx, 2, snapshotPositions(), &meta, CloseOptions{})
	if err != nil {
		t.Fatalf("WsTrader.CloseInstrumentPosition(single remaining leg) err: %v", err)
	}
	if len(res.Sent) != 1 || res.Sent[0].Ticket.Side != types.SideBuy || res.Sent[0].Ticket.Qty != 2 || res.Sent[0].Ticket.PositionSide != types.PositionSideShort {
		t.Fatalf("unexpected WS CloseInstrumentPosition(single leg) result: %+v", res)
	}
	mu.Lock()
	if len(received) != 2 || received[1]["positionSide"] != "short" || longLots != 0 || shortLots != 0 {
		mu.Unlock()
		t.Fatalf("expected both positions flat after WS closing sole remaining leg, got frames=%d long=%d short=%d", len(received), longLots, shortLots)
	}
	mu.Unlock()

	// 4. WsTrader.ClosePosition with mismatched opts.PositionSide skips without sending an order.
	skipRes, err := trader.ClosePosition(ctx, Position{Instrument: 2, PositionSide: types.PositionSideShort, Lots: -2}, &meta, CloseOptions{PositionSide: types.PositionSideLong})
	if err != nil {
		t.Fatalf("WsTrader.ClosePosition mismatch err: %v", err)
	}
	if skipRes.Skipped == nil || skipRes.Skipped.Reason != CloseSkipFlatPosition || len(skipRes.Sent) != 0 {
		t.Fatalf("expected flat skip on mismatched PositionSide, got %+v", skipRes)
	}
	mu.Lock()
	if len(received) != 2 {
		mu.Unlock()
		t.Fatalf("expected no extra WS order on mismatched PositionSide, got %d frames", len(received))
	}
	mu.Unlock()
}

func TestPlanCloseInstrumentEdgeCases(t *testing.T) {
	meta := InstrumentMeta{Instrument: 2, Symbol: "XYZ-PERP", Kind: "perpetual", MinQty: 1, MaxQty: 100}

	t.Run("one open leg and one flat leg closes open leg without position_side", func(t *testing.T) {
		positions := []Position{
			{Instrument: 2, PositionSide: types.PositionSideLong, Lots: 3},
			{Instrument: 2, PositionSide: types.PositionSideShort, Lots: 0},
		}
		tickets, skipped, err := PlanCloseInstrument(2, positions, &meta, CloseOptions{})
		if err != nil || skipped != nil {
			t.Fatalf("expected ticket, got skipped=%+v err=%v", skipped, err)
		}
		if len(tickets) != 1 || tickets[0].Side != types.SideSell || tickets[0].Qty != 3 || tickets[0].PositionSide != types.PositionSideLong {
			t.Fatalf("unexpected tickets: %+v", tickets)
		}
	})

	t.Run("both legs open without meta falls back to numeric instrument id", func(t *testing.T) {
		positions := []Position{
			{Instrument: 42, PositionSide: types.PositionSideLong, Lots: 3},
			{Instrument: 42, PositionSide: types.PositionSideShort, Lots: -2},
		}
		_, _, err := PlanCloseInstrument(42, positions, nil, CloseOptions{})
		if !errors.Is(err, ErrAmbiguousPositionSide) {
			t.Fatalf("expected ErrAmbiguousPositionSide, got %v", err)
		}
		if !strings.Contains(err.Error(), "42") || !strings.Contains(err.Error(), "position_side") {
			t.Fatalf("expected numeric id and position_side in error, got %q", err.Error())
		}
	})
}
