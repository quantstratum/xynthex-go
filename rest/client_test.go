// SPDX-License-Identifier: MIT

package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
		_, _ = w.Write([]byte(`{"marks":[{"instrument":1,"instSeq":"2","eventT":"100","value":"100.50"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/funding/2", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"instrument":2,"funding":{"instrument":2,"instSeq":"3","eventT":"200","rate":"0.0001","premium":"0.00005","interest":"0.00005","mark":"100.50"},"predicted":{"rate":"0.00012"},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/book/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"book":{"instrument":1,"instSeq":"7","part":0,"lastPart":true,"levels":[{"side":"buy","price":"10000","qty":"50"}]},"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/trades/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "25" {
			t.Errorf("expected limit=25, got %q", r.URL.Query().Get("limit"))
		}
		_, _ = w.Write([]byte(`{"instrument":1,"trades":[{"instrument":1,"instSeq":"8","eventT":"300","tradeId":"99","price":"10001","qty":"10","takerSide":"buy"}],"feedSeq":"42","releaseT":"1000000"}`))
	}))
	mux.HandleFunc("/api/v1/candles/1", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tf") != "1m" {
			t.Errorf("expected tf=1m, got %q", r.URL.Query().Get("tf"))
		}
		_, _ = w.Write([]byte(`{"instrument":1,"tf":"1m","bars":[{"t":"60","o":"10000","h":"10050","l":"9990","c":"10025","v":"500"}],"older":false,"instSeq":"8","tradeId":"99","sinceT":"0","totalVolume":"500","totalPq":"5012500","gaps":[]}`))
	}))
	mux.HandleFunc("/api/v1/index", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tf":"1m","bars":[{"t":"60","o":"100.00","h":"100.50","l":"99.90","c":"100.25"}],"older":false,"gaps":[]}`))
	}))
	mux.HandleFunc("/api/v1/triggers", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"triggers":[{"triggerId":"10","clOrdId":"101","instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"ioc","reduceOnly":true,"oco":"0"}]}`))
	}))
	mux.HandleFunc("/api/v1/equity", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"equity":[{"t":"100","equity":"10000000000","cash":"9500000000"}]}`))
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
