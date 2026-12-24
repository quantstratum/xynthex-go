// SPDX-License-Identifier: MIT

package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/quantstratum/xynthex-go/types"
)

func TestDecodeServerMessages(t *testing.T) {
	frames := []struct {
		raw      string
		wantType string
	}{
		{`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"cashDecimals":6,"xyzQuantum":"0.001"}`, "welcome"},
		{`{"type":"runStatus","k":"1.0","lagNs":"50","lateCount":"0","sealed":false}`, "runStatus"},
		{`{"type":"subscribed","id":1,"scope":"all"}`, "subscribed"},
		{`{"type":"bookSnapshot","feedSeq":"10","releaseT":"100","instrument":1,"instSeq":"2","part":0,"lastPart":true,"levels":[{"side":"buy","price":"10000","qty":"25"}]}`, "bookSnapshot"},
		{`{"type":"trade","feedSeq":"11","releaseT":"101","instrument":1,"instSeq":"3","eventT":"100","tradeId":"7","price":"10005","qty":"3","takerSide":"buy"}`, "trade"},
		{`{"type":"sessionInfo","session":42,"account":7,"cod":"on","cashDecimals":6,"xyzQuantum":"0.001"}`, "sessionInfo"},
		{`{"type":"orderAccepted","acctSeq":"1","seq":"2","index":0,"t":"500","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"open","limit":"10000"}`, "orderAccepted"},
		{`{"type":"fill","acctSeq":"2","seq":"3","index":0,"t":"501","session":42,"replayed":false,"orderId":"99","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"10","cumCash":"1000000","leaves":"0","status":"filled","tradeId":"7","liquidity":"taker","price":"10000","qty":"10","fee":"500"}`, "fill"},
		{`{"type":"triggerAccepted","acctSeq":"3","seq":"4","index":0,"t":"502","session":42,"replayed":false,"triggerId":"5","clOrdId":"2001","instrument":1,"side":"sell","qty":"5","source":"mark","op":"atOrBelow","level":"9900","ordType":"market","price":"0","tif":"ioc","reduceOnly":true,"oco":"0"}`, "triggerAccepted"},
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
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"cashDecimals":6,"xyzQuantum":"0.001"}`))

		// 2. Expect subscribe
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var sub SubscribeReq
		if err := json.Unmarshal(data, &sub); err != nil || sub.Type != "subscribe" || sub.Scope != "all" {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"subscribed","id":1,"scope":"all"}`))

		// 3. Expect openSession
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var open OpenSessionReq
		if err := json.Unmarshal(data, &open); err != nil || open.Type != "openSession" || open.Cod != "on" {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"sessionInfo","id":2,"session":9,"account":7,"cod":"on","cashDecimals":6,"xyzQuantum":"0.001"}`))

		// 4. Expect newOrder
		_, data, err = conn.Read(ctx)
		if err != nil {
			return
		}
		var ord NewOrderReq
		if err := json.Unmarshal(data, &ord); err != nil || ord.Type != "newOrder" || ord.ClOrdID != 1001 || !ord.PostOnly || !ord.ReduceOnly {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"orderAccepted","acctSeq":"1","seq":"1","index":0,"t":"10","session":9,"replayed":false,"orderId":"55","clOrdId":"1001","instrument":1,"side":"buy","cumQty":"0","cumCash":"0","leaves":"10","status":"open","limit":"10000"}`))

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
	if !ok || acc.OrderID != 55 || acc.Limit.Lo != 10000 {
		t.Fatalf("expected *OrderAcceptedMsg(55), got %#v", msg)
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
	colRaw := `{"type":"collateral","account":7,"cash":"5000000","positions":[{"positionId":"pos-1","instrument":3,"lots":"-5","basis":"50000","realised":"1000","fees":"-50","funding":"0","entryPrice":"100.00","mark":"99.50","upnl":"250"}]}`
	msg, err := DecodeServerMessage([]byte(colRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(collateral): %v", err)
	}
	col, ok := msg.(*CollateralMsg)
	if !ok {
		t.Fatalf("expected *CollateralMsg, got %T", msg)
	}
	if len(col.Positions) != 1 || col.Positions[0].PositionID != "pos-1" || col.Positions[0].Lots != -5 ||
		col.Positions[0].Mark == nil || *col.Positions[0].Mark != "99.50" || col.Positions[0].IM != nil {
		t.Fatalf("unexpected CollateralMsg.Positions: %+v", col.Positions)
	}

	snapRaw := `{"type":"accountSnapshot","account":7,"collateral":{"cash":"5000000","positions":[{"positionId":"pos-2","instrument":1,"lots":"10","basis":"100000","realised":"0","fees":"0","funding":"0"}]}}`
	snapMsg, err := DecodeServerMessage([]byte(snapRaw))
	if err != nil {
		t.Fatalf("DecodeServerMessage(accountSnapshot): %v", err)
	}
	snap, ok := snapMsg.(*AccountSnapshotMsg)
	if !ok {
		t.Fatalf("expected *AccountSnapshotMsg, got %T", snapMsg)
	}
	if snap.Collateral == nil || len(snap.Collateral.Positions) != 1 || snap.Collateral.Positions[0].PositionID != "pos-2" {
		t.Fatalf("unexpected AccountSnapshotMsg.Collateral: %+v", snap.Collateral)
	}

	closedColRaw := `{"type":"collateral","account":7,"cash":"5050000","closed":{"realised":"75000","fees":"-1500","funding":"3200"}}`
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

	closedSnapRaw := `{"type":"accountSnapshot","account":7,"collateral":{"cash":"5050000","closed":{"realised":"-4200","fees":"-300","funding":"100"}}}`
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
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":1,"feed":1,"heartbeatMs":5000,"cashDecimals":6,"xyzQuantum":"0.001"}`))

		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req OpenSessionReq
		if err := json.Unmarshal(data, &req); err != nil || req.Type != "openSession" || !req.Takeover || req.Cod != "off" {
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"error","reason":"Unsupported"}`))
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"sessionInfo","id":3,"session":10,"account":7,"cod":"off","cashDecimals":6,"xyzQuantum":"0.001"}`))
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
