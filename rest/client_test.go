// SPDX-License-Identifier: MIT

package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quantstratum/xynthex-go/types"
)

func TestRESTClientEndpoints(t *testing.T) {
	const testToken = "test-ed25519-token"

	mux := http.NewServeMux()
	mux.HandleFunc("/auth/config", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"apiOrigin":"","fixEndpoint":"xynthex.quantstratum.com:9878","googleEnabled":true,"guestEnabled":true,"sbeMdEndpoint":"xynthex.quantstratum.com:9880","sbeOeEndpoint":"xynthex.quantstratum.com:9879"}`))
	})
	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"runId":"run-1","phase":"running","sealed":false,"k":"1.0","verifyMismatch":0,"verifyUnverifiable":1}`))
	})
	mux.HandleFunc("/api/v1/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"openapi":"3.1.0"}`))
	})

	requireAuth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"reason":"NotAuthorized:missing token"}`))
				return
			}
			h(w, r)
		}
	}

	mux.HandleFunc("/api/v1/run", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"runId":"run-1","phase":"running","sealed":false,"verifyMismatch":0,"verifyUnverifiable":2,"cashDecimals":6,"xyzQuantum":"0.001","lagNs":"100","lateCount":"0","feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/instruments", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("status") != "active" {
			t.Errorf("expected status=active, got %q", r.URL.Query().Get("status"))
		}
		_, _ = w.Write([]byte(`{"defSeq":"5","instruments":[{"type":"instrumentDefinition","feedSeq":"1","releaseT":"10","defSeq":"5","eventT":"10","instrument":1,"symbol":"XYZ-USDC","kind":"spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"0.001","minQty":"1","maxQty":"1000000","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"none","status":"active"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/instruments/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"instrument":{"type":"instrumentDefinition","feedSeq":"1","releaseT":"10","defSeq":"5","eventT":"10","instrument":1,"symbol":"XYZ-USDC","kind":"spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"0.001","minQty":"1","maxQty":"1000000","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"none","status":"active"},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/reference", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"reference":{"refSeq":"9","index":{"eventT":"100","value":"100.25","stale":false},"forwards":[],"fixings":[]},"settlements":[],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/marks", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"marks":[{"instrument":1,"instSeq":"2","value":"100.50","openInterest":null,"status":"Active"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/funding/2", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"instrument":2,"funding":{"t":"200","rate":"0.0001","premium":"0.00005","interest":"0.00005","mark":"100.50"},"predicted":{"rate":"0.00012","premium":"0.00007","interest":"0.00005","nextFundingT":"3600000000000"},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/book/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"book":{"type":"bookSnapshot","feedSeq":"42","releaseT":"1000000","instrument":1,"instSeq":"7","part":0,"lastPart":true,"levels":[{"side":"bid","price":"10000","qty":"50"}]},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/trades/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "25" {
			t.Errorf("expected limit=25, got %q", r.URL.Query().Get("limit"))
		}
		_, _ = w.Write([]byte(`{"instrument":1,"trades":[{"tradeId":"99","price":"10001","qty":"10","takerSide":"bid"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/candles/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tf") != "1m" {
			t.Errorf("expected tf=1m, got %q", r.URL.Query().Get("tf"))
		}
		_, _ = w.Write([]byte(`{"instrument":1,"tf":"1m","bars":[{"t":"60","open":"10000","high":"10050","low":"9990","close":"10025","volume":"500","pq":"5012500","trades":12}],"older":false,"instSeq":"8","tradeId":"99","sinceT":"0","totalVolume":"500","totalPq":"5012500","gaps":[]}`))
	}))
	mux.HandleFunc("/api/v1/index", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tf":"1m","bars":[{"t":"60","open":"100.00","high":"100.50","low":"99.90","close":"100.25"}],"older":false,"gaps":[]}`))
	}))
	mux.HandleFunc("/api/v1/triggers", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"triggers":[{"triggerId":"10","clOrdId":"101","session":9,"instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}]}`))
	}))
	mux.HandleFunc("/api/v1/equity", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"equity":[{"t":"100","equity":"10000000000"}]}`))
	}))

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	c := NewClient(WithBaseURL(srv.URL), WithToken(testToken), WithHTTPClient(srv.Client()))

	cfg, err := c.AuthConfig(ctx)
	if err != nil || cfg.FIXEndpoint != "xynthex.quantstratum.com:9878" {
		t.Fatalf("AuthConfig failed: %+v err=%v", cfg, err)
	}
	st, err := c.Status(ctx)
	if err != nil || st.RunID != "run-1" || st.VerifyMismatch == nil || *st.VerifyMismatch != 0 || st.VerifyUnverifiable == nil || *st.VerifyUnverifiable != 1 {
		t.Fatalf("Status failed: %+v err=%v", st, err)
	}
	oa, err := c.OpenAPI(ctx)
	if err != nil || len(oa) == 0 {
		t.Fatalf("OpenAPI failed: err=%v", err)
	}
	run, err := c.Run(ctx)
	if err != nil || run.CashDecimals != 6 || run.XYZQuantum != "0.001" || run.VerifyMismatch == nil || *run.VerifyMismatch != 0 || run.VerifyUnverifiable == nil || *run.VerifyUnverifiable != 2 {
		t.Fatalf("Run failed: %+v err=%v", run, err)
	}
	insts, err := c.Instruments(ctx, "active")
	if err != nil || len(insts.Instruments) != 1 || insts.Instruments[0].Symbol != "XYZ-USDC" {
		t.Fatalf("Instruments failed: %+v err=%v", insts, err)
	}
	inst, err := c.Instrument(ctx, 1)
	if err != nil || inst.Instrument.Instrument != 1 {
		t.Fatalf("Instrument failed: %+v err=%v", inst, err)
	}
	ref, err := c.Reference(ctx)
	if err != nil || ref.Reference.Index == nil || ref.Reference.Index.Value != "100.25" {
		t.Fatalf("Reference failed: %+v err=%v", ref, err)
	}
	marks, err := c.Marks(ctx)
	if err != nil || len(marks.Marks) != 1 {
		t.Fatalf("Marks failed: %+v err=%v", marks, err)
	}
	fund, err := c.Funding(ctx, 2)
	if err != nil || fund.Funding == nil || fund.Funding.Rate != "0.0001" {
		t.Fatalf("Funding failed: %+v err=%v", fund, err)
	}
	book, err := c.Book(ctx, 1)
	if err != nil || len(book.Book.Levels) != 1 || book.Book.Levels[0].Price.Lo != 10000 {
		t.Fatalf("Book failed: %+v err=%v", book, err)
	}
	limit := uint32(25)
	trades, err := c.Trades(ctx, 1, &limit)
	if err != nil || len(trades.Trades) != 1 || trades.Trades[0].TradeID != 99 {
		t.Fatalf("Trades failed: %+v err=%v", trades, err)
	}
	candles, err := c.Candles(ctx, "1", &CandleQuery{TF: "1m"})
	if err != nil || len(candles.Bars) != 1 || candles.Bars[0].Close.Lo != 10025 {
		t.Fatalf("Candles failed: %+v err=%v", candles, err)
	}
	idx, err := c.Index(ctx, &CandleQuery{TF: "1m"})
	if err != nil || len(idx.Bars) != 1 || idx.Bars[0].Close != "100.25" {
		t.Fatalf("Index failed: %+v err=%v", idx, err)
	}
	trigs, err := c.Triggers(ctx)
	if err != nil || len(trigs.Triggers) != 1 || !trigs.Triggers[0].ReduceOnly {
		t.Fatalf("Triggers failed: %+v err=%v", trigs, err)
	}
	eq, err := c.Equity(ctx)
	if err != nil || len(eq.Equity) != 1 || eq.Equity[0].Equity.String() != "10000000000" {
		t.Fatalf("Equity failed: %+v err=%v", eq, err)
	}

	// Verify APIError decoding when unauthenticated.
	unauth := NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	_, err = unauth.Run(ctx)
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *types.APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", apiErr.StatusCode)
	}
	rc, ok := apiErr.ReasonCode()
	if !ok || rc != types.ReasonNotAuthorized {
		t.Fatalf("expected ReasonNotAuthorized, got ok=%v rc=%v", ok, rc)
	}
}

func TestRESTOrderEntryTriggersFillsAndSession(t *testing.T) {
	const testToken = "test-oe-token"
	mux := http.NewServeMux()

	requireAuth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"reason":"MissingScope"}`))
				return
			}
			h(w, r)
		}
	}

	mux.HandleFunc("/api/v1/orders", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"orders":[{"orderId":"500","clOrdId":"1001","session":9,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"}]}`))
		case http.MethodPost:
			var body NewOrderBody
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body.ClOrdID != 1001 || !body.PostOnly || !body.ReduceOnly || body.Price == nil || body.Price.Lo != 10000 {
				t.Errorf("unexpected NewOrderBody: %+v", body)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"outcome":"pending","orderId":"500","clOrdId":"1001","status":"new","cumQty":"0","leaves":"10","reports":[]}`))
		case http.MethodDelete:
			if r.URL.Query().Get("instrument") != "1" || r.URL.Query().Get("side") != "buy" || r.URL.Query().Get("triggers") != "true" {
				t.Errorf("unexpected mass cancel query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"outcome":"accepted","orders":3,"triggersCancelled":1,"reports":[]}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/api/v1/orders/500", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"order":{"orderId":"500","clOrdId":"1001","session":9,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"},"reports":[{"type":"orderAccepted"}]}`))
		case http.MethodPut:
			var body ReplaceBody
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Price.Lo != 10050 || body.Qty != 12 {
				t.Errorf("unexpected ReplaceBody: %+v err=%v", body, err)
			}
			_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"500","clOrdId":"1001","leaves":"12","reports":[]}`))
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"500","clOrdId":"1001","status":"cancelled","reports":[]}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/api/v1/client-orders/1001", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"order":{"orderId":"500","clOrdId":"1001","session":9,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"},"reports":[]}`))
		case http.MethodPut:
			var body ReplaceBody
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Price.Lo != 10075 || body.Qty != 8 {
				t.Errorf("unexpected client ReplaceBody: %+v err=%v", body, err)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"outcome":"pending","clOrdId":"1001","reports":[]}`))
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{"outcome":"accepted","clOrdId":"1001","reports":[]}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	mux.HandleFunc("/api/v1/triggers", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body PlaceTriggerBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ClOrdID != 2001 || body.OCO == nil || *body.OCO != 77 {
			t.Errorf("unexpected PlaceTriggerBody: %+v err=%v", body, err)
		}
		_, _ = w.Write([]byte(`{"outcome":"accepted","triggerId":"88","clOrdId":"2001","reports":[]}`))
	}))

	mux.HandleFunc("/api/v1/triggers/2001", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write([]byte(`{"outcome":"accepted","triggerId":"88","clOrdId":"2001","reports":[]}`))
	}))

	mux.HandleFunc("/api/v1/fills", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("from") != "10" || r.URL.Query().Get("limit") != "50" {
			t.Errorf("unexpected fills query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"fills":[{"tradeId":"7"}],"through":"20","latest":"25","oldest":"1"}`))
	}))

	mux.HandleFunc("/api/v1/session", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"session":9,"cod":"on"}`))
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{"session":9,"cod":"on","closed":true}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	c := NewClient(WithBaseURL(srv.URL), WithToken(testToken), WithHTTPClient(srv.Client()))

	orders, err := c.Orders(ctx)
	if err != nil || len(orders.Orders) != 1 || orders.Orders[0].OrderID != 500 {
		t.Fatalf("Orders failed: %+v err=%v", orders, err)
	}

	instID := uint32(1)
	px := types.Uint128FromUint64(10000)
	placed, err := c.PlaceOrder(ctx, NewOrderBody{
		ClOrdID:    1001,
		Instrument: &instID,
		Side:       types.SideBuy.WSString(),
		Qty:        10,
		OrdType:    types.OrdTypeLimit.WSString(),
		Price:      &px,
		Tif:        types.TifGTC.WSString(),
		PostOnly:   true,
		ReduceOnly: true,
	})
	if err != nil || placed.Outcome != "pending" || placed.OrderID == nil || *placed.OrderID != 500 {
		t.Fatalf("PlaceOrder failed: %+v err=%v", placed, err)
	}

	inst := uint32(1)
	trigsFlag := true
	mc, err := c.MassCancelOrders(ctx, &MassCancelQuery{
		Instrument: &inst,
		Side:       types.SideBuy.WSString(),
		Triggers:   &trigsFlag,
	})
	if err != nil || mc.Outcome != "accepted" || mc.Orders == nil || *mc.Orders != 3 || mc.TriggersCancelled == nil || *mc.TriggersCancelled != 1 {
		t.Fatalf("MassCancelOrders failed: %+v err=%v", mc, err)
	}

	view, err := c.OrderByID(ctx, 500)
	if err != nil || view.Order == nil || view.Order.OrderID != 500 || len(view.Reports) != 1 {
		t.Fatalf("OrderByID failed: %+v err=%v", view, err)
	}
	rep, err := c.ReplaceOrderByID(ctx, 500, ReplaceBody{Price: types.Uint128FromUint64(10050), Qty: 12})
	if err != nil || rep.Outcome != "accepted" || rep.Leaves == nil || *rep.Leaves != 12 {
		t.Fatalf("ReplaceOrderByID failed: %+v err=%v", rep, err)
	}
	cxl, err := c.CancelOrderByID(ctx, 500)
	if err != nil || cxl.Outcome != "accepted" || cxl.Status != "cancelled" {
		t.Fatalf("CancelOrderByID failed: %+v err=%v", cxl, err)
	}

	cview, err := c.OrderByClientID(ctx, 1001)
	if err != nil || cview.Order == nil || cview.Order.ClOrdID != 1001 {
		t.Fatalf("OrderByClientID failed: %+v err=%v", cview, err)
	}
	crep, err := c.ReplaceOrderByClientID(ctx, 1001, ReplaceBody{Price: types.Uint128FromUint64(10075), Qty: 8})
	if err != nil || crep.Outcome != "pending" {
		t.Fatalf("ReplaceOrderByClientID failed: %+v err=%v", crep, err)
	}
	ccxl, err := c.CancelOrderByClientID(ctx, 1001)
	if err != nil || ccxl.Outcome != "accepted" {
		t.Fatalf("CancelOrderByClientID failed: %+v err=%v", ccxl, err)
	}

	oco := types.U64(77)
	pt, err := c.PlaceTrigger(ctx, PlaceTriggerBody{
		ClOrdID:    2001,
		Instrument: 1,
		Side:       types.SideSell.WSString(),
		Qty:        5,
		Source:     types.TriggerSourceMark.WSString(),
		Op:         types.TriggerOpAtOrBelow.WSString(),
		Level:      types.Uint128FromUint64(9900),
		OrdType:    types.OrdTypeMarket.WSString(),
		Tif:        types.TifIOC.WSString(),
		ReduceOnly: true,
		OCO:        &oco,
	})
	if err != nil || pt.Outcome != "accepted" || pt.TriggerID == nil || *pt.TriggerID != 88 {
		t.Fatalf("PlaceTrigger failed: %+v err=%v", pt, err)
	}
	ct, err := c.CancelTrigger(ctx, 2001)
	if err != nil || ct.Outcome != "accepted" {
		t.Fatalf("CancelTrigger failed: %+v err=%v", ct, err)
	}

	from := uint64(10)
	lim := uint32(50)
	fills, err := c.Fills(ctx, &FillsQuery{From: &from, Limit: &lim})
	if err != nil || len(fills.Fills) != 1 || fills.Through != 20 || fills.Latest != 25 || fills.Oldest == nil || *fills.Oldest != 1 {
		t.Fatalf("Fills failed: %+v err=%v", fills, err)
	}

	sess, err := c.Session(ctx)
	if err != nil || sess.Session == nil || *sess.Session != 9 || sess.Cod == nil || *sess.Cod != "on" {
		t.Fatalf("Session failed: %+v err=%v", sess, err)
	}
	closedSess, err := c.CloseSession(ctx)
	if err != nil || closedSess.Closed == nil || !*closedSess.Closed {
		t.Fatalf("CloseSession failed: %+v err=%v", closedSess, err)
	}

	// Verify 403 MissingScope surfaces as *types.APIError.
	noScope := NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	_, err = noScope.Orders(ctx)
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden || apiErr.Reason != "MissingScope" {
		t.Fatalf("expected 403 MissingScope APIError, got %v", err)
	}
}

func TestRESTAccountPositionsFillsADLAndErrorDetail(t *testing.T) {
	const testToken = "test-v121-token"
	mux := http.NewServeMux()

	requireAuth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"reason":"NotAuthorized"}`))
				return
			}
			h(w, r)
		}
	}

	mux.HandleFunc("/api/v1/account", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"seq":"120",
			"t":"1700000000",
			"positionCount":2,
			"collateral":{"seq":"119","t":"1699999999","cash":"5000000","xyz":"1000","equity":"5250000","collateral":"5100000","im":"300000","mm":"150000"},
			"liquidation":{"state":"ended","outcome":"recovered","seq":"100","t":"1699999000"},
			"settled":[{"seq":"90","t":"1699998000","instrument":4,"lots":"-10","price":"102.50","cash":"250000"}]
		}`))
	}))

	mux.HandleFunc("/api/v1/positions", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("instrument") != "3" || q.Get("underlying") != "XYZ" || q.Get("kind") != "option" ||
			q.Get("ids") != "pos-a,pos-b" || q.Get("limit") != "25" || q.Get("cursor") != "cur-1" ||
			q.Get("includeGreeks") != "true" {
			t.Errorf("unexpected positions query: %s", r.URL.RawQuery)
		}
		pids := q["positionId"]
		if len(pids) != 2 || pids[0] != "pos-1" || pids[1] != "pos-2" {
			t.Errorf("unexpected positionId query params: %v", pids)
		}
		_, _ = w.Write([]byte(`{
			"seq":"121",
			"t":"1700000001",
			"positions":[{
				"positionId":"pos-1",
				"instrument":3,
				"lots":"10",
				"basis":"100000",
				"realised":"5000",
				"fees":"-200",
				"funding":"100",
				"entryPrice":"10.00",
				"mark":"11.25",
				"upnl":"12500",
				"im":"20000",
				"mm":"10000",
				"greeks":{
					"forward":"100.50",
					"iv":"0.65",
					"unit":{"delta":"0.52","gamma":"0.015","vega":"0.12","theta":"-0.04"},
					"position":{"delta":"5.20","gamma":"0.150","vega":"1.20","theta":"-0.40"}
				}
			}],
			"next":"cur-2",
			"missing":["pos-2"],
			"greeks":[{"underlying":"XYZ","delta":"5.20","gamma":"0.150","vega":"1.20","theta":"-0.40"}]
		}`))
	}))

	mux.HandleFunc("/api/v1/positions/pos-1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("includeGreeks") != "false" {
			t.Errorf("expected includeGreeks=false, got %q", r.URL.Query().Get("includeGreeks"))
		}
		_, _ = w.Write([]byte(`{
			"seq":"122",
			"t":"1700000002",
			"position":{"positionId":"pos-1","instrument":3,"lots":"10","basis":"100000","realised":"5000","fees":"-200","funding":"100"}
		}`))
	}))

	mux.HandleFunc("/api/v1/positions/missing-pos", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"reason":"UnknownPosition","param":"positionId","detail":"no open position"}`))
	}))

	mux.HandleFunc("/api/v1/fills", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("adl") != "true" {
			t.Errorf("expected adl=true, got %q", r.URL.Query().Get("adl"))
		}
		_, _ = w.Write([]byte(`{"fills":[{"tradeId":"99"}],"through":"30","latest":"30"}`))
	}))

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	c := NewClient(WithBaseURL(srv.URL), WithToken(testToken), WithHTTPClient(srv.Client()))

	acct, err := c.Account(ctx)
	if err != nil {
		t.Fatalf("Account failed: %v", err)
	}
	if acct.PositionCount != 2 || acct.Collateral == nil || acct.Collateral.Equity.String() != "5250000" ||
		acct.Liquidation == nil || acct.Liquidation.Outcome != "recovered" || len(acct.Settled) != 1 || acct.Settled[0].Lots != -10 {
		t.Fatalf("unexpected AccountAnswer: %+v", acct)
	}

	inst := uint32(3)
	lim := uint32(25)
	incTrue := true
	posList, err := c.Positions(ctx, &PositionsParams{
		Instrument:    &inst,
		Underlying:    "XYZ",
		Kind:          "option",
		PositionIDs:   []string{"pos-1", "pos-2"},
		IDs:           "pos-a,pos-b",
		Limit:         &lim,
		Cursor:        "cur-1",
		IncludeGreeks: &incTrue,
	})
	if err != nil {
		t.Fatalf("Positions failed: %v", err)
	}
	if len(posList.Positions) != 1 || posList.Next == nil || *posList.Next != "cur-2" ||
		len(posList.Missing) != 1 || posList.Missing[0] != "pos-2" ||
		len(posList.Greeks) != 1 || posList.Greeks[0].Underlying != "XYZ" {
		t.Fatalf("unexpected PositionsAnswer: %+v", posList)
	}
	p := posList.Positions[0]
	if p.PositionID != "pos-1" || p.Greeks == nil || p.Greeks.IV == nil || *p.Greeks.IV != "0.65" || p.Greeks.Position.Delta != "5.20" {
		t.Fatalf("unexpected PositionView: %+v", p)
	}

	incFalse := false
	single, err := c.Position(ctx, "pos-1", &incFalse)
	if err != nil || single.Position.PositionID != "pos-1" || single.Position.Lots != 10 {
		t.Fatalf("Position failed: %+v err=%v", single, err)
	}

	_, err = c.Position(ctx, "missing-pos", nil)
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *types.APIError, got %T: %v", err, err)
	}
	rc, ok := apiErr.ReasonCode()
	if apiErr.StatusCode != http.StatusNotFound || !ok || rc != types.ReasonUnknownPosition ||
		apiErr.Param != "positionId" || apiErr.Detail != "no open position" {
		t.Fatalf("unexpected APIError: %+v", apiErr)
	}

	adl := true
	fills, err := c.Fills(ctx, &FillsQuery{ADL: &adl})
	if err != nil || len(fills.Fills) != 1 || fills.Through != 30 {
		t.Fatalf("Fills(adl=true) failed: %+v err=%v", fills, err)
	}
}

func TestRESTV1212Additions(t *testing.T) {
	const testToken = "test-v1212-token"
	mux := http.NewServeMux()

	requireAuth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+testToken {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"reason":"NotAuthorized"}`))
				return
			}
			h(w, r)
		}
	}

	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"runId":"run-2",
			"phase":"running",
			"sealed":false,
			"history":{
				"state":"running",
				"written":"100",
				"dropped":"0",
				"skipped":"1",
				"restartStreak":"0",
				"failed":null,
				"accountDropped":"3"
			}
		}`))
	})

	mux.HandleFunc("/api/v1/runs", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("before") != "1700000500" || r.URL.Query().Get("limit") != "10" {
			t.Errorf("unexpected runs query: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{
			"runs":[
				{"runId":"run-2","status":"running","startWall":"1700000100","endWall":null,"startT":"0","endT":null},
				{"runId":"run-1","status":"ended","startWall":"1699900000","endWall":"1700000000","startT":"0","endT":"86400000000000"}
			],
			"next":"1699900000"
		}`))
	}))

	mux.HandleFunc("/api/v1/instruments", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"runId":"run-2","defSeq":"1","instruments":[],"feedSeq":"10","releaseT":"100"}`))
	}))

	mux.HandleFunc("/api/v1/orders", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, hasInst := raw["instrument"]; hasInst {
			t.Errorf("expected instrument to be omitted when symbol is used, got %v", raw["instrument"])
		}
		if raw["symbol"] != "XYZ-PERP" {
			t.Errorf("expected symbol=XYZ-PERP, got %v", raw["symbol"])
		}
		_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"701","clOrdId":"3001","status":"new","cumQty":"0","leaves":"5","reports":[]}`))
	}))

	mux.HandleFunc("/api/v1/fills", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("runId") == "unknown-run" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"reason":"UnknownRun"}`))
			return
		}
		if r.URL.Query().Get("runId") != "run-1" {
			t.Errorf("expected runId=run-1, got %q", r.URL.Query().Get("runId"))
		}
		_, _ = w.Write([]byte(`{"runId":"run-1","fills":[{"tradeId":"42"}],"through":"10","latest":"10"}`))
	}))

	mux.HandleFunc("/api/v1/account", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"seq":"15",
			"t":"1700000200",
			"positionCount":1,
			"collateral":null,
			"liquidation":null,
			"settled":[{"seq":"1","t":"0","instrument":0,"lots":"5","price":"101.25","cash":"50000","atRunStart":"XYZ-20270107-1000-C"}],
			"previousRun":{"runId":"run-1","realised":"120000","fees":"-5000","funding":"2500"}
		}`))
	}))

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	c := NewClient(WithBaseURL(srv.URL), WithToken(testToken), WithHTTPClient(srv.Client()))

	st, err := c.Status(ctx)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if st.History == nil || st.History.State != "running" || st.History.Written != 100 ||
		st.History.AccountDropped == nil || *st.History.AccountDropped != 3 {
		t.Fatalf("unexpected StatusAnswer.History: %+v", st.History)
	}

	before := uint64(1700000500)
	lim := uint32(10)
	runs, err := c.Runs(ctx, &RunsParams{Before: &before, Limit: &lim})
	if err != nil {
		t.Fatalf("Runs failed: %v", err)
	}
	if len(runs.Runs) != 2 || runs.Next == nil || *runs.Next != 1699900000 {
		t.Fatalf("unexpected RunsAnswer: %+v", runs)
	}
	if runs.Runs[0].RunID != "run-2" || runs.Runs[0].Status != "running" || runs.Runs[0].EndWall != nil || runs.Runs[0].EndT != nil {
		t.Fatalf("unexpected running RunRow: %+v", runs.Runs[0])
	}
	if runs.Runs[1].RunID != "run-1" || runs.Runs[1].Status != "ended" ||
		runs.Runs[1].EndWall == nil || *runs.Runs[1].EndWall != 1700000000 ||
		runs.Runs[1].EndT == nil || *runs.Runs[1].EndT != 86400000000000 {
		t.Fatalf("unexpected ended RunRow: %+v", runs.Runs[1])
	}

	insts, err := c.Instruments(ctx, "")
	if err != nil || insts.RunID != "run-2" {
		t.Fatalf("Instruments runId failed: %+v err=%v", insts, err)
	}

	px := types.Uint128FromUint64(10500)
	placed, err := c.PlaceOrder(ctx, NewOrderBody{
		ClOrdID: 3001,
		Symbol:  "XYZ-PERP",
		Side:    types.SideBuy.WSString(),
		Qty:     5,
		OrdType: types.OrdTypeLimit.WSString(),
		Price:   &px,
		Tif:     types.TifGTC.WSString(),
	})
	if err != nil || placed.Outcome != "accepted" || placed.OrderID == nil || *placed.OrderID != 701 {
		t.Fatalf("PlaceOrder by symbol failed: %+v err=%v", placed, err)
	}

	fills, err := c.Fills(ctx, &FillsQuery{RunID: "run-1"})
	if err != nil || fills.RunID != "run-1" || len(fills.Fills) != 1 {
		t.Fatalf("Fills(runId=run-1) failed: %+v err=%v", fills, err)
	}

	_, err = c.Fills(ctx, &FillsQuery{RunID: "unknown-run"})
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || apiErr.Reason != "UnknownRun" {
		t.Fatalf("expected 404 UnknownRun APIError, got %v", err)
	}

	acct, err := c.Account(ctx)
	if err != nil {
		t.Fatalf("Account failed: %v", err)
	}
	if len(acct.Settled) != 1 || acct.Settled[0].AtRunStart != "XYZ-20270107-1000-C" || acct.Settled[0].Instrument != 0 {
		t.Fatalf("unexpected AccountAnswer.Settled: %+v", acct.Settled)
	}
	if acct.PreviousRun == nil || acct.PreviousRun.RunID != "run-1" ||
		acct.PreviousRun.Realised.String() != "120000" ||
		acct.PreviousRun.Fees.String() != "-5000" ||
		acct.PreviousRun.Funding.String() != "2500" {
		t.Fatalf("unexpected AccountAnswer.PreviousRun: %+v", acct.PreviousRun)
	}
}

func TestRESTAccountCollateralClosedTotals(t *testing.T) {
	const testToken = "test-v1237-token"
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/account", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"reason":"NotAuthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"seq":"200",
			"t":"1700000500",
			"positionCount":0,
			"collateral":{
				"seq":"199",
				"t":"1700000499",
				"cash":"5050000",
				"xyz":"0",
				"equity":"5050000",
				"collateral":"5050000",
				"im":"0",
				"mm":"0",
				"closed":{"realised":"75000","fees":"-1500","funding":"3200"}
			},
			"liquidation":null,
			"settled":[]
		}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(WithBaseURL(srv.URL), WithToken(testToken), WithHTTPClient(srv.Client()))
	acct, err := c.Account(context.Background())
	if err != nil {
		t.Fatalf("Account failed: %v", err)
	}
	if acct.Collateral == nil || acct.Collateral.Closed == nil {
		t.Fatalf("expected non-nil Collateral.Closed, got %+v", acct.Collateral)
	}
	closed := acct.Collateral.Closed
	if closed.Realised.String() != "75000" || closed.Fees.String() != "-1500" || closed.Funding.String() != "3200" {
		t.Fatalf("unexpected Collateral.Closed: %+v", closed)
	}
}

func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("strict decode %T failed: %v\npayload: %s", dst, err, raw)
	}
}

func TestRESTCandlesAndIndexDecodeEveryField(t *testing.T) {
	candlesRaw := `{
		"instrument": 1,
		"symbol": "XYZ-USDC",
		"tf": "1m",
		"bars": [
			{
				"t": "1735200000000000000",
				"open": "10010",
				"high": "10085",
				"low": "9980",
				"close": "10045",
				"volume": "2450",
				"pq": "24588250",
				"trades": 37
			}
		],
		"older": true,
		"instSeq": "512",
		"tradeId": "9001",
		"sinceT": "1735199940000000000",
		"totalVolume": "2450",
		"totalPq": "24588250",
		"viewSeq": "10",
		"complete": true,
		"dropped": "0",
		"runId": "run-2026-12-26",
		"runStart": "1735171200000000000",
		"gaps": [
			{"from": "1735190000000000000", "to": "1735190060000000000", "reason": "overflow", "releases": "4"}
		],
		"segment": "current",
		"feedSeq": "8800",
		"releaseT": "1735200059000000000"
	}`

	var candles CandlesAnswer
	decodeStrict(t, candlesRaw, &candles)
	if candles.Instrument == nil || *candles.Instrument != 1 || len(candles.Bars) != 1 {
		t.Fatalf("unexpected CandlesAnswer: %+v", candles)
	}
	b := candles.Bars[0]
	if b.T != 1735200000000000000 ||
		b.Open.String() != "10010" ||
		b.High.String() != "10085" ||
		b.Low.String() != "9980" ||
		b.Close.String() != "10045" ||
		b.Volume != 2450 ||
		b.PQ.String() != "24588250" ||
		b.Trades != 37 {
		t.Fatalf("unexpected candle bar: %+v", b)
	}
	if len(candles.Gaps) != 1 || candles.Gaps[0].Releases != 4 || candles.Gaps[0].Reason != "overflow" {
		t.Fatalf("unexpected candle gaps: %+v", candles.Gaps)
	}

	indexRaw := `{
		"tf": "1m",
		"bars": [
			{
				"t": "1735200000000000000",
				"open": "100.10",
				"high": "100.85",
				"low": "99.80",
				"close": "100.45"
			}
		],
		"older": false,
		"gaps": []
	}`

	var idx IndexAnswer
	decodeStrict(t, indexRaw, &idx)
	if len(idx.Bars) != 1 {
		t.Fatalf("unexpected IndexAnswer: %+v", idx)
	}
	ib := idx.Bars[0]
	if ib.T != 1735200000000000000 ||
		ib.Open != "100.10" ||
		ib.High != "100.85" ||
		ib.Low != "99.80" ||
		ib.Close != "100.45" {
		t.Fatalf("unexpected index bar: %+v", ib)
	}
}

func TestRESTAllResponsesStrictContract(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		dst  func() any
		chk  func(t *testing.T, v any)
	}{
		{
			name: "AuthConfig",
			raw:  `{"apiOrigin":"https://xynthex.quantstratum.com","fixEndpoint":"xynthex.quantstratum.com:9878","googleEnabled":true,"guestEnabled":true,"sbeMdEndpoint":"xynthex.quantstratum.com:9880","sbeOeEndpoint":"xynthex.quantstratum.com:9879"}`,
			dst:  func() any { return &AuthConfig{} },
		},
		{
			name: "StatusAnswer",
			raw:  `{"runId":"run-9","phase":"live","sealed":false,"k":"1.0","t":"5000","startT":"1000","endT":"9000","startWall":"1735171200000000000","endWall":"1735257600000000000","previous":{"runId":"run-8","verification":"verified","outputHash":"abcd1234"},"verifyMismatch":0,"verifyUnverifiable":1,"waitingFor":"none","waitingOn":"","history":{"state":"running","written":"100","dropped":"0","skipped":"1","restartStreak":"0","accountDropped":"2","failed":null}}`,
			dst:  func() any { return &StatusAnswer{} },
			chk: func(t *testing.T, v any) {
				s := v.(*StatusAnswer)
				if s.Previous == nil || s.Previous.RunID != "run-8" || s.Previous.OutputHash != "abcd1234" {
					t.Fatalf("unexpected StatusAnswer.Previous: %+v", s.Previous)
				}
			},
		},
		{
			name: "RunAnswer",
			raw:  `{"runId":"run-9","phase":"live","sealed":false,"k":"1.0","t":"5000","startT":"1000","endT":"9000","startWall":"1735171200000000000","endWall":"1735257600000000000","previous":{"runId":"run-8","verification":"unverifiable","reason":"missing"},"verifyMismatch":0,"verifyUnverifiable":1,"cashDecimals":6,"xyzQuantum":"0.001","economics":{"fees":{"linear":{"makerBps":"-1","takerBps":"4","basis":"notional"},"option":{"makerBps":"2","takerBps":"5","basis":"underlyingCapped","cap":"0.125"}},"margin":{"rule":"xynthex-scenario-pm/1","imRate":"0.10","mmRate":"0.05","optIm":"0.15","optFloor":"0.05","pm":{"imPriceMoves":["-0.15","0","0.15"],"mmPriceMoves":["-0.10","0","0.10"],"volMoves":["-0.2","0","0.2"],"shortOptionFloorIm":"0.05","shortOptionFloorMm":"0.025","linearSpreadFloorIm":"0.02","linearSpreadFloorMm":"0.01"}}},"lagNs":"500","lateCount":"0","feedSeq":"42","releaseT":"5000"}`,
			dst:  func() any { return &RunAnswer{} },
			chk: func(t *testing.T, v any) {
				r := v.(*RunAnswer)
				if r.Economics == nil || r.Economics.Margin.Pm == nil || r.Economics.Fees.Option.Cap != "0.125" {
					t.Fatalf("unexpected RunAnswer.Economics: %+v", r.Economics)
				}
			},
		},
		{
			name: "RunsAnswer",
			raw:  `{"runs":[{"runId":"run-9","status":"running","startWall":"1735171200000000000","endWall":null,"startT":"1000","endT":null}],"next":"1735000000000000000"}`,
			dst:  func() any { return &RunsAnswer{} },
		},
		{
			name: "InstrumentsAnswer",
			raw:  `{"runId":"run-9","defSeq":"5","instruments":[{"type":"instrumentDefinition","feedSeq":"1","releaseT":"10","defSeq":"5","eventT":"10","instrument":1,"symbol":"XYZ-USDC","kind":"Spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"0.001","minQty":"1","maxQty":"1000000","feeSchedule":0,"expiry":"0","listingTime":"0","settlementWindow":"300000000000","strike":"0","putCall":"None","status":"Active"}],"past":[{"symbol":"XYZ-20261201-100-C","kind":"Option","underlying":"XYZ","quote":"USDC","settlement":"USDC","expiry":"1733011200000000000","strike":"100","putCall":"Call","tick":"0.01","lot":"0.01","contractSize":"1","status":"Expired","statusT":"1733011200000000000","lastInstrument":42}],"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &InstrumentsAnswer{} },
			chk: func(t *testing.T, v any) {
				a := v.(*InstrumentsAnswer)
				if len(a.Past) != 1 || a.Past[0].LastInstrument != 42 || a.Past[0].Status == nil || *a.Past[0].Status != "Expired" {
					t.Fatalf("unexpected PastInstrument: %+v", a.Past)
				}
			},
		},
		{
			name: "InstrumentAnswer",
			raw:  `{"instrument":{"type":"instrumentDefinition","feedSeq":"1","releaseT":"10","defSeq":"5","eventT":"10","instrument":1,"symbol":"XYZ-USDC","kind":"Spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"0.001","minQty":"1","maxQty":"1000000","feeSchedule":0,"expiry":"0","listingTime":"0","strike":"0","putCall":"None","status":"Active"},"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &InstrumentAnswer{} },
		},
		{
			name: "ReferenceAnswer",
			raw:  `{"reference":{"type":"refSnapshot","feedSeq":"42","releaseT":"1000000","refSeq":"9","index":{"eventT":"100","value":"100.25","stale":false},"forwards":[{"expiry":"9999","eventT":"100","value":"101.00"}],"fixings":[{"expiry":"9999","k":"1","value":"100.25"}]},"settlements":[{"expiry":"8888","price":"99.50"}],"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &ReferenceAnswer{} },
		},
		{
			name: "MarksAnswer",
			raw:  `{"marks":[{"instrument":2,"instSeq":"10","value":"100.50","openInterest":"500","status":"Active"}],"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &MarksAnswer{} },
			chk: func(t *testing.T, v any) {
				m := v.(*MarksAnswer)
				if len(m.Marks) != 1 || m.Marks[0].Status != "Active" || m.Marks[0].OpenInterest == nil || *m.Marks[0].OpenInterest != 500 {
					t.Fatalf("unexpected MarksAnswer: %+v", m)
				}
			},
		},
		{
			name: "FundingAnswer",
			raw:  `{"instrument":2,"funding":{"t":"3600000000000","rate":"0.0001","premium":"0.00005","interest":"0.00005","mark":"100.50"},"predicted":{"rate":"0.00012","premium":"0.00007","interest":"0.00005","nextFundingT":"7200000000000"},"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &FundingAnswer{} },
			chk: func(t *testing.T, v any) {
				f := v.(*FundingAnswer)
				if f.Funding == nil || f.Funding.T != 3600000000000 || f.Predicted == nil || f.Predicted.NextFundingT != 7200000000000 {
					t.Fatalf("unexpected FundingAnswer: %+v", f)
				}
			},
		},
		{
			name: "BookAnswer",
			raw:  `{"book":{"type":"bookSnapshot","feedSeq":"42","releaseT":"1000000","instrument":1,"instSeq":"7","part":0,"lastPart":true,"levels":[{"side":"bid","price":"10000","qty":"50"}]},"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &BookAnswer{} },
		},
		{
			name: "TradesAnswer",
			raw:  `{"instrument":1,"trades":[{"tradeId":"99","price":"10001","qty":"10","takerSide":"bid"}],"feedSeq":"42","releaseT":"1000000"}`,
			dst:  func() any { return &TradesAnswer{} },
		},
		{
			name: "TriggersAnswer",
			raw:  `{"triggers":[{"triggerId":"10","clOrdId":"101","session":9,"instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}]}`,
			dst:  func() any { return &TriggersAnswer{} },
			chk: func(t *testing.T, v any) {
				tr := v.(*TriggersAnswer)
				if len(tr.Triggers) != 1 || tr.Triggers[0].Session != 9 {
					t.Fatalf("unexpected TriggersAnswer: %+v", tr)
				}
			},
		},
		{
			name: "EquityAnswer",
			raw:  `{"equity":[{"t":"100","equity":"10000000000"}]}`,
			dst:  func() any { return &EquityAnswer{} },
		},
		{
			name: "OrdersAnswer",
			raw:  `{"orders":[{"orderId":"500","clOrdId":"1001","session":9,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"}]}`,
			dst:  func() any { return &OrdersAnswer{} },
		},
		{
			name: "OrderAnswer",
			raw:  `{"outcome":"rejected","reason":"Unsupported","param":"tif","detail":"market child takes no tif","orderId":"500","clOrdId":"1001","triggerId":"10","status":"rejected","cumQty":"0","leaves":"0","reports":[]}`,
			dst:  func() any { return &OrderAnswer{} },
		},
		{
			name: "MassCancelAnswer",
			raw:  `{"outcome":"accepted","reason":"","param":"","detail":"","orders":3,"triggersCancelled":1,"reports":[]}`,
			dst:  func() any { return &MassCancelAnswer{} },
		},
		{
			name: "OrderView",
			raw:  `{"order":{"orderId":"500","clOrdId":"1001","session":9,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"},"reports":[]}`,
			dst:  func() any { return &OrderView{} },
		},
		{
			name: "FillsAnswer",
			raw:  `{"runId":"run-9","fills":[{"tradeId":"7"}],"through":"20","latest":"25","oldest":"1"}`,
			dst:  func() any { return &FillsAnswer{} },
		},
		{
			name: "SessionAnswer",
			raw:  `{"session":9,"cod":"on","closed":true}`,
			dst:  func() any { return &SessionAnswer{} },
		},
		{
			name: "AccountAnswer",
			raw:  `{"seq":"120","t":"1700000000","positionCount":2,"collateral":{"seq":"119","t":"1699999999","cash":"5000000","xyz":"1000","equity":"5250000","collateral":"5100000","im":"300000","mm":"150000","closed":{"realised":"1000","fees":"-100","funding":"50"}},"liquidation":{"state":"ended","outcome":"recovered","seq":"100","t":"1699999000"},"settled":[{"seq":"90","t":"1699998000","instrument":4,"lots":"-10","price":"102.50","cash":"250000","atRunStart":"XYZ-20261201-100-C"}],"previousRun":{"runId":"run-8","realised":"100","fees":"-10","funding":"5"}}`,
			dst:  func() any { return &AccountAnswer{} },
		},
		{
			name: "PositionsAnswer",
			raw:  `{"seq":"121","t":"1700000001","positions":[{"positionId":"3","instrument":3,"lots":"10","basis":"100000","realised":"5000","fees":"-200","funding":"100","entryPrice":"10.00","mark":"11.25","upnl":"12500","im":"20000","mm":"10000","greeks":{"forward":"100.50","iv":"0.65","unit":{"delta":"0.52","gamma":"0.015","vega":"0.12","theta":"-0.04"},"position":{"delta":"5.20","gamma":"0.150","vega":"1.20","theta":"-0.40"}}}],"next":"cur-2","missing":["99"],"greeks":[{"underlying":"XYZ","delta":"5.20","gamma":"0.150","vega":"1.20","theta":"-0.40"}]}`,
			dst:  func() any { return &PositionsAnswer{} },
			chk: func(t *testing.T, v any) {
				p := v.(*PositionsAnswer)
				if len(p.Greeks) != 1 || p.Greeks[0].Delta != "5.20" {
					t.Fatalf("unexpected PositionsAnswer.Greeks: %+v", p.Greeks)
				}
			},
		},
		{
			name: "PositionAnswer",
			raw:  `{"seq":"122","t":"1700000002","position":{"positionId":"3","instrument":3,"lots":"10","basis":"100000","realised":"5000","fees":"-200","funding":"100"}}`,
			dst:  func() any { return &PositionAnswer{} },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.dst()
			decodeStrict(t, tc.raw, target)
			if tc.chk != nil {
				tc.chk(t, target)
			}
		})
	}
}

func TestAPIErrorBookRefusedReports(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	cases := []struct {
		name        string
		statusCode  int
		body        string
		wantReason  string
		wantText    string
		wantSubCode *int
		wantErr     string
	}{
		{
			name:        "BookRefusedInsufficientLiquidity",
			statusCode:  http.StatusUnprocessableEntity,
			body:        `{"outcome":"rejected","reason":"BookRefused","reports":[{"type":"orderRejected","reason":"BookRefused","subCode":13,"text":"InsufficientLiquidity"}]}`,
			wantReason:  "BookRefused",
			wantText:    "InsufficientLiquidity",
			wantSubCode: intPtr(13),
			wantErr:     "xynthex api error (status 422): BookRefused (InsufficientLiquidity)",
		},
		{
			name:        "BookRefusedSelfTradePrevention",
			statusCode:  http.StatusUnprocessableEntity,
			body:        `{"outcome":"rejected","reason":"BookRefused","reports":[{"type":"orderRejected","reason":"BookRefused","subCode":14,"text":"SelfTradePrevention"}]}`,
			wantReason:  "BookRefused",
			wantText:    "SelfTradePrevention",
			wantSubCode: intPtr(14),
			wantErr:     "xynthex api error (status 422): BookRefused (SelfTradePrevention)",
		},
		{
			name:        "BookRefusedZeroSubCode",
			statusCode:  http.StatusUnprocessableEntity,
			body:        `{"outcome":"rejected","reason":"BookRefused","reports":[{"type":"orderRejected","reason":"BookRefused","subCode":0,"text":"PostOnly"}]}`,
			wantReason:  "BookRefused",
			wantText:    "PostOnly",
			wantSubCode: intPtr(0),
			wantErr:     "xynthex api error (status 422): BookRefused (PostOnly)",
		},
		{
			name:        "ErrorWithoutReports",
			statusCode:  http.StatusUnprocessableEntity,
			body:        `{"outcome":"rejected","reason":"InvalidPrice","param":"price","detail":"zero tick"}`,
			wantReason:  "InvalidPrice",
			wantText:    "",
			wantSubCode: nil,
			wantErr:     "xynthex api error (status 422): InvalidPrice (param=price): zero tick",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient(WithBaseURL(srv.URL), WithToken("test-token"))
			px := types.Uint128FromUint64(10000)
			_, err := c.PlaceOrder(context.Background(), NewOrderBody{
				ClOrdID: 1,
				Symbol:  "XYZ-PERP",
				Side:    types.SideBuy.WSString(),
				Qty:     1,
				OrdType: types.OrdTypeLimit.WSString(),
				Price:   &px,
				Tif:     types.TifIOC.WSString(),
			})
			var apiErr *types.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *types.APIError, got %T: %v", err, err)
			}
			if apiErr.StatusCode != tc.statusCode {
				t.Fatalf("StatusCode = %d, want %d", apiErr.StatusCode, tc.statusCode)
			}
			if apiErr.Reason != tc.wantReason {
				t.Fatalf("Reason = %q, want %q", apiErr.Reason, tc.wantReason)
			}
			if apiErr.Text != tc.wantText {
				t.Fatalf("Text = %q, want %q", apiErr.Text, tc.wantText)
			}
			if tc.wantSubCode == nil {
				if apiErr.SubCode != nil {
					t.Fatalf("SubCode = %d, want nil", *apiErr.SubCode)
				}
			} else {
				if apiErr.SubCode == nil || *apiErr.SubCode != *tc.wantSubCode {
					t.Fatalf("SubCode = %v, want %d", apiErr.SubCode, *tc.wantSubCode)
				}
			}
			if apiErr.Error() != tc.wantErr {
				t.Fatalf("Error() = %q, want %q", apiErr.Error(), tc.wantErr)
			}
			if tc.wantText != "" && !strings.Contains(apiErr.Error(), tc.wantText) {
				t.Fatalf("Error() = %q does not contain %q", apiErr.Error(), tc.wantText)
			}
		})
	}
}

func TestHedgeModeRESTPositionModeAndPositionSide(t *testing.T) {
	t.Run("GetAndSetPositionMode", func(t *testing.T) {
		var mode types.PositionMode = types.PositionModeOneWay
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok-hedge" {
				t.Errorf("missing bearer auth: %q", r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/account/position-mode":
				_ = json.NewEncoder(w).Encode(PositionModeBody{Mode: mode})
			case r.Method == http.MethodPut && r.URL.Path == "/api/v1/account/position-mode":
				var body PositionModeBody
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode put body: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				mode = body.Mode
				_ = json.NewEncoder(w).Encode(PositionModeBody{Mode: mode})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewClient(WithBaseURL(srv.URL), WithToken("tok-hedge"))
		got, err := c.GetPositionMode(context.Background())
		if err != nil {
			t.Fatalf("GetPositionMode: %v", err)
		}
		if got.Mode != types.PositionModeOneWay {
			t.Fatalf("GetPositionMode = %q, want oneWay", got.Mode)
		}

		updated, err := c.SetPositionMode(context.Background(), types.PositionModeHedge)
		if err != nil {
			t.Fatalf("SetPositionMode: %v", err)
		}
		if updated.Mode != types.PositionModeHedge {
			t.Fatalf("SetPositionMode = %q, want hedge", updated.Mode)
		}
	})

	t.Run("SetPositionMode409Reasons", func(t *testing.T) {
		for _, want := range []types.PositionModeRejectReason{
			types.PositionModeRejectOpenPosition,
			types.PositionModeRejectLiveOrder,
			types.PositionModeRejectOpenTrigger,
			types.PositionModeRejectUnknownAccount,
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"reason":"` + string(want) + `"}`))
			}))
			c := NewClient(WithBaseURL(srv.URL), WithToken("tok-hedge"))
			_, err := c.SetPositionMode(context.Background(), types.PositionModeHedge)
			srv.Close()

			var apiErr *types.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *types.APIError, got %T: %v", err, err)
			}
			if apiErr.StatusCode != http.StatusConflict {
				t.Fatalf("StatusCode = %d, want 409", apiErr.StatusCode)
			}
			gotReason, ok := apiErr.PositionModeRejectReason()
			if !ok || gotReason != want {
				t.Fatalf("PositionModeRejectReason() = (%q, %v), want (%q, true)", gotReason, ok, want)
			}
		}
	})

	t.Run("PositionSideEncodeAndDecode", func(t *testing.T) {
		var orderPayloads []string
		var triggerPayloads []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
				var raw json.RawMessage
				_ = json.NewDecoder(r.Body).Decode(&raw)
				orderPayloads = append(orderPayloads, string(raw))
				_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"101","clOrdId":"1","positionSide":"long","status":"new","reports":[]}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/triggers":
				var raw json.RawMessage
				_ = json.NewDecoder(r.Body).Decode(&raw)
				triggerPayloads = append(triggerPayloads, string(raw))
				_, _ = w.Write([]byte(`{"outcome":"accepted","triggerId":"202","clOrdId":"2","status":"new","reports":[]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/account":
				_, _ = w.Write([]byte(`{"seq":"10","t":"100","positionMode":"hedge","positionCount":2,"collateral":null,"liquidation":null,"settled":[{"seq":"9","t":"90","instrument":2,"positionSide":"short","lots":"-5","price":"100.00","cash":"500"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/positions":
				_, _ = w.Write([]byte(`{"seq":"10","t":"100","positions":[{"positionId":"2:long","instrument":2,"positionSide":"long","lots":"5","basis":"5000","realised":"0","fees":"0","funding":"0"},{"positionId":"2:short","instrument":2,"positionSide":"short","lots":"-3","basis":"-3000","realised":"0","fees":"0","funding":"0"}],"next":null}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewClient(WithBaseURL(srv.URL), WithToken("tok-hedge"))
		// One-way order must omit positionSide.
		if _, err := c.PlaceOrder(context.Background(), NewOrderBody{
			ClOrdID: 1,
			Symbol:  "XYZ-PERP",
			Side:    types.SideBuy.WSString(),
			Qty:     1,
			OrdType: types.OrdTypeMarket.WSString(),
		}); err != nil {
			t.Fatalf("PlaceOrder one-way: %v", err)
		}
		if strings.Contains(orderPayloads[0], "positionSide") {
			t.Fatalf("one-way order should omit positionSide: %s", orderPayloads[0])
		}

		// Hedge-mode order includes positionSide.
		ans, err := c.PlaceOrder(context.Background(), NewOrderBody{
			ClOrdID:      2,
			Symbol:       "XYZ-PERP",
			Side:         types.SideBuy.WSString(),
			Qty:          1,
			OrdType:      types.OrdTypeMarket.WSString(),
			PositionSide: types.PositionSideLong,
		})
		if err != nil {
			t.Fatalf("PlaceOrder hedge: %v", err)
		}
		if !strings.Contains(orderPayloads[1], `"positionSide":"long"`) || ans.PositionSide != types.PositionSideLong {
			t.Fatalf("expected hedge order positionSide=long, payload=%s ans=%+v", orderPayloads[1], ans)
		}

		if _, err := c.PlaceTrigger(context.Background(), PlaceTriggerBody{
			ClOrdID:      3,
			Instrument:   2,
			Side:         types.SideBuy.WSString(),
			Qty:          3,
			Source:       types.TriggerSourceMark.WSString(),
			Op:           types.TriggerOpAtOrBelow.WSString(),
			Level:        types.Uint128FromUint64(9500),
			OrdType:      types.OrdTypeMarket.WSString(),
			ReduceOnly:   true,
			PositionSide: types.PositionSideShort,
		}); err != nil {
			t.Fatalf("PlaceTrigger hedge: %v", err)
		}
		if !strings.Contains(triggerPayloads[0], `"positionSide":"short"`) {
			t.Fatalf("expected trigger positionSide=short, payload=%s", triggerPayloads[0])
		}

		acct, err := c.Account(context.Background())
		if err != nil {
			t.Fatalf("Account: %v", err)
		}
		if acct.PositionMode != types.PositionModeHedge || len(acct.Settled) != 1 || acct.Settled[0].PositionSide != types.PositionSideShort {
			t.Fatalf("unexpected AccountAnswer: %+v", acct)
		}

		pos, err := c.Positions(context.Background(), nil)
		if err != nil {
			t.Fatalf("Positions: %v", err)
		}
		if len(pos.Positions) != 2 || pos.Positions[0].PositionSide != types.PositionSideLong || pos.Positions[1].PositionSide != types.PositionSideShort {
			t.Fatalf("unexpected PositionsAnswer: %+v", pos)
		}
	})
}

func TestMarksWithGreeks(t *testing.T) {
	var rawQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/marks" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		rawQueries = append(rawQueries, r.URL.RawQuery)
		if r.URL.Query().Get("includeGreeks") == "true" {
			_, _ = w.Write([]byte(`{"marks":[{"instrument":2,"instSeq":"5","value":"100.50","openInterest":"10","status":"Active"},{"instrument":42,"instSeq":"10","value":"15.96","openInterest":"7","status":"Active","greeks":{"forward":"100","iv":"0.80000000001","delta":"0.579259709439","gamma":"0.009776067349","vega":"0.195521346988","theta":"-0.085707987721"}},{"instrument":43,"instSeq":"11","value":"0","openInterest":"0","status":"Active","greeks":{"forward":"100","delta":"0","gamma":"0","vega":"0","theta":"0"}}],"feedSeq":"42","releaseT":"1000000"}`))
			return
		}
		_, _ = w.Write([]byte(`{"marks":[{"instrument":2,"instSeq":"5","value":"100.50","openInterest":"10","status":"Active"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	defer srv.Close()

	c := NewClient(WithBaseURL(srv.URL), WithToken("tok"), WithHTTPClient(srv.Client()))
	ctx := context.Background()

	// Default Marks() must not send includeGreeks.
	m1, err := c.Marks(ctx)
	if err != nil {
		t.Fatalf("Marks: %v", err)
	}
	if len(m1.Marks) != 1 || m1.Marks[0].Greeks != nil {
		t.Fatalf("unexpected Marks response: %+v", m1)
	}

	// MarksWithOptions with IncludeGreeks=false must also omit includeGreeks.
	if _, err := c.MarksWithOptions(ctx, &MarksOptions{IncludeGreeks: false}); err != nil {
		t.Fatalf("MarksWithOptions(false): %v", err)
	}

	// MarksWithGreeks sends ?includeGreeks=true and decodes option Greeks.
	m2, err := c.MarksWithGreeks(ctx)
	if err != nil {
		t.Fatalf("MarksWithGreeks: %v", err)
	}
	if len(m2.Marks) != 3 {
		t.Fatalf("expected 3 marks, got %d", len(m2.Marks))
	}
	if m2.Marks[0].Greeks != nil {
		t.Fatalf("expected nil Greeks for non-option mark, got %+v", m2.Marks[0].Greeks)
	}
	g := m2.Marks[1].Greeks
	if g == nil || g.Forward != "100" || g.IV == nil || *g.IV != "0.80000000001" ||
		g.Delta != "0.579259709439" || g.Gamma != "0.009776067349" ||
		g.Vega != "0.195521346988" || g.Theta != "-0.085707987721" {
		t.Fatalf("unexpected option MarkGreeks: %+v", g)
	}
	gi := m2.Marks[2].Greeks
	if gi == nil || gi.IV != nil || gi.Forward != "100" || gi.Delta != "0" {
		t.Fatalf("unexpected intrinsic MarkGreeks: %+v", gi)
	}

	wantQueries := []string{"", "", "includeGreeks=true"}
	if len(rawQueries) != len(wantQueries) {
		t.Fatalf("got queries %v, want %v", rawQueries, wantQueries)
	}
	for i := range wantQueries {
		if rawQueries[i] != wantQueries[i] {
			t.Fatalf("query[%d] = %q, want %q", i, rawQueries[i], wantQueries[i])
		}
	}
}

func TestStatusArbitrage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/status" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"runId":"run-2","phase":"live","sealed":false,"k":"1","arbitrage":{"started":"42","executed":"37"}}`))
	}))
	defer srv.Close()

	c := NewClient(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Arbitrage == nil {
		t.Fatal("expected non-nil StatusAnswer.Arbitrage")
	}
	if st.Arbitrage.Started != 42 || st.Arbitrage.Executed != 37 {
		t.Fatalf("unexpected ArbitragePackages: %+v", st.Arbitrage)
	}
}

func TestRESTIcebergDisplayQty(t *testing.T) {
	var payloads []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orders":
			var raw json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&raw)
			payloads = append(payloads, string(raw))
			_, _ = w.Write([]byte(`{"outcome":"accepted","orderId":"5001","clOrdId":"13","status":"new","cumQty":"0","leaves":"10","reports":[{"type":"orderAccepted","acctSeq":"7","seq":"120","index":2,"t":"1806048000000000000","session":3,"replayed":false,"orderId":"5001","clOrdId":"13","instrument":42,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"9","reqSession":3,"limit":"3001","displayQty":"2"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orders":
			_, _ = w.Write([]byte(`{"orders":[{"orderId":"5001","clOrdId":"13","session":3,"instrument":42,"side":"buy","displayQty":"2","price":"3001","leaves":"10","cumQty":"0","status":"new"},{"orderId":"5002","clOrdId":"14","session":3,"instrument":42,"side":"sell","price":"3005","leaves":"5","cumQty":"0","status":"new"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(WithBaseURL(srv.URL), WithToken("tok"), WithHTTPClient(srv.Client()))
	ctx := context.Background()
	px := types.Uint128FromUint64(3001)

	// Plain order must omit displayQty.
	if _, err := c.PlaceOrder(ctx, NewOrderBody{
		ClOrdID: 12,
		Symbol:  "XYZ-PERP",
		Side:    types.SideBuy.WSString(),
		Qty:     10,
		OrdType: types.OrdTypeLimit.WSString(),
		Price:   &px,
		Tif:     types.TifGTC.WSString(),
	}); err != nil {
		t.Fatalf("PlaceOrder plain: %v", err)
	}
	if strings.Contains(payloads[0], "displayQty") {
		t.Fatalf("plain order should omit displayQty: %s", payloads[0])
	}

	// Iceberg order emits displayQty as a decimal string.
	if _, err := c.PlaceOrder(ctx, NewOrderBody{
		ClOrdID:    13,
		Symbol:     "XYZ-PERP",
		Side:       types.SideBuy.WSString(),
		Qty:        10,
		OrdType:    types.OrdTypeLimit.WSString(),
		Price:      &px,
		Tif:        types.TifGTC.WSString(),
		DisplayQty: 2,
	}); err != nil {
		t.Fatalf("PlaceOrder iceberg: %v", err)
	}
	if !strings.Contains(payloads[1], `"displayQty":"2"`) {
		t.Fatalf("iceberg order missing displayQty=2: %s", payloads[1])
	}

	orders, err := c.Orders(ctx)
	if err != nil {
		t.Fatalf("Orders: %v", err)
	}
	if len(orders.Orders) != 2 || orders.Orders[0].DisplayQty != 2 || orders.Orders[1].DisplayQty != 0 {
		t.Fatalf("unexpected Orders response: %+v", orders.Orders)
	}
}

func TestRESTBookWithOrders(t *testing.T) {
	var rawQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/book/42" {
			http.NotFound(w, r)
			return
		}
		rawQueries = append(rawQueries, r.URL.RawQuery)
		if r.URL.Query().Get("orders") == "true" {
			_, _ = w.Write([]byte(`{"book":{"type":"bookSnapshot","feedSeq":"42","releaseT":"1000000","instrument":42,"instSeq":"7","part":0,"lastPart":true,"levels":[{"side":"bid","price":"3001","qty":"6","orders":[{"orderId":"5001","qty":"2"},{"orderId":"5002","qty":"4"}]},{"side":"ask","price":"3005","qty":"3","orders":[{"orderId":"5003","qty":"3"}]}]},"feedSeq":"42","releaseT":"1000000"}`))
			return
		}
		_, _ = w.Write([]byte(`{"book":{"type":"bookSnapshot","feedSeq":"42","releaseT":"1000000","instrument":42,"instSeq":"7","part":0,"lastPart":true,"levels":[{"side":"bid","price":"3001","qty":"6"}]},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	defer srv.Close()

	c := NewClient(WithBaseURL(srv.URL), WithToken("tok"), WithHTTPClient(srv.Client()))
	ctx := context.Background()

	b1, err := c.Book(ctx, 42)
	if err != nil {
		t.Fatalf("Book: %v", err)
	}
	if len(b1.Book.Levels) != 1 || len(b1.Book.Levels[0].Orders) != 0 {
		t.Fatalf("unexpected plain Book response: %+v", b1)
	}

	if _, err := c.BookWithOptions(ctx, 42, &BookOptions{Orders: false}); err != nil {
		t.Fatalf("BookWithOptions(false): %v", err)
	}

	b2, err := c.BookWithOrders(ctx, 42)
	if err != nil {
		t.Fatalf("BookWithOrders: %v", err)
	}
	if len(b2.Book.Levels) != 2 {
		t.Fatalf("expected 2 levels, got %d", len(b2.Book.Levels))
	}
	bidOrders := b2.Book.Levels[0].Orders
	if len(bidOrders) != 2 || bidOrders[0].OrderID != 5001 || bidOrders[0].Qty != 2 || bidOrders[1].OrderID != 5002 || bidOrders[1].Qty != 4 {
		t.Fatalf("unexpected bid level orders: %+v", bidOrders)
	}

	wantQueries := []string{"", "", "orders=true"}
	if len(rawQueries) != len(wantQueries) {
		t.Fatalf("got queries %v, want %v", rawQueries, wantQueries)
	}
	for i := range wantQueries {
		if rawQueries[i] != wantQueries[i] {
			t.Fatalf("query[%d] = %q, want %q", i, rawQueries[i], wantQueries[i])
		}
	}
}

func TestAPIErrorRetryAfter(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	cases := []struct {
		name           string
		statusCode     int
		retryAfterHdr  string
		setHeader      bool
		useOrderRoute  bool
		body           string
		wantRetryAfter *int
	}{
		{
			name:           "429ReadRouteWithRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "7",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: intPtr(7),
		},
		{
			name:           "429OrderRouteWithRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "7",
			setHeader:      true,
			useOrderRoute:  true,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: intPtr(7),
		},
		{
			name:           "429ZeroSeconds",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "0",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: intPtr(0),
		},
		{
			name:           "429WithoutRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			setHeader:      false,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "429WithHTTPDateRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "Wed, 21 Oct 2026 07:28:00 GMT",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "429WithFloatRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "1.5",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "429WithNegativeRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "-3",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "429WithGarbageRetryAfter",
			statusCode:     http.StatusTooManyRequests,
			retryAfterHdr:  "not-a-number",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"RateLimited"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "503WithRetryAfterIgnored",
			statusCode:     http.StatusServiceUnavailable,
			retryAfterHdr:  "7",
			setHeader:      true,
			useOrderRoute:  false,
			body:           `{"reason":"IngressFull:hub"}`,
			wantRetryAfter: nil,
		},
		{
			name:           "400WithoutRetryAfter",
			statusCode:     http.StatusBadRequest,
			setHeader:      false,
			useOrderRoute:  true,
			body:           `{"reason":"InvalidPrice"}`,
			wantRetryAfter: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if tc.setHeader {
					w.Header().Set("Retry-After", tc.retryAfterHdr)
				}
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient(WithBaseURL(srv.URL), WithToken("test-token"), WithHTTPClient(srv.Client()))
			ctx := context.Background()

			var err error
			if tc.useOrderRoute {
				px := types.Uint128FromUint64(10000)
				_, err = c.PlaceOrder(ctx, NewOrderBody{
					ClOrdID: 1,
					Symbol:  "XYZ-PERP",
					Side:    types.SideBuy.WSString(),
					Qty:     1,
					OrdType: types.OrdTypeLimit.WSString(),
					Price:   &px,
					Tif:     types.TifGTC.WSString(),
				})
			} else {
				_, err = c.Run(ctx)
			}

			var apiErr *types.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("expected *types.APIError, got %T: %v", err, err)
			}
			if apiErr.StatusCode != tc.statusCode {
				t.Fatalf("StatusCode = %d, want %d", apiErr.StatusCode, tc.statusCode)
			}
			if tc.wantRetryAfter == nil {
				if apiErr.RetryAfter != nil {
					t.Fatalf("RetryAfter = %d, want nil", *apiErr.RetryAfter)
				}
			} else {
				if apiErr.RetryAfter == nil || *apiErr.RetryAfter != *tc.wantRetryAfter {
					t.Fatalf("RetryAfter = %v, want %d", apiErr.RetryAfter, *tc.wantRetryAfter)
				}
				if !strings.Contains(apiErr.Error(), "retry after") {
					t.Fatalf("Error() = %q, expected retry after hint", apiErr.Error())
				}
			}
		})
	}
}
