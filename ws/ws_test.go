// SPDX-License-Identifier: MIT

package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/quantstratum/xynthex-go/types"
)

func TestDecodeServerMessages(t *testing.T) {
	frames := []struct {
		raw      string
		wantType string
	}{
		{`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`, "welcome"},
		{`{"type":"runStatus","k":"1.0","lagNs":"50","lateCount":"0","sealed":false}`, "runStatus"},
		{`{"type":"subscribed","id":1}`, "subscribed"},
		{`{"type":"bookSnapshot","feedSeq":"10","releaseT":"100","instrument":1,"instSeq":"2","part":0,"lastPart":true,"levels":[{"side":"bid","price":"10000","qty":"25"}]}`, "bookSnapshot"},
		{`{"type":"trade","feedSeq":"11","releaseT":"101","instrument":1,"instSeq":"3","eventT":"100","tradeId":"7","price":"10005","qty":"3","takerSide":"bid"}`, "trade"},
		{`{"type":"sessionInfo","session":42,"account":7,"cod":"on","cashDecimals":6,"xyzQuantum":"0.001"}`, "sessionInfo"},
		{`{"type":"orderAccepted","acctSeq":"1","seq":"2","index":0,"t":"500","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"1","reqSession":42,"limit":"10000"}`, "orderAccepted"},
		{`{"type":"fill","acctSeq":"2","seq":"3","index":0,"t":"501","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"10","cumCash":"1000000","leaves":"0","status":"filled","tradeId":"7","liquidity":"taker","price":"10000","qty":"10","fee":"500"}`, "fill"},
		{`{"type":"triggerAccepted","acctSeq":"3","seq":"4","index":0,"t":"502","session":42,"replayed":false,"reqRef":"2","reqSession":42,"triggerId":"5","clOrdId":"2001","instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}`, "triggerAccepted"},
		{`{"type":"orderDone","acctSeq":"4","seq":"5","index":0,"t":"503","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"0","status":"cancelled","terminal":"cancelled","cancelReason":"reduceOnly"}`, "orderDone"},
		{`{"type":"massCancelReport","acctSeq":"5","seq":"6","index":0,"t":"504","session":42,"replayed":false,"reqRef":"10","reqSession":42,"instrument":1,"side":"buy","triggers":true,"orders":3,"triggersCancelled":1}`, "massCancelReport"},
		{`{"type":"massCancelRejected","acctSeq":"6","seq":"7","index":0,"t":"505","session":42,"replayed":false,"reqRef":"11","reqSession":42,"instrument":null,"side":null,"triggers":false,"reason":"NotActive"}`, "massCancelRejected"},
		{`{"type":"futureExtension","foo":"bar"}`, "futureExtension"},
	}

	for _, tc := range frames {
		msg, err := DecodeServerMessage([]byte(tc.raw))
		if err != nil {
			t.Fatalf("DecodeServerMessage(%s): %v", tc.raw, err)
		}
		if msg.MessageType() != tc.wantType {
			t.Fatalf("got type %q, want %q", msg.MessageType(), tc.wantType)
		}
	}
}

func TestWSLoopbackHandshakeAndOrders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}()

		ctx := r.Context()
		// 1. Expect hello
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var hello HelloReq
		if err := json.Unmarshal(data, &hello); err != nil || hello.Type != "hello" || hello.Token != "tok123" {
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","reason":"NotAuthorized"}`))
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`))

		// 2. Expect subscribe
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var sub SubscribeReq
		if err := json.Unmarshal(data, &sub); err != nil || sub.Type != "subscribe" || sub.Scope != "all" {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"subscribed","id":1}`))

		// 3. Expect openSession
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var open OpenSessionReq
		if err := json.Unmarshal(data, &open); err != nil || open.Type != "openSession" || open.Cod != "on" {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"sessionInfo","session":9,"account":7,"cod":"on","cashDecimals":6,"xyzQuantum":"0.001"}`))

		// 4. Expect newOrder
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var ord NewOrderReq
		if err := json.Unmarshal(data, &ord); err != nil || ord.Type != "newOrder" || ord.ClOrdID != 1001 || !ord.PostOnly || !ord.ReduceOnly {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"10","session":9,"replayed":false,"orderId":"55","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"1","reqSession":9,"limit":"10000"}`))

		// 5. Expect massCancel
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var mc MassCancelReq
		if err := json.Unmarshal(data, &mc); err != nil || mc.Type != "massCancel" || mc.ReqID != 2 || mc.Instrument == nil || *mc.Instrument != 1 || mc.Side != "buy" || !mc.Triggers {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"massCancelReport","acctSeq":"2","seq":"2","index":0,"t":"11","session":9,"replayed":false,"reqRef":"2","reqSession":9,"instrument":1,"side":"buy","triggers":true,"orders":2,"triggersCancelled":1}`))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx := context.Background()
	client, welcome, err := Dial(ctx, DialOptions{
		URL:        wsURL,
		Token:      "tok123",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer func() {
		_ = client.Close()
	}()
	if welcome.CashDecimals != 6 || welcome.XYZQuantum != "0.001" {
		t.Fatalf("unexpected welcome: %+v", welcome)
	}

	if err := client.Subscribe(ctx, 1, "all", nil); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	msg, err := client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage subscribed: %v", err)
	}
	if _, ok := msg.(*SubscribedMsg); !ok {
		t.Fatalf("expected *SubscribedMsg, got %T", msg)
	}

	if err := client.OpenSession(ctx, 2, types.CodOn); err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	msg, err = client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage sessionInfo: %v", err)
	}
	si, ok := msg.(*SessionInfoMsg)
	if !ok || si.Session != 9 {
		t.Fatalf("expected *SessionInfoMsg(9), got %#v", msg)
	}

	err = client.NewOrder(ctx, NewOrderReq{
		ReqID:      1,
		ClOrdID:    1001,
		Instrument: 1,
		Side:       types.SideBuy.WSString(),
		Qty:        10,
		OrdType:    types.OrdTypeLimit.WSString(),
		Price:      types.Uint128FromUint64(10000),
		Tif:        types.TifGTC.WSString(),
		PostOnly:   true,
		ReduceOnly: true,
	})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	msg, err = client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage orderAccepted: %v", err)
	}
	acc, ok := msg.(*OrderAcceptedMsg)
	if !ok || acc.OrderID != 55 || acc.ReqRef != 1 || acc.Limit.Lo != 10000 {
		t.Fatalf("expected *OrderAcceptedMsg(55, reqRef=1), got %#v", msg)
	}

	inst := uint32(1)
	if err := client.MassCancel(ctx, MassCancelReq{
		ReqID:      2,
		Instrument: &inst,
		Side:       types.SideBuy.WSString(),
		Triggers:   true,
	}); err != nil {
		t.Fatalf("MassCancel: %v", err)
	}
	msg, err = client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage massCancelReport: %v", err)
	}
	mcr, ok := msg.(*MassCancelReportMsg)
	if !ok || mcr.Orders != 2 || mcr.TriggersCancelled != 1 || mcr.Instrument == nil || *mcr.Instrument != 1 || mcr.Side == nil || *mcr.Side != "buy" {
		t.Fatalf("expected *MassCancelReportMsg, got %#v", msg)
	}
}

func TestWSNewOrderOmitsDefaultFlags(t *testing.T) {
	raw, err := json.Marshal(NewOrderReq{
		Type:       "newOrder",
		ReqID:      1,
		ClOrdID:    10,
		Instrument: 1,
		Side:       "buy",
		Qty:        5,
		OrdType:    "limit",
		Price:      types.Uint128FromUint64(100),
		Tif:        "gtc",
	})
	if err != nil {
		t.Fatalf("marshal NewOrderReq: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "postOnly") || strings.Contains(s, "reduceOnly") {
		t.Fatalf("expected postOnly/reduceOnly omitted when false, got %s", s)
	}
}

func TestWSCollateralPositionsDecode(t *testing.T) {
	colRaw := `{"type":"collateral","seq":"10","t":"100","cash":"5000000","xyz":"0","equity":"5000250","collateral":"5000250","im":"10000","mm":"5000","positions":[{"positionId":"3","instrument":3,"lots":"-5","basis":"50000","realised":"1000","fees":"-50","funding":"0","entryPrice":"100.00","mark":"99.50","upnl":"250"}]}`
	msg, err := DecodeServerMessage([]byte(colRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(collateral): %v", err)
	}
	col, ok := msg.(*CollateralMsg)
	if !ok {
		t.Fatalf("expected *CollateralMsg, got %T", msg)
	}
	if len(col.Positions) != 1 || col.Positions[0].PositionID != "3" || col.Positions[0].Lots != -5 ||
		col.Positions[0].Mark == nil || *col.Positions[0].Mark != "99.50" || col.Positions[0].IM != nil {
		t.Fatalf("unexpected CollateralMsg.Positions: %+v", col.Positions)
	}

	snapRaw := `{"type":"accountSnapshot","id":1,"seq":"11","t":"101","orders":[],"positions":[{"instrument":1,"lots":"10"}],"collateral":{"seq":"11","t":"101","cash":"5000000","xyz":"0","equity":"5000000","collateral":"5000000","im":"0","mm":"0","positions":[{"positionId":"1","instrument":1,"lots":"10","basis":"100000","realised":"0","fees":"0","funding":"0"}]},"liquidation":null}`
	snapMsg, err := DecodeServerMessage([]byte(snapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(accountSnapshot): %v", err)
	}
	snap, ok := snapMsg.(*AccountSnapshotMsg)
	if !ok {
		t.Fatalf("expected *AccountSnapshotMsg, got %T", snapMsg)
	}
	if snap.Collateral == nil || len(snap.Collateral.Positions) != 1 || snap.Collateral.Positions[0].PositionID != "1" {
		t.Fatalf("unexpected AccountSnapshotMsg.Collateral: %+v", snap.Collateral)
	}

	closedColRaw := `{"type":"collateral","seq":"12","t":"102","cash":"5050000","xyz":"0","equity":"5050000","collateral":"5050000","im":"0","mm":"0","closed":{"realised":"75000","fees":"-1500","funding":"3200"}}`
	closedColMsg, err := DecodeServerMessage([]byte(closedColRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(collateral closed): %v", err)
	}
	closedCol, ok := closedColMsg.(*CollateralMsg)
	if !ok || closedCol.Closed == nil ||
		closedCol.Closed.Realised.String() != "75000" ||
		closedCol.Closed.Fees.String() != "-1500" ||
		closedCol.Closed.Funding.String() != "3200" {
		t.Fatalf("unexpected CollateralMsg.Closed: %#v", closedColMsg)
	}

	closedSnapRaw := `{"type":"accountSnapshot","id":2,"seq":"13","t":"103","orders":[],"positions":[],"collateral":{"seq":"13","t":"103","cash":"5050000","xyz":"0","equity":"5050000","collateral":"5050000","im":"0","mm":"0","closed":{"realised":"-4200","fees":"-300","funding":"100"}},"liquidation":null}`
	closedSnapMsg, err := DecodeServerMessage([]byte(closedSnapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(accountSnapshot closed): %v", err)
	}
	closedSnap, ok := closedSnapMsg.(*AccountSnapshotMsg)
	if !ok || closedSnap.Collateral == nil || closedSnap.Collateral.Closed == nil ||
		closedSnap.Collateral.Closed.Realised.String() != "-4200" ||
		closedSnap.Collateral.Closed.Fees.String() != "-300" ||
		closedSnap.Collateral.Closed.Funding.String() != "100" {
		t.Fatalf("unexpected AccountSnapshotMsg.Collateral.Closed: %#v", closedSnapMsg)
	}
}

func TestWSOpenSessionTakeoverAndSessionClosed(t *testing.T) {
	noTakeover, err := json.Marshal(OpenSessionReq{
		Type: "openSession",
		ID:   1,
		Cod:  types.CodOn.WSString(),
	})
	if err != nil {
		t.Fatalf("marshal OpenSessionReq(takeover=false): %v", err)
	}
	if strings.Contains(string(noTakeover), "takeover") {
		t.Fatalf("expected takeover omitted when false, got %s", noTakeover)
	}

	withTakeover, err := json.Marshal(OpenSessionReq{
		Type:     "openSession",
		ID:       2,
		Cod:      types.CodOn.WSString(),
		Takeover: true,
	})
	if err != nil {
		t.Fatalf("marshal OpenSessionReq(takeover=true): %v", err)
	}
	if !strings.Contains(string(withTakeover), `"takeover":true`) {
		t.Fatalf("expected takeover:true when true, got %s", withTakeover)
	}

	closedRaw := `{"type":"sessionClosed","acctSeq":"9","seq":"10","index":0,"t":"600","session":42,"replayed":false,"closeReason":"takenOver","cancelled":2}`
	msg, err := DecodeServerMessage([]byte(closedRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(sessionClosed): %v", err)
	}
	sc, ok := msg.(*SessionClosedMsg)
	if !ok {
		t.Fatalf("expected *SessionClosedMsg, got %T", msg)
	}
	if sc.CloseReason != types.WSCloseReasonTakenOver || sc.Cancelled != 2 || sc.Session != 42 {
		t.Fatalf("unexpected SessionClosedMsg: %+v", sc)
	}

	// Verify Client.OpenSessionWithTakeover sends takeover=true on the wire.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}()
		ctx := r.Context()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`))

		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req OpenSessionReq
		if err := json.Unmarshal(data, &req); err != nil || req.Type != "openSession" || !req.Takeover || req.Cod != "off" {
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","reason":"Unsupported"}`))
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"sessionInfo","session":10,"account":7,"cod":"off","cashDecimals":6,"xyzQuantum":"0.001"}`))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx := context.Background()
	client, _, err := Dial(ctx, DialOptions{
		URL:        wsURL,
		Token:      "tok123",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer func() {
		_ = client.Close()
	}()

	if err := client.OpenSessionWithTakeover(ctx, 3, types.CodOff, true); err != nil {
		t.Fatalf("OpenSessionWithTakeover: %v", err)
	}
	reply, err := client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage sessionInfo: %v", err)
	}
	si, ok := reply.(*SessionInfoMsg)
	if !ok || si.Session != 10 {
		t.Fatalf("expected *SessionInfoMsg(10), got %#v", reply)
	}
}

func decodeServerMessageStrict(t *testing.T, raw string) ServerMessage {
	t.Helper()
	msg, err := DecodeServerMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeServerMessage failed: %v\npayload: %s", err, raw)
	}
	if _, isUnknown := msg.(*UnknownMsg); isUnknown {
		t.Fatalf("unexpected UnknownMsg for payload: %s", raw)
	}
	// Allocate a fresh zero value of the concrete type and decode strictly.
	var strictTarget ServerMessage
	switch msg.(type) {
	case *WelcomeMsg:
		strictTarget = &WelcomeMsg{}
	case *ErrorMsg:
		strictTarget = &ErrorMsg{}
	case *SubscribedMsg:
		strictTarget = &SubscribedMsg{}
	case *DefinitionsEndMsg:
		strictTarget = &DefinitionsEndMsg{}
	case *InstrumentDefinitionMsg:
		strictTarget = &InstrumentDefinitionMsg{}
	case *InstrumentStatusMsg:
		strictTarget = &InstrumentStatusMsg{}
	case *BookSnapshotMsg:
		strictTarget = &BookSnapshotMsg{}
	case *BookDeltaMsg:
		strictTarget = &BookDeltaMsg{}
	case *TradeMsg:
		strictTarget = &TradeMsg{}
	case *MarkMsg:
		strictTarget = &MarkMsg{}
	case *FundingRateMsg:
		strictTarget = &FundingRateMsg{}
	case *IndexValueMsg:
		strictTarget = &IndexValueMsg{}
	case *OptionForwardMsg:
		strictTarget = &OptionForwardMsg{}
	case *FixingMsg:
		strictTarget = &FixingMsg{}
	case *SettlementMsg:
		strictTarget = &SettlementMsg{}
	case *RefSnapshotMsg:
		strictTarget = &RefSnapshotMsg{}
	case *ReleaseEndMsg:
		strictTarget = &ReleaseEndMsg{}
	case *HeartbeatMsg:
		strictTarget = &HeartbeatMsg{}
	case *RunStatusMsg:
		strictTarget = &RunStatusMsg{}
	case *RunEndedMsg:
		strictTarget = &RunEndedMsg{}
	case *SessionInfoMsg:
		strictTarget = &SessionInfoMsg{}
	case *OrderAcceptedMsg:
		strictTarget = &OrderAcceptedMsg{}
	case *OrderRejectedMsg:
		strictTarget = &OrderRejectedMsg{}
	case *FillMsg:
		strictTarget = &FillMsg{}
	case *OrderDoneMsg:
		strictTarget = &OrderDoneMsg{}
	case *OrderReplacedMsg:
		strictTarget = &OrderReplacedMsg{}
	case *ReplaceRejectedMsg:
		strictTarget = &ReplaceRejectedMsg{}
	case *CancelRejectedMsg:
		strictTarget = &CancelRejectedMsg{}
	case *MassCancelReportMsg:
		strictTarget = &MassCancelReportMsg{}
	case *MassCancelRejectedMsg:
		strictTarget = &MassCancelRejectedMsg{}
	case *EdgeRejectMsg:
		strictTarget = &EdgeRejectMsg{}
	case *ReplayGapMsg:
		strictTarget = &ReplayGapMsg{}
	case *ReplayCompleteMsg:
		strictTarget = &ReplayCompleteMsg{}
	case *SessionClosedMsg:
		strictTarget = &SessionClosedMsg{}
	case *TriggerAcceptedMsg:
		strictTarget = &TriggerAcceptedMsg{}
	case *TriggerRejectedMsg:
		strictTarget = &TriggerRejectedMsg{}
	case *TriggerFiredMsg:
		strictTarget = &TriggerFiredMsg{}
	case *TriggerCancelledMsg:
		strictTarget = &TriggerCancelledMsg{}
	case *TriggerDeferredMsg:
		strictTarget = &TriggerDeferredMsg{}
	case *AdlCloseMsg:
		strictTarget = &AdlCloseMsg{}
	case *LiquidationStatusMsg:
		strictTarget = &LiquidationStatusMsg{}
	case *AccountSnapshotMsg:
		strictTarget = &AccountSnapshotMsg{}
	case *OpenOrderMsg:
		strictTarget = &OpenOrderMsg{}
	case *OpenTriggerMsg:
		strictTarget = &OpenTriggerMsg{}
	case *PositionMsg:
		strictTarget = &PositionMsg{}
	case *SettledMsg:
		strictTarget = &SettledMsg{}
	case *CollateralMsg:
		strictTarget = &CollateralMsg{}
	default:
		t.Fatalf("unhandled ServerMessage type %T", msg)
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(strictTarget); err != nil {
		t.Fatalf("strict decode %T failed: %v\npayload: %s", strictTarget, err, raw)
	}
	return strictTarget
}

func TestWSAllServerMessagesStrictContract(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		chk  func(t *testing.T, msg ServerMessage)
	}{
		{
			name: "welcome",
			raw:  `{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-2026","cashDecimals":6,"xyzQuantum":"0.001","startT":"1000","endT":"9000","economics":{"fees":{"linear":{"makerBps":"-1","takerBps":"4","basis":"notional"},"option":{"makerBps":"2","takerBps":"5","basis":"underlyingCapped","cap":"0.125"}},"margin":{"rule":"xynthex-m2/1","imRate":"0.10","mmRate":"0.05","optIm":"0.15","optFloor":"0.05"}}}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*WelcomeMsg)
				if m.Account == nil || *m.Account != 7 || m.RunID != "run-2026" || m.StartT == nil || *m.StartT != 1000 || m.EndT == nil || *m.EndT != 9000 || m.Economics == nil || m.Economics.Margin.Rule != "xynthex-m2/1" {
					t.Fatalf("unexpected WelcomeMsg: %+v", m)
				}
			},
		},
		{
			name: "error",
			raw:  `{"type":"error","reason":"UnknownInstrument","id":1,"instrument":99,"reqId":"700","clOrdId":"1000"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*ErrorMsg)
				if m.Reason != "UnknownInstrument" || m.ID == nil || *m.ID != 1 || m.Instrument == nil || *m.Instrument != 99 ||
					m.ReqID == nil || *m.ReqID != 700 || m.ClOrdID == nil || *m.ClOrdID != 1000 {
					t.Fatalf("unexpected ErrorMsg: %+v", m)
				}
			},
		},
		{
			name: "subscribed",
			raw:  `{"type":"subscribed","id":1}`,
		},
		{
			name: "definitionsEnd",
			raw:  `{"type":"definitionsEnd","id":1,"defSeq":"5"}`,
		},
		{
			name: "instrumentDefinition",
			raw:  `{"type":"instrumentDefinition","feedSeq":"1","releaseT":"10","defSeq":"5","eventT":"10","instrument":1,"symbol":"XYZ-USDC","kind":"Spot","underlying":"XYZ","quote":"USDC","settlement":"USDC","contractSize":"1","tick":"0.01","lot":"0.001","minQty":"1","maxQty":"1000000","feeSchedule":0,"expiry":"0","listingTime":"0","settlementWindow":"300","strike":"0","putCall":"None","status":"Active"}`,
		},
		{
			name: "instrumentStatus",
			raw:  `{"type":"instrumentStatus","feedSeq":"2","releaseT":"11","defSeq":"6","eventT":"11","instrument":1,"status":"Halted"}`,
		},
		{
			name: "bookSnapshot",
			raw:  `{"type":"bookSnapshot","feedSeq":"3","releaseT":"12","instrument":1,"instSeq":"1","part":0,"lastPart":true,"levels":[{"side":"bid","price":"10000","qty":"20"}]}`,
		},
		{
			name: "bookDelta",
			raw:  `{"type":"bookDelta","feedSeq":"4","releaseT":"13","instrument":1,"instSeq":"2","levels":[{"side":"ask","price":"10005","qty":"15"}]}`,
		},
		{
			name: "trade",
			raw:  `{"type":"trade","feedSeq":"5","releaseT":"14","instrument":1,"instSeq":"3","eventT":"14","tradeId":"77","price":"10000","qty":"5","takerSide":"bid"}`,
		},
		{
			name: "mark",
			raw:  `{"type":"mark","feedSeq":"6","releaseT":"15","instrument":2,"instSeq":"4","eventT":"15","value":"100.25","openInterest":"420","predictedFunding":{"rate":"0.0001","premium":"0.00005","interest":"0.00005","nextFundingT":"3600000000000"}}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*MarkMsg)
				if m.PredictedFunding == nil || m.PredictedFunding.Rate != "0.0001" || m.PredictedFunding.NextFundingT != 3600000000000 {
					t.Fatalf("unexpected MarkMsg: %+v", m)
				}
			},
		},
		{
			name: "fundingRate",
			raw:  `{"type":"fundingRate","feedSeq":"7","releaseT":"16","instrument":2,"instSeq":"5","eventT":"16","rate":"0.0001","premium":"0.00005","interest":"0.00005","mark":"100.25"}`,
		},
		{
			name: "indexValue",
			raw:  `{"type":"indexValue","feedSeq":"8","releaseT":"17","refSeq":"1","eventT":"17","value":"100.20","stale":false}`,
		},
		{
			name: "optionForward",
			raw:  `{"type":"optionForward","feedSeq":"9","releaseT":"18","refSeq":"2","eventT":"18","expiry":"9999","value":"101.00"}`,
		},
		{
			name: "fixing",
			raw:  `{"type":"fixing","feedSeq":"10","releaseT":"19","refSeq":"3","eventT":"19","expiry":"9999","k":"1","value":"100.50"}`,
		},
		{
			name: "settlement",
			raw:  `{"type":"settlement","feedSeq":"11","releaseT":"20","refSeq":"4","eventT":"20","expiry":"9999","price":"100.50"}`,
		},
		{
			name: "refSnapshot",
			raw:  `{"type":"refSnapshot","feedSeq":"12","releaseT":"21","refSeq":"5","index":{"eventT":"20","value":"100.20","stale":false},"forwards":[{"expiry":"9999","eventT":"20","value":"101.00"}],"fixings":[{"expiry":"9999","k":"1","value":"100.50"}]}`,
		},
		{
			name: "releaseEnd",
			raw:  `{"type":"releaseEnd","feedSeq":"12","releaseT":"21"}`,
		},
		{
			name: "heartbeat",
			raw:  `{"type":"heartbeat","feedSeq":"12","releaseT":"22"}`,
		},
		{
			name: "runStatus",
			raw:  `{"type":"runStatus","k":"1.0","lagNs":"50","lateCount":"0","sealed":false,"phase":"live","t":"5000","startT":"1000","endT":"9000","startWall":"1735171200000000000","endWall":"1735257600000000000","previous":{"runId":"run-prev","verification":"verified","outputHash":"deadbeef"},"verifyMismatch":0,"verifyUnverifiable":2}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*RunStatusMsg)
				if m.Phase != "live" || m.T == nil || *m.T != 5000 || m.StartT == nil || *m.StartT != 1000 || m.EndT == nil || *m.EndT != 9000 ||
					m.StartWall == nil || *m.StartWall != 1735171200000000000 || m.EndWall == nil || *m.EndWall != 1735257600000000000 ||
					m.Previous == nil || m.Previous.RunID != "run-prev" ||
					m.VerifyMismatch == nil || *m.VerifyMismatch != 0 ||
					m.VerifyUnverifiable == nil || *m.VerifyUnverifiable != 2 {
					t.Fatalf("unexpected RunStatusMsg: %+v", m)
				}
			},
		},
		{
			name: "runEnded",
			raw:  `{"type":"runEnded","feedSeq":"99"}`,
		},
		{
			name: "sessionInfo",
			raw:  `{"type":"sessionInfo","session":42,"account":7,"cod":"on","cashDecimals":6,"xyzQuantum":"0.001"}`,
		},
		{
			name: "orderAccepted",
			raw:  `{"type":"orderAccepted","acctSeq":"1","seq":"2","index":0,"t":"500","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"701","reqSession":42,"limit":"10000"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*OrderAcceptedMsg)
				if m.ReqRef != 701 || m.ReqSession != 42 {
					t.Fatalf("unexpected OrderAcceptedMsg reqRef: %+v", m)
				}
			},
		},
		{
			name: "orderRejected",
			raw:  `{"type":"orderRejected","acctSeq":"2","seq":"3","index":0,"t":"501","session":42,"replayed":false,"orderId":"0","clOrdId":"1002","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"0","status":"rejected","reqRef":"702","reqSession":42,"reason":"InsufficientCollateral","subCode":3,"text":"margin short"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*OrderRejectedMsg)
				if m.ReqRef != 702 || m.SubCode != 3 || m.Text != "margin short" {
					t.Fatalf("unexpected OrderRejectedMsg: %+v", m)
				}
			},
		},
		{
			name: "fill",
			raw:  `{"type":"fill","acctSeq":"3","seq":"4","index":0,"t":"502","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"10","cumCash":"1000000","leaves":"0","status":"filled","tradeId":"7","liquidity":"taker","price":"10000","qty":"10","fee":"500"}`,
		},
		{
			name: "orderDone",
			raw:  `{"type":"orderDone","acctSeq":"4","seq":"5","index":0,"t":"503","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"10","cumCash":"1000000","leaves":"0","status":"filled","terminal":"filled","cancelReason":null}`,
		},
		{
			name: "orderReplaced",
			raw:  `{"type":"orderReplaced","acctSeq":"5","seq":"6","index":0,"t":"504","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"15","status":"replaced","reqRef":"703","reqSession":42,"price":"10050","qty":"15"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*OrderReplacedMsg)
				if m.ReqRef != 703 {
					t.Fatalf("unexpected OrderReplacedMsg reqRef: %+v", m)
				}
			},
		},
		{
			name: "replaceRejected",
			raw:  `{"type":"replaceRejected","acctSeq":"6","seq":"7","index":0,"t":"505","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"15","status":"new","reqRef":"704","reqSession":42,"reason":"PriceBand","subCode":1}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*ReplaceRejectedMsg)
				if m.ReqRef != 704 || m.SubCode != 1 {
					t.Fatalf("unexpected ReplaceRejectedMsg: %+v", m)
				}
			},
		},
		{
			name: "cancelRejected",
			raw:  `{"type":"cancelRejected","acctSeq":"7","seq":"8","index":0,"t":"506","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"0","status":"filled","reqRef":"705","reqSession":42,"reason":"UnknownOrder"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*CancelRejectedMsg)
				if m.ReqRef != 705 {
					t.Fatalf("unexpected CancelRejectedMsg: %+v", m)
				}
			},
		},
		{
			name: "massCancelReport",
			raw:  `{"type":"massCancelReport","acctSeq":"8","seq":"9","index":0,"t":"507","session":42,"replayed":false,"reqRef":"706","reqSession":42,"instrument":1,"side":"buy","triggers":true,"orders":2,"triggersCancelled":1}`,
		},
		{
			name: "massCancelRejected",
			raw:  `{"type":"massCancelRejected","acctSeq":"9","seq":"10","index":0,"t":"508","session":42,"replayed":false,"reqRef":"707","reqSession":42,"instrument":null,"side":null,"triggers":false,"reason":"NotActive"}`,
		},
		{
			name: "edgeReject",
			raw:  `{"type":"edgeReject","refTemplate":"newOrder","reqRef":"708","clOrdId":"1009","orderId":"0","reason":"InvalidPrice","text":"price must be positive"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*EdgeRejectMsg)
				if m.RefTemplate != "newOrder" || m.ReqRef != 708 || m.ClOrdID != 1009 || m.Text != "price must be positive" {
					t.Fatalf("unexpected EdgeRejectMsg: %+v", m)
				}
			},
		},
		{
			name: "replayGap",
			raw:  `{"type":"replayGap","oldest":"50"}`,
		},
		{
			name: "replayComplete",
			raw:  `{"type":"replayComplete","through":"60","latest":"65"}`,
		},
		{
			name: "sessionClosed",
			raw:  `{"type":"sessionClosed","acctSeq":"10","seq":"11","index":0,"t":"509","session":42,"replayed":false,"closeReason":"logout","cancelled":1}`,
		},
		{
			name: "triggerAccepted",
			raw:  `{"type":"triggerAccepted","acctSeq":"11","seq":"12","index":0,"t":"510","replayed":false,"reqRef":"709","reqSession":42,"triggerId":"5","clOrdId":"2001","session":42,"instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"limit","price":"9850","tif":"gtc","reduceOnly":true,"oco":"0"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*TriggerAcceptedMsg)
				if m.ReqRef != 709 || m.Session != 42 {
					t.Fatalf("unexpected TriggerAcceptedMsg: %+v", m)
				}
			},
		},
		{
			name: "triggerRejected",
			raw:  `{"type":"triggerRejected","acctSeq":"12","seq":"13","index":0,"t":"511","session":42,"replayed":false,"reqRef":"710","reqSession":42,"clOrdId":"2002","reason":"invalid"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*TriggerRejectedMsg)
				if m.ReqRef != 710 {
					t.Fatalf("unexpected TriggerRejectedMsg: %+v", m)
				}
			},
		},
		{
			name: "triggerFired",
			raw:  `{"type":"triggerFired","acctSeq":"13","seq":"14","index":0,"t":"512","session":42,"replayed":false,"triggerId":"5","clOrdId":"2001","qty":"5"}`,
		},
		{
			name: "triggerCancelled",
			raw:  `{"type":"triggerCancelled","acctSeq":"14","seq":"15","index":0,"t":"513","session":42,"replayed":false,"reqRef":"711","reqSession":42,"triggerId":"5","reason":"requested"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*TriggerCancelledMsg)
				if m.ReqRef != 711 {
					t.Fatalf("unexpected TriggerCancelledMsg: %+v", m)
				}
			},
		},
		{
			name: "triggerDeferred",
			raw:  `{"type":"triggerDeferred","acctSeq":"15","seq":"16","index":0,"t":"514","session":42,"replayed":false,"triggerId":"5"}`,
		},
		{
			name: "adlClose",
			raw:  `{"type":"adlClose","acctSeq":"16","seq":"17","index":0,"t":"515","session":0,"replayed":false,"instrument":2,"side":"sell","lots":"5","position":"-5","cash":"12500","atMark":true}`,
		},
		{
			name: "liquidationStatus",
			raw:  `{"type":"liquidationStatus","acctSeq":"17","seq":"18","index":0,"t":"516","session":0,"replayed":false,"state":"ended","outcome":"recovered"}`,
		},
		{
			name: "accountSnapshot",
			raw:  `{"type":"accountSnapshot","id":3,"seq":"18","t":"516","orders":[{"orderId":"99","clOrdId":"1001","session":42,"instrument":1,"side":"buy","price":"10000","leaves":"10","cumQty":"0","status":"new"}],"triggers":[{"triggerId":"5","clOrdId":"2001","session":42,"instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}],"positions":[{"instrument":2,"lots":"-5"}],"collateral":{"seq":"18","t":"516","cash":"5000000","xyz":"1000","equity":"5100000","collateral":"5050000","im":"200000","mm":"100000","margins":[{"instrument":2,"im":"200000","mm":"100000"}],"positions":[{"positionId":"2","instrument":2,"lots":"-5","basis":"-50000","realised":"0","fees":"-50","funding":"25"}],"closed":{"realised":"100","fees":"-10","funding":"5"}},"liquidation":{"state":"ended","outcome":"recovered","seq":"17","t":"515"},"equityHistory":[{"t":"500","equity":"5000000"}],"settled":[{"seq":"1","t":"10","instrument":4,"lots":"10","price":"101.00","cash":"50000"}]}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*AccountSnapshotMsg)
				if m.ID != 3 || m.Seq != 18 || m.T != 516 || len(m.Orders) != 1 || len(m.Triggers) != 1 ||
					len(m.Positions) != 1 || m.Positions[0].Lots != -5 || len(m.EquityHistory) != 1 ||
					m.Collateral == nil || m.Collateral.Equity.String() != "5100000" || len(m.Collateral.Margins) != 1 ||
					m.Liquidation == nil || len(m.Settled) != 1 {
					t.Fatalf("unexpected AccountSnapshotMsg: %+v", m)
				}
			},
		},
		{
			name: "openOrder",
			raw:  `{"type":"openOrder","seq":"19","t":"517","orderId":"99","clOrdId":"1001","session":42,"instrument":1,"side":"buy","price":"10000","leaves":"5","cumQty":"5","status":"partiallyFilled"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*OpenOrderMsg)
				if m.Seq != 19 || m.T != 517 || m.Session != 42 || m.CumQty != 5 || m.Status != "partiallyFilled" {
					t.Fatalf("unexpected OpenOrderMsg: %+v", m)
				}
			},
		},
		{
			name: "openTrigger",
			raw:  `{"type":"openTrigger","seq":"20","t":"518","status":"open","triggerId":"5","clOrdId":"2001","session":42,"instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"","reduceOnly":true,"oco":"0"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*OpenTriggerMsg)
				if m.Seq != 20 || m.T != 518 || m.Status != "open" || m.Session != 42 {
					t.Fatalf("unexpected OpenTriggerMsg: %+v", m)
				}
			},
		},
		{
			name: "position",
			raw:  `{"type":"position","seq":"21","t":"519","instrument":2,"lots":"-12"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*PositionMsg)
				if m.Seq != 21 || m.T != 519 || m.Instrument != 2 || m.Lots != -12 {
					t.Fatalf("unexpected PositionMsg: %+v", m)
				}
			},
		},
		{
			name: "settled",
			raw:  `{"type":"settled","seq":"22","t":"520","instrument":4,"lots":"-10","price":"102.50","cash":"250000","atRunStart":"XYZ-20261201-100-C"}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*SettledMsg)
				if m.Seq != 22 || m.T != 520 || m.Lots != -10 || m.Price != "102.50" || m.AtRunStart != "XYZ-20261201-100-C" {
					t.Fatalf("unexpected SettledMsg: %+v", m)
				}
			},
		},
		{
			name: "collateral",
			raw:  `{"type":"collateral","seq":"23","t":"521","cash":"5000000","xyz":"1000","equity":"5250000","collateral":"5100000","im":"300000","mm":"150000","margins":[{"instrument":2,"im":"300000","mm":"150000"}],"positions":[{"positionId":"2","instrument":2,"lots":"-12","basis":"-120000","realised":"0","fees":"-100","funding":"50"}],"closed":{"realised":"1000","fees":"-50","funding":"25"}}`,
			chk: func(t *testing.T, msg ServerMessage) {
				m := msg.(*CollateralMsg)
				if m.Seq != 23 || m.T != 521 || m.XYZ.String() != "1000" || m.Equity.String() != "5250000" ||
					m.Collateral.String() != "5100000" || m.IM.String() != "300000" || m.MM.String() != "150000" ||
					len(m.Margins) != 1 || m.Margins[0].Instrument != 2 {
					t.Fatalf("unexpected CollateralMsg: %+v", m)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := decodeServerMessageStrict(t, tc.raw)
			if msg.MessageType() != tc.name {
				t.Fatalf("MessageType() = %q, want %q", msg.MessageType(), tc.name)
			}
			if tc.chk != nil {
				tc.chk(t, msg)
			}
		})
	}
}

func TestWSBackgroundPingPongAndClosedSend(t *testing.T) {
	t.Run("idle_client_answers_pings_and_accepts_order", func(t *testing.T) {
		const pingInterval = 35 * time.Millisecond
		const requiredPings = 4

		var pongs atomic.Int32
		pingsDone := make(chan struct{})
		srvErrCh := make(chan error, 1)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				srvErrCh <- err
				return
			}
			defer func() {
				_ = conn.Close(websocket.StatusNormalClosure, "")
			}()

			ctx := r.Context()
			// Hello / Welcome handshake.
			if _, _, err := conn.Read(ctx); err != nil {
				srvErrCh <- err
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":35,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`)); err != nil {
				srvErrCh <- err
				return
			}

			// Start server-side reader so coder/websocket processes Pong control frames
			// and delivers the eventual NewOrder frame.
			orderCh := make(chan []byte, 1)
			readErrCh := make(chan error, 1)
			go func() {
				_, data, rerr := conn.Read(ctx)
				if rerr != nil {
					readErrCh <- rerr
					return
				}
				orderCh <- data
			}()

			// Send >3 pings; close with HeartbeatTimeout if 3 consecutive pongs are missed.
			missed := 0
			for i := 0; i < requiredPings; i++ {
				time.Sleep(pingInterval)
				pCtx, pCancel := context.WithTimeout(ctx, 2*pingInterval)
				err := conn.Ping(pCtx)
				pCancel()
				if err != nil {
					missed++
					if missed >= 3 {
						_ = conn.Close(websocket.StatusGoingAway, "HeartbeatTimeout")
						srvErrCh <- err
						close(pingsDone)
						return
					}
					continue
				}
				missed = 0
				pongs.Add(1)
			}
			close(pingsDone)

			select {
			case data := <-orderCh:
				var ord NewOrderReq
				if err := json.Unmarshal(data, &ord); err != nil || ord.Type != "newOrder" || ord.ClOrdID != 2001 {
					srvErrCh <- err
					return
				}
				if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"10","session":9,"replayed":false,"orderId":"88","clOrdId":"2001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"1","reqSession":9,"limit":"10000"}`)); err != nil {
					srvErrCh <- err
					return
				}
				srvErrCh <- nil
			case rerr := <-readErrCh:
				srvErrCh <- rerr
			case <-ctx.Done():
				srvErrCh <- ctx.Err()
			}
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:        wsURL,
			Token:      "tok123",
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		// Do not call ReadMessage until >3 ping intervals have completed.
		select {
		case <-pingsDone:
		case <-ctx.Done():
			t.Fatal("timed out waiting for server pings")
		}

		if got := pongs.Load(); got < requiredPings {
			t.Fatalf("answered %d pongs, want %d", got, requiredPings)
		}

		// Session must still be open and accept a NewOrder.
		if err := client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    2001,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		}); err != nil {
			t.Fatalf("NewOrder after idle period failed: %v", err)
		}

		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage orderAccepted failed: %v", err)
		}
		acc, ok := msg.(*OrderAcceptedMsg)
		if !ok || acc.OrderID != 88 || acc.ClOrdID != 2001 {
			t.Fatalf("expected *OrderAcceptedMsg(88, 2001), got %#v", msg)
		}

		if err := <-srvErrCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("send_returns_error_after_server_closes", func(t *testing.T) {
		serverClosed := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ctx := r.Context()
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":50,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`)); err != nil {
				return
			}
			_ = conn.Close(websocket.StatusGoingAway, "HeartbeatTimeout")
			close(serverClosed)
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:        wsURL,
			Token:      "tok123",
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		<-serverClosed
		// Wait for the background reader to observe the server close frame.
		select {
		case <-client.doneCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for background reader to detect server close")
		}

		err = client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    3001,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		})
		if err == nil {
			t.Fatal("expected NewOrder on server-closed connection to return an error, got nil")
		}
	})
}

func TestWSReadQueueSlowConsumerAndContinuousRead(t *testing.T) {
	t.Run("full_queue_closes_connection_with_slow_consumer_error", func(t *testing.T) {
		const limit = 8
		const burst = limit + 4

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() {
				_ = conn.Close(websocket.StatusNormalClosure, "")
			}()

			ctx := r.Context()
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`)); err != nil {
				return
			}

			frame := []byte(`{"type":"heartbeat","feedSeq":"1","releaseT":"1"}`)
			for i := 0; i < burst; i++ {
				if err := conn.Write(ctx, websocket.MessageText, frame); err != nil {
					return
				}
			}
			// Keep handler open until the client closes the connection.
			_, _, _ = conn.Read(ctx)
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:               wsURL,
			Token:             "tok123",
			HTTPClient:        srv.Client(),
			ReadQueueCapacity: limit,
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		// Do not call ReadMessage; wait for the background reader to overflow and close.
		select {
		case <-client.doneCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for slow consumer close")
		}

		client.queueMu.Lock()
		queued := len(client.queue)
		client.queueMu.Unlock()
		if queued != 0 {
			t.Fatalf("expected unread queue to be cleared on overflow, got %d items", queued)
		}

		if _, err := client.ReadMessage(ctx); !errors.Is(err, ErrSlowConsumer) {
			t.Fatalf("ReadMessage error = %v, want errors.Is(_, ErrSlowConsumer)", err)
		}

		err = client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    4001,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		})
		if !errors.Is(err, ErrSlowConsumer) {
			t.Fatalf("NewOrder error = %v, want errors.Is(_, ErrSlowConsumer)", err)
		}
	})

	t.Run("continuous_reader_receives_all_messages_without_slow_consumer", func(t *testing.T) {
		const limit = 8
		const total = limit * 4

		var received atomic.Int32
		progressCh := make(chan struct{}, total)
		srvErrCh := make(chan error, 1)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				srvErrCh <- err
				return
			}
			defer func() {
				_ = conn.Close(websocket.StatusNormalClosure, "")
			}()

			ctx := r.Context()
			if _, _, err := conn.Read(ctx); err != nil {
				srvErrCh <- err
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`)); err != nil {
				srvErrCh <- err
				return
			}

			frame := []byte(`{"type":"heartbeat","feedSeq":"1","releaseT":"1"}`)
			for i := 0; i < total; i++ {
				for int32(i)-received.Load() >= limit/2 {
					select {
					case <-progressCh:
					case <-ctx.Done():
						srvErrCh <- ctx.Err()
						return
					}
				}
				if err := conn.Write(ctx, websocket.MessageText, frame); err != nil {
					srvErrCh <- err
					return
				}
			}

			// Verify the session remains open for an order after streaming.
			_, data, err := conn.Read(ctx)
			if err != nil {
				srvErrCh <- err
				return
			}
			var ord NewOrderReq
			if err := json.Unmarshal(data, &ord); err != nil || ord.Type != "newOrder" || ord.ClOrdID != 4002 {
				srvErrCh <- err
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"10","session":9,"replayed":false,"orderId":"99","clOrdId":"4002","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"1","reqSession":9,"limit":"10000"}`)); err != nil {
				srvErrCh <- err
				return
			}
			srvErrCh <- nil
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:               wsURL,
			Token:             "tok123",
			HTTPClient:        srv.Client(),
			ReadQueueCapacity: limit,
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		for i := 0; i < total; i++ {
			msg, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage %d/%d failed: %v", i+1, total, err)
			}
			if _, ok := msg.(*HeartbeatMsg); !ok {
				t.Fatalf("message %d: expected *HeartbeatMsg, got %T", i+1, msg)
			}
			received.Add(1)
			select {
			case progressCh <- struct{}{}:
			default:
			}
		}

		if err := client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    4002,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		}); err != nil {
			t.Fatalf("NewOrder after continuous reads failed: %v", err)
		}

		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage orderAccepted failed: %v", err)
		}
		if acc, ok := msg.(*OrderAcceptedMsg); !ok || acc.OrderID != 99 {
			t.Fatalf("expected *OrderAcceptedMsg(99), got %#v", msg)
		}

		if err := <-srvErrCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestWSSilentCutDetection(t *testing.T) {
	t.Run("silent_server_returns_heartbeat_timeout_and_fails_send", func(t *testing.T) {
		releaseServer := make(chan struct{})
		defer close(releaseServer)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() {
				_ = conn.CloseNow()
			}()
			ctx := r.Context()
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
			welcome := `{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":50,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.0001"}`
			if err := conn.Write(ctx, websocket.MessageText, []byte(welcome)); err != nil {
				return
			}
			// Keep the connection open while stopping all reads and writes
			// (simulates a silent network cut where no frames or pongs arrive).
			<-releaseServer
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:        wsURL,
			Token:      "tok123",
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		start := time.Now()
		_, err = client.ReadMessage(ctx)
		elapsed := time.Since(start)
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout from ReadMessage, got %v", err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("ReadMessage took too long to detect silent cut: %v", elapsed)
		}

		sendErr := client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    6001,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		})
		if !errors.Is(sendErr, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout on send after silent cut, got %v", sendErr)
		}
	})

	t.Run("quiet_healthy_server_with_pings_stays_open", func(t *testing.T) {
		srvErrCh := make(chan error, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				srvErrCh <- err
				return
			}
			defer func() {
				_ = conn.CloseNow()
			}()
			ctx := r.Context()
			if _, _, err := conn.Read(ctx); err != nil {
				srvErrCh <- err
				return
			}
			welcome := `{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":50,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.0001"}`
			if err := conn.Write(ctx, websocket.MessageText, []byte(welcome)); err != nil {
				srvErrCh <- err
				return
			}

			// Read continuously so client Ping probes receive Pong responses,
			// and also send periodic server Pings (no text frames) for >4 intervals.
			orderCh := make(chan []byte, 1)
			readErrCh := make(chan error, 1)
			go func() {
				_, data, rerr := conn.Read(ctx)
				if rerr != nil {
					readErrCh <- rerr
					return
				}
				orderCh <- data
			}()

			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case data := <-orderCh:
					var ord NewOrderReq
					if err := json.Unmarshal(data, &ord); err != nil || ord.Type != "newOrder" {
						srvErrCh <- fmt.Errorf("unexpected order frame: %s", string(data))
						return
					}
					err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"10","session":9,"replayed":false,"orderId":"77","clOrdId":"6002","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"1","reqSession":9,"limit":"10000"}`))
					srvErrCh <- err
					return
				case rerr := <-readErrCh:
					srvErrCh <- rerr
					return
				case <-ticker.C:
					pingCtx, pingCancel := context.WithTimeout(ctx, 500*time.Millisecond)
					perr := conn.Ping(pingCtx)
					pingCancel()
					if perr != nil {
						srvErrCh <- perr
						return
					}
				}
			}
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := Dial(ctx, DialOptions{
			URL:        wsURL,
			Token:      "tok123",
			HTTPClient: srv.Client(),
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() {
			_ = client.Close()
		}()

		// Stay quiet for >4 heartbeat intervals (5 * 50ms = 250ms > 150ms).
		time.Sleep(260 * time.Millisecond)

		if err := client.NewOrder(ctx, NewOrderReq{
			ReqID:      1,
			ClOrdID:    6002,
			Instrument: 1,
			Side:       types.SideBuy.WSString(),
			Qty:        10,
			OrdType:    types.OrdTypeLimit.WSString(),
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC.WSString(),
		}); err != nil {
			t.Fatalf("NewOrder on quiet healthy session failed: %v", err)
		}

		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage on quiet healthy session failed: %v", err)
		}
		if acc, ok := msg.(*OrderAcceptedMsg); !ok || acc.OrderID != 77 {
			t.Fatalf("expected *OrderAcceptedMsg(77), got %#v", msg)
		}
		if err := <-srvErrCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestWSHelloRejectedError(t *testing.T) {
	cases := []struct {
		name       string
		reason     string
		wantErrStr string
	}{
		{
			name:       "not_authorized",
			reason:     "NotAuthorized",
			wantErrStr: "ws hello rejected: NotAuthorized",
		},
		{
			name:       "not_authorized_expired",
			reason:     "NotAuthorized:expired",
			wantErrStr: "ws hello rejected: NotAuthorized:expired",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() {
					_ = conn.Close(websocket.StatusNormalClosure, "")
				}()

				ctx := r.Context()
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
				payload, err := json.Marshal(ErrorMsg{
					Type:   "error",
					Reason: tc.reason,
				})
				if err != nil {
					return
				}
				_ = conn.Write(ctx, websocket.MessageText, payload)
			}))
			defer srv.Close()

			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			_, _, err := Dial(ctx, DialOptions{
				URL:        wsURL,
				Token:      "bad-token",
				HTTPClient: srv.Client(),
			})
			if err == nil {
				t.Fatalf("expected Dial to fail with HelloRejectedError, got nil")
			}

			var rejected *HelloRejectedError
			if !errors.As(err, &rejected) {
				t.Fatalf("expected errors.As(err, &rejected) to be true, got false (err=%T: %v)", err, err)
			}
			if rejected.Reason != tc.reason {
				t.Fatalf("rejected.Reason = %q, want %q", rejected.Reason, tc.reason)
			}
			if err.Error() != tc.wantErrStr {
				t.Fatalf("err.Error() = %q, want %q", err.Error(), tc.wantErrStr)
			}
		})
	}

	t.Run("network_failure_is_not_hello_rejected_error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		httpClient := srv.Client()
		srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, _, err := Dial(ctx, DialOptions{
			URL:        wsURL,
			Token:      "tok123",
			HTTPClient: httpClient,
		})
		if err == nil {
			t.Fatal("expected Dial to closed local port to return an error, got nil")
		}

		var rejected *HelloRejectedError
		if errors.As(err, &rejected) {
			t.Fatalf("expected errors.As(err, &rejected) to be false for network failure, got true (%+v)", rejected)
		}
	})
}

func TestHedgeModeWSMessagesAndSetPositionMode(t *testing.T) {
	// Verify DecodeServerMessage for positionModeChanged, positionModeRejected,
	// accountSnapshot.positionMode, and hedge-mode positionSide fields.
	changedRaw := `{"type":"positionModeChanged","acctSeq":"11","seq":"100","index":0,"t":"5000","session":0,"replayed":false,"reqRef":"7","reqSession":4,"mode":"hedge"}`
	msg, err := DecodeServerMessage([]byte(changedRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(positionModeChanged): %v", err)
	}
	pmc, ok := msg.(*PositionModeChangedMsg)
	if !ok || pmc.Mode != types.PositionModeHedge || pmc.ReqRef != 7 || pmc.ReqSession != 4 || pmc.AcctSeq != 11 || pmc.Session != 0 {
		t.Fatalf("unexpected PositionModeChangedMsg: %#v", msg)
	}

	rejRaw := `{"type":"positionModeRejected","acctSeq":"12","seq":"101","index":0,"t":"5001","session":4,"replayed":false,"reqRef":"8","reqSession":4,"reason":"OpenPosition"}`
	msg, err = DecodeServerMessage([]byte(rejRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(positionModeRejected): %v", err)
	}
	pmr, ok := msg.(*PositionModeRejectedMsg)
	if !ok || pmr.Reason != types.PositionModeRejectOpenPosition || pmr.ReqRef != 8 || pmr.ReqSession != 4 {
		t.Fatalf("unexpected PositionModeRejectedMsg: %#v", msg)
	}

	snapRaw := `{"type":"accountSnapshot","id":1,"seq":"50","t":"9000","positionMode":"hedge","orders":[{"orderId":"1","clOrdId":"2","session":4,"instrument":2,"side":"buy","positionSide":"long","price":"10000","leaves":"5","cumQty":"0","status":"new"}],"positions":[{"positionId":"2:long","instrument":2,"positionSide":"long","lots":"5"},{"positionId":"2:short","instrument":2,"positionSide":"short","lots":"-3"}],"collateral":null,"liquidation":null}`
	msg, err = DecodeServerMessage([]byte(snapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(accountSnapshot): %v", err)
	}
	snap, ok := msg.(*AccountSnapshotMsg)
	if !ok || snap.PositionMode != types.PositionModeHedge || len(snap.Orders) != 1 || snap.Orders[0].PositionSide != types.PositionSideLong || len(snap.Positions) != 2 || snap.Positions[0].PositionID != "2:long" || snap.Positions[0].PositionSide != types.PositionSideLong || snap.Positions[1].PositionSide != types.PositionSideShort {
		t.Fatalf("unexpected AccountSnapshotMsg: %#v", msg)
	}

	doneRaw := `{"type":"orderDone","acctSeq":"13","seq":"102","index":0,"t":"5002","session":4,"replayed":false,"orderId":"1","clOrdId":"2","instrument":2,"side":"buy","positionSide":"long","cumQty":"0","cumCash":"0","leaves":"0","status":"cancelled","terminal":"cancelled","cancelReason":"requested","reqRef":"9","reqSession":4}`
	msg, err = DecodeServerMessage([]byte(doneRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(orderDone): %v", err)
	}
	done, ok := msg.(*OrderDoneMsg)
	if !ok || done.PositionSide != types.PositionSideLong || done.ReqRef == nil || *done.ReqRef != 9 || done.ReqSession == nil || *done.ReqSession != 4 {
		t.Fatalf("unexpected OrderDoneMsg: %#v", msg)
	}

	// End-to-end SetPositionMode over mock WS server.
	gotReqCh := make(chan SetPositionModeReq, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		ctx := r.Context()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		welcome, _ := json.Marshal(WelcomeMsg{
			Type:         "welcome",
			Protocol:     1,
			Feed:         1,
			HeartbeatMs:  5000,
			CashDecimals: 6,
			XYZQuantum:   "0.001",
		})
		_ = conn.Write(ctx, websocket.MessageText, welcome)

		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req SetPositionModeReq
		if err := json.Unmarshal(data, &req); err == nil {
			gotReqCh <- req
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(changedRaw))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, _, err := Dial(ctx, DialOptions{URL: wsURL, Token: "tok", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = client.Close() }()

	if err := client.SetPositionMode(ctx, 7, types.PositionModeHedge); err != nil {
		t.Fatalf("SetPositionMode: %v", err)
	}
	req := <-gotReqCh
	if req.Type != "setPositionMode" || req.ReqID != 7 || req.Mode != types.PositionModeHedge {
		t.Fatalf("unexpected outbound SetPositionModeReq: %+v", req)
	}
	reply, err := client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if _, ok := reply.(*PositionModeChangedMsg); !ok {
		t.Fatalf("expected *PositionModeChangedMsg, got %T", reply)
	}
}

func TestDecodeMarkGreeksGoldenVectors(t *testing.T) {
	t.Run("mark_with_greeks", func(t *testing.T) {
		raw := `{"feedSeq":"10","releaseT":"10000","type":"mark","instrument":42,"instSeq":"10","eventT":"8","value":"15.96","openInterest":"7","greeks":{"forward":"100","iv":"0.80000000001","delta":"0.579259709439","gamma":"0.009776067349","vega":"0.195521346988","theta":"-0.085707987721"}}`
		msg, err := DecodeServerMessage([]byte(raw))
		if err != nil {
			t.Fatalf("DecodeServerMessage: %v", err)
		}
		m, ok := msg.(*MarkMsg)
		if !ok {
			t.Fatalf("expected *MarkMsg, got %T", msg)
		}
		if m.Instrument != 42 || m.Value != "15.96" || m.OpenInterest == nil || *m.OpenInterest != 7 {
			t.Fatalf("unexpected MarkMsg header: %+v", m)
		}
		if m.Greeks == nil {
			t.Fatal("expected non-nil MarkMsg.Greeks")
		}
		if m.Greeks.Forward != "100" ||
			m.Greeks.IV == nil || *m.Greeks.IV != "0.80000000001" ||
			m.Greeks.Delta != "0.579259709439" ||
			m.Greeks.Gamma != "0.009776067349" ||
			m.Greeks.Vega != "0.195521346988" ||
			m.Greeks.Theta != "-0.085707987721" {
			t.Fatalf("unexpected MarkMsg.Greeks: %+v", m.Greeks)
		}
	})

	t.Run("mark_with_intrinsic_greeks", func(t *testing.T) {
		raw := `{"feedSeq":"10","releaseT":"10000","type":"mark","instrument":42,"instSeq":"10","eventT":"8","value":"0","openInterest":"7","greeks":{"forward":"100","delta":"0","gamma":"0","vega":"0","theta":"0"}}`
		msg, err := DecodeServerMessage([]byte(raw))
		if err != nil {
			t.Fatalf("DecodeServerMessage: %v", err)
		}
		m, ok := msg.(*MarkMsg)
		if !ok {
			t.Fatalf("expected *MarkMsg, got %T", msg)
		}
		if m.Greeks == nil {
			t.Fatal("expected non-nil MarkMsg.Greeks")
		}
		if m.Greeks.IV != nil {
			t.Fatalf("expected nil IV for intrinsic greeks, got %q", *m.Greeks.IV)
		}
		if m.Greeks.Forward != "100" || m.Greeks.Delta != "0" || m.Greeks.Gamma != "0" || m.Greeks.Vega != "0" || m.Greeks.Theta != "0" {
			t.Fatalf("unexpected intrinsic MarkMsg.Greeks: %+v", m.Greeks)
		}
	})

	t.Run("mark_without_greeks", func(t *testing.T) {
		raw := `{"feedSeq":"10","releaseT":"10000","type":"mark","instrument":42,"instSeq":"10","eventT":"8","value":"1500.123400"}`
		msg, err := DecodeServerMessage([]byte(raw))
		if err != nil {
			t.Fatalf("DecodeServerMessage: %v", err)
		}
		m, ok := msg.(*MarkMsg)
		if !ok {
			t.Fatalf("expected *MarkMsg, got %T", msg)
		}
		if m.Greeks != nil {
			t.Fatalf("expected nil MarkMsg.Greeks, got %+v", m.Greeks)
		}
	})
}

func TestDecodeCollateralWithGreeksGoldenVector(t *testing.T) {
	raw := `{"type":"collateral","seq":"130","t":"1806048000000000000","cash":"1000000","xyz":"0","equity":"1000500","collateral":"1000500","im":"0","mm":"0","positions":[{"positionId":"9","instrument":9,"lots":"30","basis":"45000000","entryPrice":"15","mark":"15.96","upnl":"2880000","realised":"0","fees":"3000","funding":"0","greeks":{"forward":"100","iv":"0.8","unit":{"delta":"0.579259709439","gamma":"0.009776067349","vega":"0.195521346988","theta":"-0.085707987721"},"position":{"delta":"1.737779128317","gamma":"0.029328202047","vega":"0.586564040964","theta":"-0.257123963163"}}}],"closed":{"realised":"0","fees":"0","funding":"0"},"greeks":[{"underlying":"XYZ","delta":"1.737779128317","gamma":"0.029328202047","vega":"0.586564040964","theta":"-0.257123963163"}]}`

	msg, err := DecodeServerMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeServerMessage: %v", err)
	}
	cm, ok := msg.(*CollateralMsg)
	if !ok {
		t.Fatalf("expected *CollateralMsg, got %T", msg)
	}
	if cm.Seq != 130 || len(cm.Positions) != 1 {
		t.Fatalf("unexpected CollateralMsg: %+v", cm)
	}
	pg := cm.Positions[0].Greeks
	if pg == nil {
		t.Fatal("expected non-nil Positions[0].Greeks")
	}
	if pg.Forward != "100" || pg.IV == nil || *pg.IV != "0.8" {
		t.Fatalf("unexpected PositionGreeks header: %+v", pg)
	}
	if pg.Unit.Delta != "0.579259709439" || pg.Unit.Gamma != "0.009776067349" || pg.Unit.Vega != "0.195521346988" || pg.Unit.Theta != "-0.085707987721" {
		t.Fatalf("unexpected PositionGreeks.Unit: %+v", pg.Unit)
	}
	if pg.Position.Delta != "1.737779128317" || pg.Position.Gamma != "0.029328202047" || pg.Position.Vega != "0.586564040964" || pg.Position.Theta != "-0.257123963163" {
		t.Fatalf("unexpected PositionGreeks.Position: %+v", pg.Position)
	}
	if len(cm.Greeks) != 1 {
		t.Fatalf("expected 1 UnderlyingGreeks entry, got %d", len(cm.Greeks))
	}
	ug := cm.Greeks[0]
	if ug.Underlying != "XYZ" || ug.Delta != "1.737779128317" || ug.Gamma != "0.029328202047" || ug.Vega != "0.586564040964" || ug.Theta != "-0.257123963163" {
		t.Fatalf("unexpected UnderlyingGreeks: %+v", ug)
	}

	// Verify AccountSnapshotMsg.Collateral decodes the same nested Greeks fields.
	snapRaw := `{"type":"accountSnapshot","id":2,"seq":"130","t":"1806048000000000000","orders":[],"positions":[],"collateral":{"seq":"130","t":"1806048000000000000","cash":"1000000","xyz":"0","equity":"1000500","collateral":"1000500","im":"0","mm":"0","positions":[{"positionId":"9","instrument":9,"lots":"30","basis":"45000000","realised":"0","fees":"3000","funding":"0","greeks":{"forward":"100","iv":"0.8","unit":{"delta":"0.579259709439","gamma":"0.009776067349","vega":"0.195521346988","theta":"-0.085707987721"},"position":{"delta":"1.737779128317","gamma":"0.029328202047","vega":"0.586564040964","theta":"-0.257123963163"}}}],"greeks":[{"underlying":"XYZ","delta":"1.737779128317","gamma":"0.029328202047","vega":"0.586564040964","theta":"-0.257123963163"}]}}`
	snapMsg, err := DecodeServerMessage([]byte(snapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(accountSnapshot): %v", err)
	}
	snap, ok := snapMsg.(*AccountSnapshotMsg)
	if !ok || snap.Collateral == nil || len(snap.Collateral.Positions) != 1 || snap.Collateral.Positions[0].Greeks == nil || len(snap.Collateral.Greeks) != 1 {
		t.Fatalf("unexpected AccountSnapshotMsg.Collateral greeks: %+v", snapMsg)
	}
}

func TestSubscribeGreeksWireFrames(t *testing.T) {
	framesCh := make(chan string, 6)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		ctx := r.Context()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`))
		for i := 0; i < 5; i++ {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			framesCh <- string(data)
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, _, err := Dial(ctx, DialOptions{URL: wsURL, Token: "tok", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = client.Close() }()

	// 1. Default Subscribe must omit "greeks".
	if err := client.Subscribe(ctx, 1, "account", nil); err != nil {
		t.Fatalf("Subscribe(account): %v", err)
	}
	// 2. Golden vector subscribe_account_greeks.
	if err := client.SubscribeWithGreeks(ctx, 2, "account", nil, true); err != nil {
		t.Fatalf("SubscribeWithGreeks(account, true): %v", err)
	}
	// 3. Explicit greeks=false must omit "greeks".
	if err := client.SubscribeWithGreeks(ctx, 3, "all", nil, false); err != nil {
		t.Fatalf("SubscribeWithGreeks(all, false): %v", err)
	}
	// 4. Market-data instruments with greeks=true via SubscribeWithOptions.
	if err := client.SubscribeWithOptions(ctx, 4, "instruments", []uint32{42}, &SubscribeOptions{Greeks: true}); err != nil {
		t.Fatalf("SubscribeWithOptions(instruments, true): %v", err)
	}
	// 5. Market-data all with greeks=true.
	if err := client.SubscribeWithOptions(ctx, 5, "all", nil, &SubscribeOptions{Greeks: true}); err != nil {
		t.Fatalf("SubscribeWithOptions(all, true): %v", err)
	}

	want := []string{
		`{"type":"subscribe","id":1,"scope":"account"}`,
		`{"type":"subscribe","id":2,"scope":"account","greeks":true}`,
		`{"type":"subscribe","id":3,"scope":"all"}`,
		`{"type":"subscribe","id":4,"scope":"instruments","instruments":[42],"greeks":true}`,
		`{"type":"subscribe","id":5,"scope":"all","greeks":true}`,
	}
	for i, w := range want {
		got := <-framesCh
		if got != w {
			t.Fatalf("frame %d = %s, want %s", i, got, w)
		}
	}
}

func TestWSIcebergGoldenVectors(t *testing.T) {
	t.Run("new_order_iceberg", func(t *testing.T) {
		req := NewOrderReq{
			Type:       "newOrder",
			ReqID:      13,
			ClOrdID:    13,
			Instrument: 42,
			Side:       "buy",
			Qty:        10,
			OrdType:    "limit",
			Price:      types.Uint128FromUint64(3001),
			Tif:        "gtc",
			DisplayQty: 2,
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("Marshal new_order_iceberg: %v", err)
		}
		want := `{"type":"newOrder","reqId":"13","clOrdId":"13","instrument":42,"side":"buy","qty":"10","ordType":"limit","price":"3001","tif":"gtc","displayQty":"2"}`
		if string(raw) != want {
			t.Fatalf("new_order_iceberg = %s, want %s", raw, want)
		}

		// Plain order must omit displayQty.
		req.DisplayQty = 0
		plainRaw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("Marshal plain order: %v", err)
		}
		if strings.Contains(string(plainRaw), "displayQty") {
			t.Fatalf("plain newOrder should omit displayQty: %s", plainRaw)
		}
	})

	t.Run("open_order_iceberg", func(t *testing.T) {
		raw := `{"type":"openOrder","seq":"121","t":"1806048000000000000","orderId":"5001","clOrdId":"12","session":2,"instrument":42,"side":"buy","displayQty":"2","price":"3001","leaves":"6","cumQty":"4","status":"partiallyFilled"}`
		msg, err := DecodeServerMessage([]byte(raw))
		if err != nil {
			t.Fatalf("DecodeServerMessage(open_order_iceberg): %v", err)
		}
		oo, ok := msg.(*OpenOrderMsg)
		if !ok {
			t.Fatalf("expected *OpenOrderMsg, got %T", msg)
		}
		if oo.OrderID != 5001 || oo.ClOrdID != 12 || oo.DisplayQty != 2 || oo.Leaves != 6 || oo.CumQty != 4 || oo.Status != "partiallyFilled" {
			t.Fatalf("unexpected OpenOrderMsg: %+v", oo)
		}
	})

	t.Run("order_accepted_and_account_snapshot_iceberg", func(t *testing.T) {
		accRaw := `{"type":"orderAccepted","acctSeq":"7","seq":"120","index":2,"t":"1806048000000000000","session":3,"replayed":false,"orderId":"5001","clOrdId":"13","instrument":42,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"new","reqRef":"9","reqSession":3,"limit":"3001","displayQty":"2"}`
		msg, err := DecodeServerMessage([]byte(accRaw))
		if err != nil {
			t.Fatalf("DecodeServerMessage(orderAccepted): %v", err)
		}
		oa, ok := msg.(*OrderAcceptedMsg)
		if !ok || oa.OrderID != 5001 || oa.DisplayQty != 2 {
			t.Fatalf("unexpected OrderAcceptedMsg: %+v", msg)
		}

		snapRaw := `{"type":"accountSnapshot","id":4,"seq":"121","t":"1806048000000000000","orders":[{"orderId":"5001","clOrdId":"13","session":2,"instrument":42,"side":"buy","displayQty":"2","price":"3001","leaves":"6","cumQty":"4","status":"partiallyFilled"}],"positions":[],"collateral":null,"liquidation":null}`
		snapMsg, err := DecodeServerMessage([]byte(snapRaw))
		if err != nil {
			t.Fatalf("DecodeServerMessage(accountSnapshot): %v", err)
		}
		snap, ok := snapMsg.(*AccountSnapshotMsg)
		if !ok || len(snap.Orders) != 1 || snap.Orders[0].DisplayQty != 2 {
			t.Fatalf("unexpected AccountSnapshotMsg: %+v", snapMsg)
		}
	})
}

func TestSubscribeOrdersWireFramesAndDecode(t *testing.T) {
	framesCh := make(chan string, 5)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		ctx := r.Context()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"account":7,"runId":"run-1","cashDecimals":6,"xyzQuantum":"0.001"}`))
		for i := 0; i < 4; i++ {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			framesCh <- string(data)
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, _, err := Dial(ctx, DialOptions{URL: wsURL, Token: "tok", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = client.Close() }()

	if err := client.Subscribe(ctx, 1, "instruments", []uint32{42}); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if err := client.SubscribeWithOrders(ctx, 2, "instruments", []uint32{42}, false); err != nil {
		t.Fatalf("SubscribeWithOrders(false): %v", err)
	}
	if err := client.SubscribeWithOrders(ctx, 3, "instruments", []uint32{42}, true); err != nil {
		t.Fatalf("SubscribeWithOrders(true): %v", err)
	}
	if err := client.SubscribeWithOptions(ctx, 4, "all", nil, &SubscribeOptions{Greeks: true, Orders: true}); err != nil {
		t.Fatalf("SubscribeWithOptions(both): %v", err)
	}

	want := []string{
		`{"type":"subscribe","id":1,"scope":"instruments","instruments":[42]}`,
		`{"type":"subscribe","id":2,"scope":"instruments","instruments":[42]}`,
		`{"type":"subscribe","id":3,"scope":"instruments","instruments":[42],"orders":true}`,
		`{"type":"subscribe","id":4,"scope":"all","greeks":true,"orders":true}`,
	}
	for i, w := range want {
		got := <-framesCh
		if got != w {
			t.Fatalf("frame %d = %s, want %s", i, got, w)
		}
	}

	snapRaw := `{"type":"bookSnapshot","feedSeq":"10","releaseT":"100","instrument":42,"instSeq":"1","part":0,"lastPart":true,"levels":[{"side":"bid","price":"3001","qty":"6","orders":[{"orderId":"5001","qty":"2"},{"orderId":"5002","qty":"4"}]}]}`
	msg, err := DecodeServerMessage([]byte(snapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(bookSnapshot): %v", err)
	}
	snap, ok := msg.(*BookSnapshotMsg)
	if !ok || len(snap.Levels) != 1 || len(snap.Levels[0].Orders) != 2 || snap.Levels[0].Orders[0].OrderID != 5001 || snap.Levels[0].Orders[1].Qty != 4 {
		t.Fatalf("unexpected BookSnapshotMsg: %+v", msg)
	}

	deltaRaw := `{"type":"bookDelta","feedSeq":"11","releaseT":"101","instrument":42,"instSeq":"2","levels":[{"side":"bid","price":"3001","qty":"4","orders":[{"orderId":"5002","qty":"4"}]}]}`
	dmsg, err := DecodeServerMessage([]byte(deltaRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(bookDelta): %v", err)
	}
	delta, ok := dmsg.(*BookDeltaMsg)
	if !ok || len(delta.Levels) != 1 || len(delta.Levels[0].Orders) != 1 || delta.Levels[0].Orders[0].OrderID != 5002 {
		t.Fatalf("unexpected BookDeltaMsg: %+v", dmsg)
	}
}
