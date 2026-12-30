// SPDX-License-Identifier: MIT

package sbe

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/quantstratum/xynthex-go/types"
)

func TestSOFHAndMDLengthFraming(t *testing.T) {
	payload := []byte{1, 2, 3, 4, 5}
	sofh, err := EncodeSOFH(payload)
	if err != nil {
		t.Fatalf("EncodeSOFH: %v", err)
	}
	if len(sofh) != SOFHLength+len(payload) {
		t.Fatalf("SOFH len = %d, want %d", len(sofh), SOFHLength+len(payload))
	}
	if got := binary.BigEndian.Uint32(sofh[0:4]); got != uint32(len(sofh)) {
		t.Fatalf("SOFH msgLen = %d, want %d", got, len(sofh))
	}
	if got := binary.BigEndian.Uint16(sofh[4:6]); got != SOFHEncodingSBE1LE {
		t.Fatalf("SOFH encoding = 0x%04X, want 0x%04X", got, SOFHEncodingSBE1LE)
	}
	decoded, err := ReadSOFH(bytes.NewReader(sofh))
	if err != nil || !bytes.Equal(decoded, payload) {
		t.Fatalf("ReadSOFH mismatch: err=%v got=%x", err, decoded)
	}

	mdFrame, err := EncodeMDFrame(payload)
	if err != nil {
		t.Fatalf("EncodeMDFrame: %v", err)
	}
	if got := binary.LittleEndian.Uint32(mdFrame[0:4]); got != uint32(len(payload)) {
		t.Fatalf("MD prefix = %d, want %d", got, len(payload))
	}
	mdDecoded, err := ReadMDFrame(bytes.NewReader(mdFrame))
	if err != nil || !bytes.Equal(mdDecoded, payload) {
		t.Fatalf("ReadMDFrame mismatch: err=%v got=%x", err, mdDecoded)
	}
}

func TestFIXPAllTemplatesRoundTripAndBlockLengths(t *testing.T) {
	var sid [16]byte
	for i := range sid {
		sid[i] = byte(i + 1)
	}

	cases := []struct {
		name     string
		msg      interface{ Encode() ([]byte, error) }
		wantTmpl uint16
		wantBlk  uint16
	}{
		{"Negotiate", &FIXPNegotiate{SessionID: sid, Timestamp: 100, ClientFlow: FIXPFlowIdempotent, Credentials: []byte("abc")}, 1, 25},
		{"NegotiationResponse", &FIXPNegotiationResponse{SessionID: sid, RequestTimestamp: 100, ServerFlow: FIXPFlowIdempotent, Credentials: []byte("xyz")}, 2, 25},
		{"NegotiationReject", &FIXPNegotiationReject{SessionID: sid, RequestTimestamp: 100, Code: 4, Reason: "bad"}, 3, 25},
		{"Establish", &FIXPEstablish{SessionID: sid, Timestamp: 200, KeepaliveInterval: 5000, NextSeqNo: 1, Credentials: []byte("cred")}, 5, 36},
		{"EstablishmentAck", &FIXPEstablishmentAck{SessionID: sid, RequestTimestamp: 200, KeepaliveInterval: 5000, NextSeqNo: 1}, 6, 36},
		{"EstablishmentReject", &FIXPEstablishmentReject{SessionID: sid, RequestTimestamp: 200, Code: 7, Reason: "limit"}, 7, 25},
		{"Sequence", &FIXPSequence{NextSeqNo: 42}, 8, 8},
		{"Context", &FIXPContext{SessionID: sid, NextSeqNo: 43}, 9, 24},
		{"UnsequencedHeartbeat", &FIXPUnsequencedHeartbeat{}, 10, 0},
		{"RetransmitRequest", &FIXPRetransmitRequest{SessionID: sid, Timestamp: 300, FromSeqNo: 5, Count: 10}, 11, 36},
		{"Retransmission", &FIXPRetransmission{SessionID: sid, RequestTimestamp: 300, NextSeqNo: 5, Count: 10}, 12, 36},
		{"RetransmitReject", &FIXPRetransmitReject{SessionID: sid, RequestTimestamp: 300, Code: 2, Reason: "gap"}, 13, 25},
		{"Terminate", &FIXPTerminate{SessionID: sid, Code: 0, Reason: "bye"}, 14, 17},
		{"FinishedSending", &FIXPFinishedSending{SessionID: sid, LastSeqNo: 99}, 15, 24},
		{"FinishedReceiving", &FIXPFinishedReceiving{SessionID: sid}, 16, 16},
		{"Applied", &FIXPApplied{FromSeqNo: 1, Count: 3}, 17, 12},
		{"NotApplied", &FIXPNotApplied{FromSeqNo: 4, Count: 2}, 18, 12},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := tc.msg.Encode()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			hdr, err := DecodeHeader(raw)
			if err != nil {
				t.Fatalf("DecodeHeader: %v", err)
			}
			if hdr.SchemaID != SchemaIDFIXP || hdr.Version != SchemaVersionFIXP || hdr.TemplateID != tc.wantTmpl || hdr.BlockLength != tc.wantBlk {
				t.Fatalf("header mismatch: got %+v, want schema=%d v=%d tmpl=%d blk=%d", hdr, SchemaIDFIXP, SchemaVersionFIXP, tc.wantTmpl, tc.wantBlk)
			}
			dec, err := DecodeFIXP(raw)
			if err != nil {
				t.Fatalf("DecodeFIXP: %v", err)
			}
			if !reflect.DeepEqual(dec, tc.msg) {
				t.Fatalf("roundtrip mismatch:\ngot:  %#v\nwant: %#v", dec, tc.msg)
			}
		})
	}
}

func TestSBEMDAllTemplatesRoundTripAndBlockLengths(t *testing.T) {
	dec001, err := types.ParseDec128("0.001")
	if err != nil {
		t.Fatal(err)
	}
	dec100, err := types.ParseDec128("100.25")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		msg      interface{ Encode() ([]byte, error) }
		wantTmpl uint16
		wantBlk  uint16
	}{
		{"MdLogon", &MdLogon{Token: "tok-1"}, 1, 0},
		{"MdLogonAck", &MdLogonAck{Feed: 1, ProtocolVersion: 3, HeartbeatMs: 5000, SnapshotPartLevels: 128, CashDecimals: 6, XYZQuantum: dec001}, 2, 37},
		{"MdLogonReject", &MdLogonReject{Reason: types.ReasonNotAuthorized}, 3, 2},
		{"Subscribe", &Subscribe{RequestID: 1, Scope: types.SubScopeInstruments, Orders: true, Instruments: []uint32{1, 2, 3}}, 4, 6},
		{"Unsubscribe", &Unsubscribe{RequestID: 2, Scope: types.SubScopeAll, Instruments: []uint32{}}, 5, 5},
		{"SubscribeAck", &SubscribeAck{RequestID: 1}, 6, 4},
		{"SubscribeReject", &SubscribeReject{RequestID: 1, Reason: types.ReasonUnknownInstrument, Instrument: 999}, 7, 10},
		{"InstrumentDefinition", &InstrumentDefinition{
			FeedSeq: 10, ReleaseT: 20, DefSeq: 1, EventT: 19, Instrument: 7,
			Symbol: "XYZ-USDC", Kind: types.InstrumentKindSpot, Underlying: "XYZ", Quote: "USDC", Settlement: "USDC",
			ContractSize: dec100, Tick: dec001, Lot: dec001, MinQty: 1, MaxQty: 100000,
			FeeSchedule: 0, Expiry: 0, ListingTime: 10, Strike: dec001, PutCall: types.PutCallNone, Status: types.InstrumentStatusActive,
		}, 8, 199},
		{"InstrumentStatus", &InstrumentStatus{FeedSeq: 11, ReleaseT: 21, DefSeq: 2, EventT: 20, Instrument: 7, Status: types.InstrumentStatusHalted}, 9, 37},
		{"BookSnapshot", &BookSnapshot{FeedSeq: 12, ReleaseT: 22, Instrument: 7, InstSeq: 3, Part: 0, LastPart: true, Levels: []BookLevel{{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), Qty: 50}}}, 10, 33},
		{"BookDelta", &BookDelta{FeedSeq: 13, ReleaseT: 23, Instrument: 7, InstSeq: 4, Part: 0, LastPart: true, Levels: []BookLevel{{Side: types.SideSell, Price: types.Uint128FromUint64(10001), Qty: 25}}}, 11, 33},
		{"Trade", &Trade{FeedSeq: 14, ReleaseT: 24, Instrument: 7, InstSeq: 5, EventT: 24, TradeID: 88, Price: types.Uint128FromUint64(10000), Qty: 10, TakerSide: types.SideBuy}, 12, 69},
		{"Mark", &Mark{FeedSeq: 15, ReleaseT: 25, Instrument: 7, InstSeq: 6, EventT: 25, Value: dec100, HasOpenInterest: true, OpenInterest: 500}, 13, 62},
		{"FundingRate", &FundingRate{FeedSeq: 16, ReleaseT: 26, Instrument: 8, InstSeq: 7, EventT: 26, Rate: dec001, Premium: dec001, Interest: dec001, Mark: dec100}, 14, 104},
		{"IndexValue", &IndexValue{FeedSeq: 17, ReleaseT: 27, RefSeq: 1, EventT: 27, Value: dec100, Stale: false}, 15, 50},
		{"OptionForward", &OptionForward{FeedSeq: 18, ReleaseT: 28, RefSeq: 2, EventT: 28, Expiry: 999999, Value: dec100}, 16, 57},
		{"Fixing", &Fixing{FeedSeq: 19, ReleaseT: 29, RefSeq: 3, EventT: 29, Expiry: 999999, K: 12, Value: dec100}, 17, 65},
		{"Settlement", &Settlement{FeedSeq: 20, ReleaseT: 30, RefSeq: 4, EventT: 30, Expiry: 999999, Price: dec100}, 18, 57},
		{"RefSnapshot", &RefSnapshot{
			FeedSeq: 21, ReleaseT: 31, RefSeq: 5, IndexEventT: 30, IndexValue: dec100, IndexStale: false, HasIndex: true,
			Forwards: []RefForwardEntry{{Expiry: 999999, EventT: 30, Value: dec100}},
			Fixings:  []RefFixingEntry{{Expiry: 999999, K: 1, Value: dec100}},
		}, 19, 51},
		{"ReleaseEnd", &ReleaseEnd{FeedSeq: 22, ReleaseT: 32}, 20, 16},
		{"Heartbeat", &Heartbeat{FeedSeq: 23, ReleaseT: 33}, 21, 16},
		{"RunStatus", &RunStatus{K: dec100, LagNs: 1000, LateCount: 2, Sealed: true}, 22, 34},
		{"RunEnded", &RunEnded{FeedSeq: 24}, 23, 8},
		{"DefinitionsEnd", &DefinitionsEnd{RequestID: 1, DefSeq: 5}, 24, 12},
		{"BookOrders", &BookOrders{
			FeedSeq: 25, ReleaseT: 35, Instrument: 7, InstSeq: 8, Part: 0, LastPart: true,
			Orders: []BookOrder{
				{Side: types.SideBuy, Price: types.Uint128FromUint64(10000), OrderID: 5001, Qty: 10},
				{Side: types.SideSell, Price: types.Uint128FromUint64(10001), OrderID: 5002, Qty: 25},
			},
		}, 25, 33},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := tc.msg.Encode()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			hdr, err := DecodeHeader(raw)
			if err != nil {
				t.Fatalf("DecodeHeader: %v", err)
			}
			if hdr.SchemaID != SchemaIDApp || hdr.Version != SchemaVersionApp || hdr.TemplateID != tc.wantTmpl || hdr.BlockLength != tc.wantBlk {
				t.Fatalf("header mismatch: got %+v, want schema=%d v=%d tmpl=%d blk=%d", hdr, SchemaIDApp, SchemaVersionApp, tc.wantTmpl, tc.wantBlk)
			}
			dec, err := DecodeMD(raw)
			if err != nil {
				t.Fatalf("DecodeMD: %v", err)
			}
			if !reflect.DeepEqual(dec, tc.msg) {
				t.Fatalf("roundtrip mismatch:\ngot:  %#v\nwant: %#v", dec, tc.msg)
			}
		})
	}
}

func TestSBEOEAllTemplatesRoundTripAndBlockLengths(t *testing.T) {
	dec001, err := types.ParseDec128("0.001")
	if err != nil {
		t.Fatal(err)
	}
	rpt := ReportHeader{AcctSeq: 1, Seq: 2, Index: 3, T: 4000, Session: 5, Replayed: true}
	ord := OrderHeader{
		ReportHeader: rpt,
		OrderID:      100,
		ClOrdID:      200,
		Instrument:   1,
		Side:         types.SideBuy,
		CumQty:       5,
		CumCash:      types.Int128FromInt64(-50000),
		Leaves:       5,
		Status:       1,
	}

	cases := []struct {
		name     string
		msg      interface{ Encode() ([]byte, error) }
		wantTmpl uint16
		wantBlk  uint16
	}{
		{"Credentials", &Credentials{Account: 7, Cod: types.CodOn, Secret: "api-key"}, 100, 5},
		{"NewOrder", &NewOrder{ClOrdID: 1001, Instrument: 1, Side: types.SideBuy, Qty: 10, OrdType: types.OrdTypeLimit, Price: types.Uint128FromUint64(10000), Tif: types.TifGTC, ExecInst: types.ExecInstPostOnly | types.ExecInstReduceOnly | types.ExecInstLongLeg, DisplayQty: 2}, 101, 48},
		{"CancelOrder", &CancelOrder{By: types.CancelByOrderID, OrderID: 100, ClOrdID: 0}, 102, 17},
		{"ReplaceOrder", &ReplaceOrder{By: types.CancelByClOrdID, OrderID: 0, ClOrdID: 1001, Price: types.Uint128FromUint64(10050), Qty: 15}, 103, 41},
		{"ReportReplayRequest", &ReportReplayRequest{From: 1}, 104, 8},
		{"PlaceTrigger", &PlaceTrigger{ClOrdID: 2001, Instrument: 1, Side: types.SideSell, Qty: 5, Source: types.TriggerSourceMark, Op: types.TriggerOpAtOrBelow, Level: types.Uint128FromUint64(9900), OrdType: types.OrdTypeMarket, Price: types.Uint128{}, Tif: types.TifIOC, ReduceOnly: true, OCO: 0, PositionSide: types.PositionSideLong}, 105, 67},
		{"CancelTrigger", &CancelTrigger{ClOrdID: 2001}, 106, 8},
		{"MassCancel", &MassCancel{Scope: types.MassCancelScopeInstrument, Instrument: 1, Side: types.MassCancelSideBuy, Triggers: true}, 107, 7},
		{"SessionInfo", &SessionInfo{Session: 5, Account: 7, Cod: types.CodOn, CashDecimals: 6, XYZQuantum: dec001}, 110, 30},
		{"OrderAccepted", &OrderAccepted{OrderHeader: ord, ReqRef: 1, ReqSession: 5, Limit: types.Uint128FromUint64(10000), PositionSide: types.PositionSideLong, DisplayQty: 2}, 111, 124},
		{"OrderRejected", &OrderRejected{OrderHeader: ord, ReqRef: 2, ReqSession: 5, Reason: types.ReasonPositionSide, SubCode: 3, PositionSide: types.PositionSideShort, Text: "margin"}, 112, 104},
		{"Fill", &Fill{OrderHeader: ord, TradeID: 77, Liquidity: 1, Price: types.Uint128FromUint64(10000), Qty: 5, Fee: types.Int128FromInt64(250), PositionSide: types.PositionSideLong}, 113, 137},
		{"OrderDone", &OrderDone{OrderHeader: ord, Terminal: 1, CancelReason: uint8(types.CancelReasonReduceOnly), ReqRef: 99, ReqSession: 5, PositionSide: types.PositionSideShort}, 114, 102},
		{"OrderReplaced", &OrderReplaced{OrderHeader: ord, ReqRef: 3, ReqSession: 5, Price: types.Uint128FromUint64(10050), Qty: 15, PositionSide: types.PositionSideLong}, 115, 124},
		{"ReplaceRejected", &ReplaceRejected{OrderHeader: ord, ReqRef: 4, ReqSession: 5, Reason: types.ReasonPriceBand, SubCode: 0, PositionSide: types.PositionSideShort}, 116, 104},
		{"CancelRejected", &CancelRejected{OrderHeader: ord, ReqRef: 5, ReqSession: 5, Reason: types.ReasonUnknownOrder, PositionSide: types.PositionSideLong}, 117, 102},
		{"EdgeReject", &EdgeReject{RefTemplate: TemplateNewOrder, ReqRef: 6, ClOrdID: 1001, OrderID: 0, Reason: types.ReasonInvalidPrice, Text: "bad"}, 118, 28},
		{"ReplayGap", &ReplayGap{Oldest: 10}, 119, 8},
		{"ReplayComplete", &ReplayComplete{Through: 20, Latest: 25}, 120, 16},
		{"SessionClosed", &SessionClosed{ReportHeader: rpt, CloseReason: 1, Cancelled: 4}, 121, 38},
		{"AdlClose", &AdlClose{ReportHeader: rpt, Instrument: 2, Side: types.SideSell, Lots: 10, Position: -5, Cash: types.Int128FromInt64(12345), AtMark: true, PositionSide: types.PositionSideShort}, 122, 72},
		{"LiquidationStatus", &LiquidationStatus{ReportHeader: rpt, State: 1, Outcome: 2}, 123, 35},
		{"OrderRunEnded", &OrderRunEnded{FeedSeq: 999}, 124, 8},
		{"TriggerAccepted", &TriggerAccepted{ReportHeader: rpt, ReqRef: 7, ReqSession: 5, TriggerID: 300, ClOrdID: 2001, Instrument: 1, Side: types.SideSell, Qty: 5, Source: types.TriggerSourceMark, Op: types.TriggerOpAtOrBelow, Level: types.Uint128FromUint64(9900), OrdType: types.OrdTypeLimit, Price: types.Uint128FromUint64(9850), Tif: types.TifGTC, ReduceOnly: true, OCO: 0, PositionSide: types.PositionSideLong}, 125, 120},
		{"TriggerRejected", &TriggerRejected{ReportHeader: rpt, ReqRef: 8, ReqSession: 5, ClOrdID: 2001, Reason: types.TriggerRejectPositionSide}, 126, 54},
		{"TriggerFired", &TriggerFired{ReportHeader: rpt, TriggerID: 300, ClOrdID: 2001, Qty: 5}, 127, 57},
		{"TriggerCancelled", &TriggerCancelled{ReportHeader: rpt, ReqRef: 9, ReqSession: 5, TriggerID: 300, Reason: 1}, 128, 54},
		{"TriggerDeferred", &TriggerDeferred{ReportHeader: rpt, TriggerID: 300}, 129, 41},
		{"MassCancelReport", &MassCancelReport{ReportHeader: rpt, ReqRef: 10, ReqSession: 5, Scope: types.MassCancelScopeInstrument, Instrument: 1, Side: types.MassCancelSideBoth, Triggers: true, Outcome: types.MassCancelOutcomeApplied, Orders: 4, TriggersCancelled: 2, Reason: 0}, 130, 63},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := tc.msg.Encode()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			hdr, err := DecodeHeader(raw)
			if err != nil {
				t.Fatalf("DecodeHeader: %v", err)
			}
			if hdr.SchemaID != SchemaIDApp || hdr.Version != SchemaVersionApp || hdr.TemplateID != tc.wantTmpl || hdr.BlockLength != tc.wantBlk {
				t.Fatalf("header mismatch: got %+v, want schema=%d v=%d tmpl=%d blk=%d", hdr, SchemaIDApp, SchemaVersionApp, tc.wantTmpl, tc.wantBlk)
			}
			dec, err := DecodeOE(raw)
			if err != nil {
				t.Fatalf("DecodeOE: %v", err)
			}
			if !reflect.DeepEqual(dec, tc.msg) {
				t.Fatalf("roundtrip mismatch:\ngot:  %#v\nwant: %#v", dec, tc.msg)
			}
		})
	}
}

func TestMdClientAndOeClientLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. SBE-MD loopback test
	mdClientConn, mdServerConn := net.Pipe()
	defer func() {
		_ = mdClientConn.Close()
		_ = mdServerConn.Close()
	}()
	mdErrCh := make(chan error, 1)
	go func() {
		defer close(mdErrCh)
		p, err := ReadMDFrame(mdServerConn)
		if err != nil {
			mdErrCh <- err
			return
		}
		m, err := DecodeMD(p)
		if err != nil {
			mdErrCh <- err
			return
		}
		logon, ok := m.(*MdLogon)
		if !ok || logon.Token != "md-tok" {
			mdErrCh <- errors.New("bad md logon")
			return
		}
		ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 3, HeartbeatMs: 5000, CashDecimals: 6}).Encode()
		f, _ := EncodeMDFrame(ack)
		if _, err := mdServerConn.Write(f); err != nil {
			mdErrCh <- err
			return
		}

		// Read Subscribe
		p, err = ReadMDFrame(mdServerConn)
		if err != nil {
			mdErrCh <- err
			return
		}
		subMsg, err := DecodeMD(p)
		if err != nil {
			mdErrCh <- err
			return
		}
		if sub, ok := subMsg.(*Subscribe); !ok || sub.RequestID != 1 {
			mdErrCh <- errors.New("bad subscribe")
			return
		}
		subAck, _ := (&SubscribeAck{RequestID: 1}).Encode()
		f, _ = EncodeMDFrame(subAck)
		_, err = mdServerConn.Write(f)
		mdErrCh <- err
	}()

	mdClient, mdAck, err := NewMdClientFromConn(ctx, mdClientConn, "md-tok")
	if err != nil || mdAck.CashDecimals != 6 {
		t.Fatalf("NewMdClientFromConn failed: ack=%+v err=%v", mdAck, err)
	}
	if err := mdClient.Subscribe(ctx, Subscribe{RequestID: 1, Scope: types.SubScopeAll}); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	msg, err := mdClient.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if _, ok := msg.(*SubscribeAck); !ok {
		t.Fatalf("expected *SubscribeAck, got %T", msg)
	}
	if err := <-mdErrCh; err != nil {
		t.Fatalf("md server error: %v", err)
	}

	// 2. SBE-OE loopback test (FIXP Negotiate -> Establish -> SessionInfo -> NewOrder -> OrderAccepted)
	oeClientConn, oeServerConn := net.Pipe()
	defer func() {
		_ = oeClientConn.Close()
		_ = oeServerConn.Close()
	}()
	oeErrCh := make(chan error, 1)
	go func() {
		defer close(oeErrCh)
		// Negotiate
		p, err := ReadSOFH(oeServerConn)
		if err != nil {
			oeErrCh <- err
			return
		}
		negMsg, err := DecodeFIXP(p)
		if err != nil {
			oeErrCh <- err
			return
		}
		neg, ok := negMsg.(*FIXPNegotiate)
		if !ok {
			oeErrCh <- errors.New("expected negotiate")
			return
		}
		resp, _ := (&FIXPNegotiationResponse{SessionID: neg.SessionID, RequestTimestamp: neg.Timestamp, ServerFlow: FIXPFlowIdempotent}).Encode()
		f, _ := EncodeSOFH(resp)
		if _, err := oeServerConn.Write(f); err != nil {
			oeErrCh <- err
			return
		}
		// Establish
		p, err = ReadSOFH(oeServerConn)
		if err != nil {
			oeErrCh <- err
			return
		}
		estMsg, err := DecodeFIXP(p)
		if err != nil {
			oeErrCh <- err
			return
		}
		est, ok := estMsg.(*FIXPEstablish)
		if !ok {
			oeErrCh <- errors.New("expected establish")
			return
		}
		ack, _ := (&FIXPEstablishmentAck{SessionID: est.SessionID, RequestTimestamp: est.Timestamp, KeepaliveInterval: est.KeepaliveInterval, NextSeqNo: 1}).Encode()
		f, _ = EncodeSOFH(ack)
		if _, err := oeServerConn.Write(f); err != nil {
			oeErrCh <- err
			return
		}
		// Send SessionInfo
		si, _ := (&SessionInfo{Session: 11, Account: 7, Cod: types.CodOn, CashDecimals: 6}).Encode()
		f, _ = EncodeSOFH(si)
		if _, err := oeServerConn.Write(f); err != nil {
			oeErrCh <- err
			return
		}
		// Read NewOrder
		p, err = ReadSOFH(oeServerConn)
		if err != nil {
			oeErrCh <- err
			return
		}
		ordMsg, err := DecodeOE(p)
		if err != nil {
			oeErrCh <- err
			return
		}
		if ord, ok := ordMsg.(*NewOrder); !ok || ord.ClOrdID != 5001 {
			oeErrCh <- errors.New("unexpected new order")
			return
		}
		acc, _ := (&OrderAccepted{
			OrderHeader: OrderHeader{OrderID: 900, ClOrdID: 5001, Instrument: 1, Side: types.SideBuy, Leaves: 10},
			Limit:       types.Uint128FromUint64(10000),
		}).Encode()
		f, _ = EncodeSOFH(acc)
		if _, err := oeServerConn.Write(f); err != nil {
			oeErrCh <- err
			return
		}
		// Read MassCancel
		p, err = ReadSOFH(oeServerConn)
		if err != nil {
			oeErrCh <- err
			return
		}
		mcMsg, err := DecodeOE(p)
		if err != nil {
			oeErrCh <- err
			return
		}
		if mc, ok := mcMsg.(*MassCancel); !ok || mc.Scope != types.MassCancelScopeInstrument || mc.Instrument != 1 || mc.Side != types.MassCancelSideBuy || !mc.Triggers {
			oeErrCh <- errors.New("unexpected mass cancel")
			return
		}
		mcr, _ := (&MassCancelReport{
			ReportHeader:      ReportHeader{AcctSeq: 2, Seq: 2, Session: 11},
			ReqRef:            2,
			ReqSession:        11,
			Scope:             types.MassCancelScopeInstrument,
			Instrument:        1,
			Side:              types.MassCancelSideBuy,
			Triggers:          true,
			Outcome:           types.MassCancelOutcomeApplied,
			Orders:            3,
			TriggersCancelled: 1,
		}).Encode()
		f, _ = EncodeSOFH(mcr)
		if _, err := oeServerConn.Write(f); err != nil {
			oeErrCh <- err
			return
		}
		// Read the keepalive: Sequence on the default idempotent flow
		p, err = ReadSOFH(oeServerConn)
		if err != nil {
			oeErrCh <- err
			return
		}
		hbMsg, err := DecodeFIXP(p)
		if err != nil {
			oeErrCh <- err
			return
		}
		if seq, ok := hbMsg.(*FIXPSequence); !ok || seq.NextSeqNo != 3 {
			oeErrCh <- errors.New("expected Sequence(3) as the heartbeat")
		}
	}()

	oeClient, estAck, err := NewOeClientFromConn(ctx, oeClientConn, OeDialOptions{
		Account: 7,
		Token:   "oe-tok",
		Cod:     types.CodOn,
	})
	if err != nil || estAck.NextSeqNo != 1 {
		t.Fatalf("NewOeClientFromConn failed: ack=%+v err=%v", estAck, err)
	}
	fr, err := oeClient.ReadFrame(ctx)
	if err != nil || fr.App == nil {
		t.Fatalf("ReadFrame SessionInfo: %+v err=%v", fr, err)
	}
	if oeClient.SessionInfo() == nil || oeClient.SessionInfo().Session != 11 {
		t.Fatalf("expected cached SessionInfo(11), got %+v", oeClient.SessionInfo())
	}
	if err := oeClient.NewOrder(ctx, NewOrder{
		ClOrdID:    5001,
		Instrument: 1,
		Side:       types.SideBuy,
		Qty:        10,
		OrdType:    types.OrdTypeLimit,
		Price:      types.Uint128FromUint64(10000),
		Tif:        types.TifGTC,
	}); err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	fr, err = oeClient.ReadFrame(ctx)
	if err != nil || fr.App == nil {
		t.Fatalf("ReadFrame OrderAccepted: %+v err=%v", fr, err)
	}
	acc, ok := fr.App.(*OrderAccepted)
	if !ok || acc.OrderID != 900 {
		t.Fatalf("expected *OrderAccepted(900), got %#v", fr.App)
	}
	if err := oeClient.MassCancel(ctx, MassCancel{
		Scope:      types.MassCancelScopeInstrument,
		Instrument: 1,
		Side:       types.MassCancelSideBuy,
		Triggers:   true,
	}); err != nil {
		t.Fatalf("MassCancel: %v", err)
	}
	fr, err = oeClient.ReadFrame(ctx)
	if err != nil || fr.App == nil {
		t.Fatalf("ReadFrame MassCancelReport: %+v err=%v", fr, err)
	}
	mcr, ok := fr.App.(*MassCancelReport)
	if !ok || mcr.Orders != 3 || mcr.TriggersCancelled != 1 || mcr.Outcome != types.MassCancelOutcomeApplied {
		t.Fatalf("expected *MassCancelReport(3, 1), got %#v", fr.App)
	}
	if err := oeClient.SendHeartbeat(ctx); err != nil {
		t.Fatalf("SendHeartbeat: %v", err)
	}
	if err := <-oeErrCh; err != nil {
		t.Fatalf("oe server error: %v", err)
	}
}

func TestSBENewOrderV3BackwardsCompatDecode(t *testing.T) {
	if SchemaVersionApp != 6 {
		t.Fatalf("SchemaVersionApp = %d, want 6", SchemaVersionApp)
	}
	// Construct a v3 NewOrder with blockLength = 39 (without ExecInst byte at @39 or DisplayQty at @40).
	buf := allocMessage(TemplateNewOrder, SchemaIDApp, 3, 39)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], 777)
	binary.LittleEndian.PutUint32(b[8:12], 3)
	b[12] = uint8(types.SideSell)
	binary.LittleEndian.PutUint64(b[13:21], 25)
	b[21] = uint8(types.OrdTypeLimit)
	putTicks128(b, 22, types.Uint128FromUint64(12345))
	b[38] = uint8(types.TifIOC)

	msg, err := DecodeOE(buf)
	if err != nil {
		t.Fatalf("DecodeOE v3 NewOrder: %v", err)
	}
	ord, ok := msg.(*NewOrder)
	if !ok || ord.ClOrdID != 777 || ord.Instrument != 3 || ord.Side != types.SideSell || ord.Qty != 25 || ord.Price.Lo != 12345 || ord.Tif != types.TifIOC || ord.ExecInst != 0 || ord.DisplayQty != 0 {
		t.Fatalf("unexpected decoded v3 NewOrder: %#v", msg)
	}
}

func TestSBESchemaV6AndV5BackwardsCompat(t *testing.T) {
	t.Run("SubscribeV5DecodesWithoutOrders", func(t *testing.T) {
		buf := allocMessage(TemplateSubscribe, SchemaIDApp, 5, 5)
		b := buf[HeaderLength:]
		binary.LittleEndian.PutUint32(b[0:4], 42)
		b[4] = uint8(types.SubScopeInstruments)
		var err error
		buf, err = appendGroupHeader(buf, 4, 2)
		if err != nil {
			t.Fatal(err)
		}
		var item [4]byte
		binary.LittleEndian.PutUint32(item[:], 7)
		buf = append(buf, item[:]...)
		binary.LittleEndian.PutUint32(item[:], 9)
		buf = append(buf, item[:]...)

		msg, err := DecodeMD(buf)
		if err != nil {
			t.Fatalf("DecodeMD v5 Subscribe: %v", err)
		}
		sub, ok := msg.(*Subscribe)
		if !ok || sub.RequestID != 42 || sub.Scope != types.SubScopeInstruments || sub.Orders || !reflect.DeepEqual(sub.Instruments, []uint32{7, 9}) {
			t.Fatalf("unexpected v5 Subscribe: %#v", msg)
		}
	})

	t.Run("SubscribeV6OrdersFlag", func(t *testing.T) {
		for _, wantOrders := range []bool{false, true} {
			raw, err := (&Subscribe{
				RequestID:   11,
				Scope:       types.SubScopeInstruments,
				Orders:      wantOrders,
				Instruments: []uint32{1, 2},
			}).Encode()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			hdr, err := DecodeHeader(raw)
			if err != nil {
				t.Fatalf("DecodeHeader: %v", err)
			}
			if hdr.Version != 6 || hdr.BlockLength != 6 {
				t.Fatalf("unexpected header: %+v", hdr)
			}
			msg, err := DecodeMD(raw)
			if err != nil {
				t.Fatalf("DecodeMD: %v", err)
			}
			sub, ok := msg.(*Subscribe)
			if !ok || sub.Orders != wantOrders || !reflect.DeepEqual(sub.Instruments, []uint32{1, 2}) {
				t.Fatalf("unexpected v6 Subscribe: %#v", msg)
			}
		}
	})

	t.Run("NewOrderV5BackwardsCompat", func(t *testing.T) {
		buf := allocMessage(TemplateNewOrder, SchemaIDApp, 5, 40)
		b := buf[HeaderLength:]
		binary.LittleEndian.PutUint64(b[0:8], 888)
		binary.LittleEndian.PutUint32(b[8:12], 4)
		b[12] = uint8(types.SideBuy)
		binary.LittleEndian.PutUint64(b[13:21], 50)
		b[21] = uint8(types.OrdTypeLimit)
		putTicks128(b, 22, types.Uint128FromUint64(3001))
		b[38] = uint8(types.TifGTC)
		b[39] = types.ExecInstPostOnly

		msg, err := DecodeOE(buf)
		if err != nil {
			t.Fatalf("DecodeOE v5 NewOrder: %v", err)
		}
		ord, ok := msg.(*NewOrder)
		if !ok || ord.ClOrdID != 888 || ord.ExecInst != types.ExecInstPostOnly || ord.DisplayQty != 0 {
			t.Fatalf("unexpected v5 NewOrder: %#v", msg)
		}
	})

	t.Run("OrderAcceptedV5AndV6", func(t *testing.T) {
		// v5 frame (blockLength = 116) without DisplayQty.
		buf5 := allocMessage(TemplateOrderAccepted, SchemaIDApp, 5, 116)
		b5 := buf5[HeaderLength:]
		putOrderHeader(b5, OrderHeader{OrderID: 5001, ClOrdID: 13, Instrument: 42, Side: types.SideBuy, Leaves: 10})
		binary.LittleEndian.PutUint64(b5[87:95], 9)
		binary.LittleEndian.PutUint32(b5[95:99], 3)
		putTicks128(b5, 99, types.Uint128FromUint64(3001))
		b5[115] = types.PositionSideLong.SBEUint8()

		msg5, err := DecodeOE(buf5)
		if err != nil {
			t.Fatalf("DecodeOE v5 OrderAccepted: %v", err)
		}
		oa5, ok := msg5.(*OrderAccepted)
		if !ok || oa5.OrderID != 5001 || oa5.PositionSide != types.PositionSideLong || oa5.DisplayQty != 0 {
			t.Fatalf("unexpected v5 OrderAccepted: %#v", msg5)
		}

		// v6 frame with DisplayQty = 2 and extra future root block bytes (blockLength = 132).
		buf6 := allocMessage(TemplateOrderAccepted, SchemaIDApp, 6, 132)
		b6 := buf6[HeaderLength:]
		putOrderHeader(b6, OrderHeader{OrderID: 5002, ClOrdID: 14, Instrument: 42, Side: types.SideBuy, Leaves: 10})
		putTicks128(b6, 99, types.Uint128FromUint64(3001))
		b6[115] = types.PositionSideShort.SBEUint8()
		binary.LittleEndian.PutUint64(b6[116:124], 2)

		msg6, err := DecodeOE(buf6)
		if err != nil {
			t.Fatalf("DecodeOE v6 OrderAccepted: %v", err)
		}
		oa6, ok := msg6.(*OrderAccepted)
		if !ok || oa6.OrderID != 5002 || oa6.PositionSide != types.PositionSideShort || oa6.DisplayQty != 2 {
			t.Fatalf("unexpected v6 OrderAccepted: %#v", msg6)
		}
	})

	t.Run("BookOrdersWireLayoutAndErrors", func(t *testing.T) {
		bo := &BookOrders{
			FeedSeq:    100,
			ReleaseT:   200,
			Instrument: 42,
			InstSeq:    7,
			Part:       1,
			LastPart:   true,
			Orders: []BookOrder{
				{Side: types.SideBuy, Price: types.Uint128FromUint64(3001), OrderID: 5001, Qty: 2},
				{Side: types.SideBuy, Price: types.Uint128FromUint64(3001), OrderID: 5002, Qty: 4},
			},
		}
		raw, err := bo.Encode()
		if err != nil {
			t.Fatalf("Encode BookOrders: %v", err)
		}
		// 8B header + 33B root + 4B group header + 2*33B entries = 111B.
		if len(raw) != 8+33+4+2*33 {
			t.Fatalf("BookOrders wire len = %d, want %d", len(raw), 8+33+4+2*33)
		}
		dec, err := DecodeMD(raw)
		if err != nil {
			t.Fatalf("DecodeMD BookOrders: %v", err)
		}
		if !reflect.DeepEqual(dec, bo) {
			t.Fatalf("BookOrders roundtrip mismatch:\ngot:  %#v\nwant: %#v", dec, bo)
		}
		// Truncated BookOrders must return ErrBufferTooShort, not panic.
		if _, err := DecodeMD(raw[:len(raw)-1]); !errors.Is(err, ErrBufferTooShort) {
			t.Fatalf("expected ErrBufferTooShort for truncated BookOrders, got %v", err)
		}
	})
}

func dialLoopbackPair(t *testing.T) (clientConn net.Conn, serverConn net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer func() {
		_ = ln.Close()
	}()
	srvCh := make(chan net.Conn, 1)
	errCh := make(chan error, 1)
	go func() {
		c, aerr := ln.Accept()
		if aerr != nil {
			errCh <- aerr
			return
		}
		srvCh <- c
	}()
	cc, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	select {
	case sc := <-srvCh:
		return cc, sc
	case aerr := <-errCh:
		_ = cc.Close()
		t.Fatalf("accept loopback: %v", aerr)
		return nil, nil
	case <-time.After(2 * time.Second):
		_ = cc.Close()
		t.Fatalf("accept loopback timed out")
		return nil, nil
	}
}

func assertTimeoutError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected timeout error, got nil")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected net.Error timeout, got %T: %v", err, err)
	}
}

func TestMdClientReadTimeoutPreservesPartialFrame(t *testing.T) {
	cases := []struct {
		name  string
		split int // byte offset into the framed message
	}{
		{"cut_inside_header", 2},
		{"cut_inside_payload", MDLengthPrefixBytes + 10},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := dialLoopbackPair(t)
			defer func() {
				_ = clientConn.Close()
				_ = serverConn.Close()
			}()

			msg1 := &Trade{
				FeedSeq:    100,
				ReleaseT:   200,
				Instrument: 7,
				InstSeq:    5,
				EventT:     199,
				TradeID:    88,
				Price:      types.Uint128FromUint64(10025),
				Qty:        12,
				TakerSide:  types.SideBuy,
			}
			msg2 := &Heartbeat{
				FeedSeq:  101,
				ReleaseT: 205,
			}
			p1, err := msg1.Encode()
			if err != nil {
				t.Fatalf("encode msg1: %v", err)
			}
			f1, err := EncodeMDFrame(p1)
			if err != nil {
				t.Fatalf("frame msg1: %v", err)
			}
			p2, err := msg2.Encode()
			if err != nil {
				t.Fatalf("encode msg2: %v", err)
			}
			f2, err := EncodeMDFrame(p2)
			if err != nil {
				t.Fatalf("frame msg2: %v", err)
			}

			releaseRest := make(chan struct{})
			srvErr := make(chan error, 1)
			go func() {
				defer close(srvErr)
				// Logon handshake
				raw, rerr := ReadMDFrame(serverConn)
				if rerr != nil {
					srvErr <- rerr
					return
				}
				if _, derr := DecodeMD(raw); derr != nil {
					srvErr <- derr
					return
				}
				ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 3, HeartbeatMs: 5000, CashDecimals: 6}).Encode()
				ackFrame, _ := EncodeMDFrame(ack)
				if _, werr := serverConn.Write(ackFrame); werr != nil {
					srvErr <- werr
					return
				}
				// Send first part of frame 1 and wait for client timeout.
				if _, werr := serverConn.Write(f1[:tc.split]); werr != nil {
					srvErr <- werr
					return
				}
				<-releaseRest
				// Send remainder of frame 1 followed immediately by frame 2.
				if _, werr := serverConn.Write(f1[tc.split:]); werr != nil {
					srvErr <- werr
					return
				}
				if _, werr := serverConn.Write(f2); werr != nil {
					srvErr <- werr
					return
				}
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
			if err != nil {
				t.Fatalf("NewMdClientFromConn: %v", err)
			}

			shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			_, err = client.ReadMessage(shortCtx)
			shortCancel()
			assertTimeoutError(t, err)

			close(releaseRest)

			got1, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage(1) after timeout: %v", err)
			}
			if !reflect.DeepEqual(got1, msg1) {
				t.Fatalf("msg1 mismatch:\ngot:  %#v\nwant: %#v", got1, msg1)
			}

			got2, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage(2) after timeout: %v", err)
			}
			if !reflect.DeepEqual(got2, msg2) {
				t.Fatalf("msg2 mismatch:\ngot:  %#v\nwant: %#v", got2, msg2)
			}

			if err := <-srvErr; err != nil {
				t.Fatalf("server error: %v", err)
			}
		})
	}
}

func TestOeClientReadTimeoutPreservesPartialFrame(t *testing.T) {
	cases := []struct {
		name  string
		split int // byte offset into the SOFH-framed message
	}{
		{"cut_inside_header", 3},
		{"cut_inside_payload", SOFHLength + 12},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := dialLoopbackPair(t)
			defer func() {
				_ = clientConn.Close()
				_ = serverConn.Close()
			}()

			msg1 := &OrderAccepted{
				OrderHeader: OrderHeader{
					ReportHeader: ReportHeader{AcctSeq: 1, Seq: 2, Index: 0, T: 1000, Session: 11},
					OrderID:      900,
					ClOrdID:      5001,
					Instrument:   1,
					Side:         types.SideBuy,
					Leaves:       10,
					Status:       1,
				},
				ReqRef:     42,
				ReqSession: 11,
				Limit:      types.Uint128FromUint64(10000),
			}
			msg2 := &OrderRunEnded{FeedSeq: 777}
			p1, err := msg1.Encode()
			if err != nil {
				t.Fatalf("encode msg1: %v", err)
			}
			f1, err := EncodeSOFH(p1)
			if err != nil {
				t.Fatalf("frame msg1: %v", err)
			}
			p2, err := msg2.Encode()
			if err != nil {
				t.Fatalf("encode msg2: %v", err)
			}
			f2, err := EncodeSOFH(p2)
			if err != nil {
				t.Fatalf("frame msg2: %v", err)
			}

			releaseRest := make(chan struct{})
			srvErr := make(chan error, 1)
			go func() {
				defer close(srvErr)
				// FIXP Negotiate
				raw, rerr := ReadSOFH(serverConn)
				if rerr != nil {
					srvErr <- rerr
					return
				}
				negMsg, derr := DecodeFIXP(raw)
				if derr != nil {
					srvErr <- derr
					return
				}
				neg, ok := negMsg.(*FIXPNegotiate)
				if !ok {
					srvErr <- errors.New("expected FIXPNegotiate")
					return
				}
				resp, _ := (&FIXPNegotiationResponse{SessionID: neg.SessionID, RequestTimestamp: neg.Timestamp, ServerFlow: FIXPFlowIdempotent}).Encode()
				respFrame, _ := EncodeSOFH(resp)
				if _, werr := serverConn.Write(respFrame); werr != nil {
					srvErr <- werr
					return
				}
				// FIXP Establish
				raw, rerr = ReadSOFH(serverConn)
				if rerr != nil {
					srvErr <- rerr
					return
				}
				estMsg, derr := DecodeFIXP(raw)
				if derr != nil {
					srvErr <- derr
					return
				}
				est, ok := estMsg.(*FIXPEstablish)
				if !ok {
					srvErr <- errors.New("expected FIXPEstablish")
					return
				}
				ack, _ := (&FIXPEstablishmentAck{SessionID: est.SessionID, RequestTimestamp: est.Timestamp, KeepaliveInterval: est.KeepaliveInterval, NextSeqNo: 1}).Encode()
				ackFrame, _ := EncodeSOFH(ack)
				if _, werr := serverConn.Write(ackFrame); werr != nil {
					srvErr <- werr
					return
				}
				// Send first part of frame 1 and wait for client timeout.
				if _, werr := serverConn.Write(f1[:tc.split]); werr != nil {
					srvErr <- werr
					return
				}
				<-releaseRest
				// Send remainder of frame 1 followed immediately by frame 2.
				if _, werr := serverConn.Write(f1[tc.split:]); werr != nil {
					srvErr <- werr
					return
				}
				if _, werr := serverConn.Write(f2); werr != nil {
					srvErr <- werr
					return
				}
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
				Account: 7,
				Token:   "oe-tok",
				Cod:     types.CodOn,
			})
			if err != nil {
				t.Fatalf("NewOeClientFromConn: %v", err)
			}

			shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			_, err = client.ReadFrame(shortCtx)
			shortCancel()
			assertTimeoutError(t, err)

			close(releaseRest)

			fr1, err := client.ReadFrame(ctx)
			if err != nil {
				t.Fatalf("ReadFrame(1) after timeout: %v", err)
			}
			if !reflect.DeepEqual(fr1.App, msg1) {
				t.Fatalf("msg1 mismatch:\ngot:  %#v\nwant: %#v", fr1.App, msg1)
			}

			fr2, err := client.ReadFrame(ctx)
			if err != nil {
				t.Fatalf("ReadFrame(2) after timeout: %v", err)
			}
			if !reflect.DeepEqual(fr2.App, msg2) {
				t.Fatalf("msg2 mismatch:\ngot:  %#v\nwant: %#v", fr2.App, msg2)
			}

			if err := <-srvErr; err != nil {
				t.Fatalf("server error: %v", err)
			}
		})
	}
}

func TestFIXPRejectCodeNamesAndHandshakeErrors(t *testing.T) {
	negCases := []struct {
		code uint8
		want string
	}{
		{0, "Credentials"},
		{1, "FlowTypeNotSupported"},
		{2, "DuplicateId"},
		{3, "Unspecified"},
		{99, "99"},
	}
	for _, tc := range negCases {
		if got := FIXPNegotiationRejectCodeName(tc.code); got != tc.want {
			t.Fatalf("FIXPNegotiationRejectCodeName(%d) = %q, want %q", tc.code, got, tc.want)
		}
	}

	estCases := []struct {
		code uint8
		want string
	}{
		{0, "Unnegotiated"},
		{1, "AlreadyEstablished"},
		{2, "SessionBlocked"},
		{3, "KeepaliveInterval"},
		{4, "Credentials"},
		{5, "Unspecified"},
		{42, "42"},
	}
	for _, tc := range estCases {
		if got := FIXPEstablishmentRejectCodeName(tc.code); got != tc.want {
			t.Fatalf("FIXPEstablishmentRejectCodeName(%d) = %q, want %q", tc.code, got, tc.want)
		}
	}

	t.Run("negotiate_reject_credentials_empty_reason", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		clientConn, serverConn := net.Pipe()
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()
		go func() {
			raw, err := ReadSOFH(serverConn)
			if err != nil {
				return
			}
			negMsg, err := DecodeFIXP(raw)
			if err != nil {
				return
			}
			neg, ok := negMsg.(*FIXPNegotiate)
			if !ok {
				return
			}
			rej, _ := (&FIXPNegotiationReject{
				SessionID:        neg.SessionID,
				RequestTimestamp: neg.Timestamp,
				Code:             0,
				Reason:           "",
			}).Encode()
			f, _ := EncodeSOFH(rej)
			_, _ = serverConn.Write(f)
		}()

		_, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "bad-key",
			Cod:     types.CodOn,
		})
		if err == nil {
			t.Fatal("expected error for NegotiationReject, got nil")
		}
		got := err.Error()
		want := "sbe-oe Negotiate rejected (Credentials, code 0)"
		if got != want {
			t.Fatalf("NegotiationReject error = %q, want %q", got, want)
		}
	})

	t.Run("establish_reject_unnegotiated_with_reason", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		clientConn, serverConn := net.Pipe()
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()
		go func() {
			raw, err := ReadSOFH(serverConn)
			if err != nil {
				return
			}
			negMsg, err := DecodeFIXP(raw)
			if err != nil {
				return
			}
			neg, ok := negMsg.(*FIXPNegotiate)
			if !ok {
				return
			}
			resp, _ := (&FIXPNegotiationResponse{
				SessionID:        neg.SessionID,
				RequestTimestamp: neg.Timestamp,
				ServerFlow:       FIXPFlowIdempotent,
			}).Encode()
			f, _ := EncodeSOFH(resp)
			if _, err := serverConn.Write(f); err != nil {
				return
			}

			raw, err = ReadSOFH(serverConn)
			if err != nil {
				return
			}
			estMsg, err := DecodeFIXP(raw)
			if err != nil {
				return
			}
			est, ok := estMsg.(*FIXPEstablish)
			if !ok {
				return
			}
			rej, _ := (&FIXPEstablishmentReject{
				SessionID:        est.SessionID,
				RequestTimestamp: est.Timestamp,
				Code:             0,
				Reason:           "session not negotiated",
			}).Encode()
			f, _ = EncodeSOFH(rej)
			_, _ = serverConn.Write(f)
		}()

		_, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "tok",
			Cod:     types.CodOn,
		})
		if err == nil {
			t.Fatal("expected error for EstablishmentReject, got nil")
		}
		got := err.Error()
		want := "sbe-oe Establish rejected (Unnegotiated, code 0): session not negotiated"
		if got != want {
			t.Fatalf("EstablishmentReject error = %q, want %q", got, want)
		}
	})

	t.Run("negotiate_reject_unknown_code", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		clientConn, serverConn := net.Pipe()
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()
		go func() {
			raw, err := ReadSOFH(serverConn)
			if err != nil {
				return
			}
			negMsg, err := DecodeFIXP(raw)
			if err != nil {
				return
			}
			neg, ok := negMsg.(*FIXPNegotiate)
			if !ok {
				return
			}
			rej, _ := (&FIXPNegotiationReject{
				SessionID:        neg.SessionID,
				RequestTimestamp: neg.Timestamp,
				Code:             99,
				Reason:           "",
			}).Encode()
			f, _ := EncodeSOFH(rej)
			_, _ = serverConn.Write(f)
		}()

		_, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "tok",
			Cod:     types.CodOn,
		})
		if err == nil {
			t.Fatal("expected error for unknown NegotiationReject code, got nil")
		}
		got := err.Error()
		if !strings.Contains(got, "Negotiate") || !strings.Contains(got, "99") {
			t.Fatalf("unexpected unknown code error: %q", got)
		}
	})
}

func TestMdClientFirstSendAfterCloseReturnsError(t *testing.T) {
	t.Run("peer_eof", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			raw, err := ReadMDFrame(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			if _, err := DecodeMD(raw); err != nil {
				srvErr <- err
				return
			}
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 3, HeartbeatMs: 5000, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}
			srvErr <- serverConn.Close()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}

		if _, err := client.ReadMessage(ctx); !errors.Is(err, io.EOF) {
			t.Fatalf("expected EOF from ReadMessage after server close, got %v", err)
		}

		// The very first send after reading EOF must return an error without writing.
		err = client.Subscribe(ctx, Subscribe{RequestID: 1, Scope: types.SubScopeAll})
		if !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrConnectionClosed on first Subscribe after EOF, got %v", err)
		}

		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("read_timeout_does_not_close", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			raw, err := ReadMDFrame(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			if _, err := DecodeMD(raw); err != nil {
				srvErr <- err
				return
			}
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 3, HeartbeatMs: 5000, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}
			raw, err = ReadMDFrame(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			if _, err := DecodeMD(raw); err != nil {
				srvErr <- err
				return
			}
			subAck, _ := (&SubscribeAck{RequestID: 1}).Encode()
			f, _ = EncodeMDFrame(subAck)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}

		shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		_, err = client.ReadMessage(shortCtx)
		shortCancel()
		assertTimeoutError(t, err)

		if err := client.Subscribe(ctx, Subscribe{RequestID: 1, Scope: types.SubScopeAll}); err != nil {
			t.Fatalf("Subscribe after read timeout failed: %v", err)
		}
		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage SubscribeAck: %v", err)
		}
		if _, ok := msg.(*SubscribeAck); !ok {
			t.Fatalf("expected *SubscribeAck, got %T", msg)
		}

		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestOeClientFirstSendAfterCloseReturnsError(t *testing.T) {
	handshake := func(serverConn net.Conn) ([16]byte, error) {
		var zero [16]byte
		raw, err := ReadSOFH(serverConn)
		if err != nil {
			return zero, err
		}
		negMsg, err := DecodeFIXP(raw)
		if err != nil {
			return zero, err
		}
		neg, ok := negMsg.(*FIXPNegotiate)
		if !ok {
			return zero, errors.New("expected FIXPNegotiate")
		}
		resp, _ := (&FIXPNegotiationResponse{
			SessionID:        neg.SessionID,
			RequestTimestamp: neg.Timestamp,
			ServerFlow:       FIXPFlowIdempotent,
		}).Encode()
		f, _ := EncodeSOFH(resp)
		if _, err := serverConn.Write(f); err != nil {
			return zero, err
		}

		raw, err = ReadSOFH(serverConn)
		if err != nil {
			return zero, err
		}
		estMsg, err := DecodeFIXP(raw)
		if err != nil {
			return zero, err
		}
		est, ok := estMsg.(*FIXPEstablish)
		if !ok {
			return zero, errors.New("expected FIXPEstablish")
		}
		ack, _ := (&FIXPEstablishmentAck{
			SessionID:         est.SessionID,
			RequestTimestamp:  est.Timestamp,
			KeepaliveInterval: est.KeepaliveInterval,
			NextSeqNo:         1,
		}).Encode()
		f, _ = EncodeSOFH(ack)
		if _, err := serverConn.Write(f); err != nil {
			return zero, err
		}
		return est.SessionID, nil
	}

	t.Run("peer_eof", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}
			srvErr <- serverConn.Close()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "oe-tok",
			Cod:     types.CodOn,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}

		if _, err := client.ReadFrame(ctx); !errors.Is(err, io.EOF) {
			t.Fatalf("expected EOF from ReadFrame after server close, got %v", err)
		}

		// The very first send after reading EOF must return an error without writing.
		err = client.NewOrder(ctx, NewOrder{
			ClOrdID:    5001,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		})
		if !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrConnectionClosed on first NewOrder after EOF, got %v", err)
		}

		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("server_terminate", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			sid, err := handshake(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			term, _ := (&FIXPTerminate{
				SessionID: sid,
				Code:      0,
				Reason:    "run change",
			}).Encode()
			f, _ := EncodeSOFH(term)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "oe-tok",
			Cod:     types.CodOn,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}

		fr, err := client.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("ReadFrame terminate: %v", err)
		}
		term, ok := fr.FIXP.(*FIXPTerminate)
		if !ok || term.Reason != "run change" {
			t.Fatalf("expected *FIXPTerminate(run change), got %#v", fr)
		}

		err = client.NewOrder(ctx, NewOrder{
			ClOrdID:    5002,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		})
		if !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrConnectionClosed on first NewOrder after Terminate, got %v", err)
		}
	})

	t.Run("read_timeout_does_not_close", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}
			raw, err := ReadSOFH(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			ordMsg, err := DecodeOE(raw)
			if err != nil {
				srvErr <- err
				return
			}
			if _, ok := ordMsg.(*NewOrder); !ok {
				srvErr <- errors.New("expected NewOrder")
				return
			}
			acc, _ := (&OrderAccepted{
				OrderHeader: OrderHeader{OrderID: 901, ClOrdID: 5003, Instrument: 1, Side: types.SideBuy, Leaves: 10},
				Limit:       types.Uint128FromUint64(10000),
			}).Encode()
			f, _ := EncodeSOFH(acc)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account: 7,
			Token:   "oe-tok",
			Cod:     types.CodOn,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}

		shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		_, err = client.ReadFrame(shortCtx)
		shortCancel()
		assertTimeoutError(t, err)

		if err := client.NewOrder(ctx, NewOrder{
			ClOrdID:    5003,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		}); err != nil {
			t.Fatalf("NewOrder after read timeout failed: %v", err)
		}

		fr, err := client.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("ReadFrame OrderAccepted: %v", err)
		}
		if _, ok := fr.App.(*OrderAccepted); !ok {
			t.Fatalf("expected *OrderAccepted, got %#v", fr)
		}

		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestMdClientSilentCutDetection(t *testing.T) {
	t.Run("silent_server_returns_heartbeat_timeout_and_fails_send", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := ReadMDFrame(serverConn); err != nil {
				srvErr <- err
				return
			}
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 1, HeartbeatMs: 50, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}
		lastRx := time.Now()

		_, err = client.ReadMessage(ctx)
		elapsed := time.Since(lastRx)
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout from ReadMessage, got %v", err)
		}
		if elapsed < 120*time.Millisecond {
			t.Fatalf("ReadMessage timed out too early (%v); expected about 150ms from last received data", elapsed)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("ReadMessage took too long to detect silent cut: %v", elapsed)
		}

		// Subsequent reads must also fail with ErrHeartbeatTimeout.
		if _, err := client.ReadMessage(ctx); !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on subsequent read, got %v", err)
		}

		err = client.Subscribe(ctx, Subscribe{RequestID: 1, Scope: types.SubScopeAll})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on Subscribe, got %v", err)
		}
	})

	t.Run("paused_reads_longer_than_limit_stay_alive", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := ReadMDFrame(serverConn); err != nil {
				srvErr <- err
				return
			}
			// HeartbeatMs=40 => 120ms liveness timeout.
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 1, HeartbeatMs: 40, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}

			// Send 6 heartbeats every 40ms (240ms total) while the client pauses reads.
			for i := uint64(1); i <= 6; i++ {
				time.Sleep(40 * time.Millisecond)
				hb, _ := (&Heartbeat{FeedSeq: i, ReleaseT: i}).Encode()
				f, _ := EncodeMDFrame(hb)
				if _, err := serverConn.Write(f); err != nil {
					srvErr <- err
					return
				}
			}

			raw, err := ReadMDFrame(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			if _, err := DecodeMD(raw); err != nil {
				srvErr <- err
				return
			}
			subAck, _ := (&SubscribeAck{RequestID: 10}).Encode()
			f, _ = EncodeMDFrame(subAck)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}

		// Pause longer than the 120ms liveness limit while heartbeats accumulate in the socket.
		time.Sleep(220 * time.Millisecond)

		for i := 0; i < 6; i++ {
			msg, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage heartbeat %d after pause failed: %v", i+1, err)
			}
			if _, ok := msg.(*Heartbeat); !ok {
				t.Fatalf("expected *Heartbeat, got %T", msg)
			}
		}

		if err := client.Subscribe(ctx, Subscribe{RequestID: 10, Scope: types.SubScopeAll}); err != nil {
			t.Fatalf("Subscribe after paused reads failed: %v", err)
		}
		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage SubscribeAck: %v", err)
		}
		if _, ok := msg.(*SubscribeAck); !ok {
			t.Fatalf("expected *SubscribeAck, got %T", msg)
		}
		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("repeated_cancelled_reads_detect_silent_server", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := ReadMDFrame(serverConn); err != nil {
				srvErr <- err
				return
			}
			// HeartbeatMs=40 => 120ms liveness limit.
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 1, HeartbeatMs: 40, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}
		lastRx := time.Now()
		const limit = 120 * time.Millisecond
		const readTick = 40 * time.Millisecond

		var finalErr error
		iterations := 0
		for i := 0; i < 20; i++ {
			iterations++
			shortCtx, shortCancel := context.WithTimeout(ctx, readTick)
			_, err := client.ReadMessage(shortCtx)
			shortCancel()
			if errors.Is(err, ErrHeartbeatTimeout) {
				finalErr = err
				break
			}
			if !isTimeoutError(err) {
				t.Fatalf("iteration %d: expected timeout or ErrHeartbeatTimeout, got %v", iterations, err)
			}
		}
		elapsed := time.Since(lastRx)
		if !errors.Is(finalErr, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout across repeated short reads, got %v after %d iterations (%v)", finalErr, iterations, elapsed)
		}
		if iterations < 2 {
			t.Fatalf("expected at least 2 short read iterations before ErrHeartbeatTimeout, got %d", iterations)
		}
		if elapsed > limit+2*readTick {
			t.Fatalf("silent server took too long to detect across repeated short reads: %v (limit=%v)", elapsed, limit)
		}

		err = client.Subscribe(ctx, Subscribe{RequestID: 11, Scope: types.SubScopeAll})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on Subscribe, got %v", err)
		}
	})

	t.Run("quiet_healthy_server_sending_heartbeats_stays_open", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if _, err := ReadMDFrame(serverConn); err != nil {
				srvErr <- err
				return
			}
			ack, _ := (&MdLogonAck{Feed: 1, ProtocolVersion: 1, HeartbeatMs: 50, CashDecimals: 6}).Encode()
			f, _ := EncodeMDFrame(ack)
			if _, err := serverConn.Write(f); err != nil {
				srvErr <- err
				return
			}

			// Send 5 heartbeats spaced 50ms apart (total 250ms > 150ms liveness limit).
			for i := uint64(1); i <= 5; i++ {
				time.Sleep(50 * time.Millisecond)
				hb, _ := (&Heartbeat{FeedSeq: i, ReleaseT: i}).Encode()
				f, _ := EncodeMDFrame(hb)
				if _, err := serverConn.Write(f); err != nil {
					srvErr <- err
					return
				}
			}

			raw, err := ReadMDFrame(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			if _, err := DecodeMD(raw); err != nil {
				srvErr <- err
				return
			}
			subAck, _ := (&SubscribeAck{RequestID: 9}).Encode()
			f, _ = EncodeMDFrame(subAck)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewMdClientFromConn(ctx, clientConn, "md-tok")
		if err != nil {
			t.Fatalf("NewMdClientFromConn: %v", err)
		}

		for i := 0; i < 5; i++ {
			msg, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage heartbeat %d failed: %v", i+1, err)
			}
			if _, ok := msg.(*Heartbeat); !ok {
				t.Fatalf("expected *Heartbeat, got %T", msg)
			}
		}

		if err := client.Subscribe(ctx, Subscribe{RequestID: 9, Scope: types.SubScopeAll}); err != nil {
			t.Fatalf("Subscribe after heartbeats failed: %v", err)
		}
		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage SubscribeAck: %v", err)
		}
		if _, ok := msg.(*SubscribeAck); !ok {
			t.Fatalf("expected *SubscribeAck, got %T", msg)
		}
		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestOeClientSilentCutDetection(t *testing.T) {
	handshake := func(serverConn net.Conn) error {
		raw, err := ReadSOFH(serverConn)
		if err != nil {
			return err
		}
		negMsg, err := DecodeFIXP(raw)
		if err != nil {
			return err
		}
		neg, ok := negMsg.(*FIXPNegotiate)
		if !ok {
			return errors.New("expected FIXPNegotiate")
		}
		resp, _ := (&FIXPNegotiationResponse{
			SessionID:        neg.SessionID,
			RequestTimestamp: neg.Timestamp,
			ServerFlow:       FIXPFlowIdempotent,
		}).Encode()
		f, _ := EncodeSOFH(resp)
		if _, err := serverConn.Write(f); err != nil {
			return err
		}

		raw, err = ReadSOFH(serverConn)
		if err != nil {
			return err
		}
		estMsg, err := DecodeFIXP(raw)
		if err != nil {
			return err
		}
		est, ok := estMsg.(*FIXPEstablish)
		if !ok {
			return errors.New("expected FIXPEstablish")
		}
		ack, _ := (&FIXPEstablishmentAck{
			SessionID:         est.SessionID,
			RequestTimestamp:  est.Timestamp,
			KeepaliveInterval: est.KeepaliveInterval,
			NextSeqNo:         1,
		}).Encode()
		f, _ = EncodeSOFH(ack)
		_, err = serverConn.Write(f)
		return err
	}

	t.Run("silent_server_returns_heartbeat_timeout_and_fails_send", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account:           7,
			Token:             "oe-tok",
			Cod:               types.CodOn,
			KeepaliveInterval: 50,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}
		lastRx := time.Now()

		_, err = client.ReadFrame(ctx)
		elapsed := time.Since(lastRx)
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout from ReadFrame, got %v", err)
		}
		if elapsed < 120*time.Millisecond {
			t.Fatalf("ReadFrame timed out too early (%v); expected about 150ms from last received data", elapsed)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("ReadFrame took too long to detect silent cut: %v", elapsed)
		}

		// Subsequent reads must also fail with ErrHeartbeatTimeout.
		if _, err := client.ReadFrame(ctx); !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on subsequent read, got %v", err)
		}

		err = client.NewOrder(ctx, NewOrder{
			ClOrdID:    6001,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on NewOrder, got %v", err)
		}
	})

	t.Run("paused_reads_longer_than_limit_stay_alive", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}

			// Send 6 FIXP Sequence heartbeats every 40ms (240ms total) while the client pauses reads.
			for i := 0; i < 6; i++ {
				time.Sleep(40 * time.Millisecond)
				seq, _ := (&FIXPSequence{NextSeqNo: 1}).Encode()
				f, _ := EncodeSOFH(seq)
				if _, err := serverConn.Write(f); err != nil {
					srvErr <- err
					return
				}
			}

			raw, err := ReadSOFH(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			ordMsg, err := DecodeOE(raw)
			if err != nil {
				srvErr <- err
				return
			}
			if _, ok := ordMsg.(*NewOrder); !ok {
				srvErr <- errors.New("expected NewOrder")
				return
			}
			acc, _ := (&OrderAccepted{
				OrderHeader: OrderHeader{OrderID: 903, ClOrdID: 6003, Instrument: 1, Side: types.SideBuy, Leaves: 10},
				Limit:       types.Uint128FromUint64(10000),
			}).Encode()
			f, _ := EncodeSOFH(acc)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// KeepaliveInterval=40 => 120ms liveness timeout.
		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account:           7,
			Token:             "oe-tok",
			Cod:               types.CodOn,
			KeepaliveInterval: 40,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}

		// Pause longer than the 120ms liveness limit while heartbeats accumulate in the socket.
		time.Sleep(220 * time.Millisecond)

		for i := 0; i < 6; i++ {
			fr, err := client.ReadFrame(ctx)
			if err != nil {
				t.Fatalf("ReadFrame sequence %d after pause failed: %v", i+1, err)
			}
			if _, ok := fr.FIXP.(*FIXPSequence); !ok {
				t.Fatalf("expected *FIXPSequence, got %#v", fr)
			}
		}

		if err := client.NewOrder(ctx, NewOrder{
			ClOrdID:    6003,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		}); err != nil {
			t.Fatalf("NewOrder after paused reads failed: %v", err)
		}
		fr, err := client.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("ReadFrame OrderAccepted: %v", err)
		}
		if _, ok := fr.App.(*OrderAccepted); !ok {
			t.Fatalf("expected *OrderAccepted, got %#v", fr)
		}
		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("repeated_cancelled_reads_detect_silent_server", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// KeepaliveInterval=40 => 120ms liveness limit.
		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account:           7,
			Token:             "oe-tok",
			Cod:               types.CodOn,
			KeepaliveInterval: 40,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}
		lastRx := time.Now()
		const limit = 120 * time.Millisecond
		const readTick = 40 * time.Millisecond

		var finalErr error
		iterations := 0
		for i := 0; i < 20; i++ {
			iterations++
			shortCtx, shortCancel := context.WithTimeout(ctx, readTick)
			_, err := client.ReadFrame(shortCtx)
			shortCancel()
			if errors.Is(err, ErrHeartbeatTimeout) {
				finalErr = err
				break
			}
			if !isTimeoutError(err) {
				t.Fatalf("iteration %d: expected timeout or ErrHeartbeatTimeout, got %v", iterations, err)
			}
		}
		elapsed := time.Since(lastRx)
		if !errors.Is(finalErr, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout across repeated short reads, got %v after %d iterations (%v)", finalErr, iterations, elapsed)
		}
		if iterations < 2 {
			t.Fatalf("expected at least 2 short read iterations before ErrHeartbeatTimeout, got %d", iterations)
		}
		if elapsed > limit+2*readTick {
			t.Fatalf("silent server took too long to detect across repeated short reads: %v (limit=%v)", elapsed, limit)
		}

		err = client.NewOrder(ctx, NewOrder{
			ClOrdID:    6004,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on NewOrder, got %v", err)
		}
	})

	t.Run("quiet_healthy_server_sending_sequences_stays_open", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		srvErr := make(chan error, 1)
		go func() {
			defer close(srvErr)
			if err := handshake(serverConn); err != nil {
				srvErr <- err
				return
			}

			// Send 5 FIXP Sequence heartbeats spaced 50ms apart (250ms > 150ms limit).
			for i := 0; i < 5; i++ {
				time.Sleep(50 * time.Millisecond)
				seq, _ := (&FIXPSequence{NextSeqNo: 1}).Encode()
				f, _ := EncodeSOFH(seq)
				if _, err := serverConn.Write(f); err != nil {
					srvErr <- err
					return
				}
			}

			raw, err := ReadSOFH(serverConn)
			if err != nil {
				srvErr <- err
				return
			}
			ordMsg, err := DecodeOE(raw)
			if err != nil {
				srvErr <- err
				return
			}
			if _, ok := ordMsg.(*NewOrder); !ok {
				srvErr <- errors.New("expected NewOrder")
				return
			}
			acc, _ := (&OrderAccepted{
				OrderHeader: OrderHeader{OrderID: 902, ClOrdID: 6002, Instrument: 1, Side: types.SideBuy, Leaves: 10},
				Limit:       types.Uint128FromUint64(10000),
			}).Encode()
			f, _ := EncodeSOFH(acc)
			_, err = serverConn.Write(f)
			srvErr <- err
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client, _, err := NewOeClientFromConn(ctx, clientConn, OeDialOptions{
			Account:           7,
			Token:             "oe-tok",
			Cod:               types.CodOn,
			KeepaliveInterval: 50,
		})
		if err != nil {
			t.Fatalf("NewOeClientFromConn: %v", err)
		}

		for i := 0; i < 5; i++ {
			fr, err := client.ReadFrame(ctx)
			if err != nil {
				t.Fatalf("ReadFrame sequence %d failed: %v", i+1, err)
			}
			if _, ok := fr.FIXP.(*FIXPSequence); !ok {
				t.Fatalf("expected *FIXPSequence, got %#v", fr)
			}
		}

		if err := client.NewOrder(ctx, NewOrder{
			ClOrdID:    6002,
			Instrument: 1,
			Side:       types.SideBuy,
			Qty:        10,
			OrdType:    types.OrdTypeLimit,
			Price:      types.Uint128FromUint64(10000),
			Tif:        types.TifGTC,
		}); err != nil {
			t.Fatalf("NewOrder after heartbeats failed: %v", err)
		}
		fr, err := client.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("ReadFrame OrderAccepted: %v", err)
		}
		if _, ok := fr.App.(*OrderAccepted); !ok {
			t.Fatalf("expected *OrderAccepted, got %#v", fr)
		}
		if err := <-srvErr; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestSBEOEV4BackwardsCompatAndV5OrderRejectedText(t *testing.T) {
	rpt := ReportHeader{AcctSeq: 10, Seq: 20, Index: 1, T: 1000, Session: 5, Replayed: false}
	ord := OrderHeader{
		ReportHeader: rpt,
		OrderID:      100,
		ClOrdID:      200,
		Instrument:   2,
		Side:         types.SideBuy,
		CumQty:       1,
		CumCash:      types.Int128FromInt64(500),
		Leaves:       4,
		Status:       0,
	}

	// 1. OrderRejected v4 (blockLength=103) vs v5 (blockLength=104): varString text must decode in both!
	v4Rej := allocMessage(TemplateOrderRejected, SchemaIDApp, 4, 103)
	b4 := v4Rej[HeaderLength:]
	putOrderHeader(b4, ord)
	binary.LittleEndian.PutUint64(b4[87:95], 42)
	binary.LittleEndian.PutUint32(b4[95:99], 5)
	binary.LittleEndian.PutUint16(b4[99:101], uint16(types.ReasonInsufficientCollateral))
	binary.LittleEndian.PutUint16(b4[101:103], 7)
	var err error
	v4Rej, err = appendVarBytes(v4Rej, []byte("v4-reject-text"))
	if err != nil {
		t.Fatalf("appendVarBytes v4: %v", err)
	}
	dec4, err := DecodeOE(v4Rej)
	if err != nil {
		t.Fatalf("DecodeOE v4 OrderRejected: %v", err)
	}
	rej4, ok := dec4.(*OrderRejected)
	if !ok || rej4.Text != "v4-reject-text" || rej4.PositionSide != types.PositionSideNone || rej4.Reason != types.ReasonInsufficientCollateral || rej4.SubCode != 7 {
		t.Fatalf("unexpected v4 OrderRejected: %#v", dec4)
	}

	v5Rej, err := (&OrderRejected{
		OrderHeader:  ord,
		ReqRef:       43,
		ReqSession:   5,
		Reason:       types.ReasonPositionSide,
		SubCode:      0,
		PositionSide: types.PositionSideShort,
		Text:         "v5-reject-text",
	}).Encode()
	if err != nil {
		t.Fatalf("Encode v5 OrderRejected: %v", err)
	}
	dec5, err := DecodeOE(v5Rej)
	if err != nil {
		t.Fatalf("DecodeOE v5 OrderRejected: %v", err)
	}
	rej5, ok := dec5.(*OrderRejected)
	if !ok || rej5.Text != "v5-reject-text" || rej5.PositionSide != types.PositionSideShort || rej5.Reason != types.ReasonPositionSide {
		t.Fatalf("unexpected v5 OrderRejected: %#v", dec5)
	}

	// 2. OrderDone v4 (blockLength=89, no reqRef/reqSession/positionSide).
	v4Done := allocMessage(TemplateOrderDone, SchemaIDApp, 4, 89)
	bd4 := v4Done[HeaderLength:]
	putOrderHeader(bd4, ord)
	bd4[87] = 1
	bd4[88] = uint8(types.CancelReasonRequested)
	decDone4, err := DecodeOE(v4Done)
	if err != nil {
		t.Fatalf("DecodeOE v4 OrderDone: %v", err)
	}
	done4, ok := decDone4.(*OrderDone)
	if !ok || done4.Terminal != 1 || done4.CancelReason != uint8(types.CancelReasonRequested) || done4.ReqRef != 0 || done4.ReqSession != 0 || done4.PositionSide != types.PositionSideNone {
		t.Fatalf("unexpected v4 OrderDone: %#v", decDone4)
	}

	// 3. Other v4 templates (PlaceTrigger=66, OrderAccepted=115, Fill=136, OrderReplaced=123,
	// ReplaceRejected=103, CancelRejected=101, AdlClose=71, TriggerAccepted=119).
	v4Templates := []struct {
		name string
		tmpl uint16
		blk  uint16
	}{
		{"PlaceTrigger", TemplatePlaceTrigger, 66},
		{"OrderAccepted", TemplateOrderAccepted, 115},
		{"Fill", TemplateFill, 136},
		{"OrderReplaced", TemplateOrderReplaced, 123},
		{"ReplaceRejected", TemplateReplaceRejected, 103},
		{"CancelRejected", TemplateCancelRejected, 101},
		{"AdlClose", TemplateAdlClose, 71},
		{"TriggerAccepted", TemplateTriggerAccepted, 119},
	}
	for _, tc := range v4Templates {
		t.Run("v4_"+tc.name, func(t *testing.T) {
			buf := allocMessage(tc.tmpl, SchemaIDApp, 4, tc.blk)
			msg, err := DecodeOE(buf)
			if err != nil {
				t.Fatalf("DecodeOE v4 %s: %v", tc.name, err)
			}
			if msg.OETemplateID() != tc.tmpl {
				t.Fatalf("template = %d, want %d", msg.OETemplateID(), tc.tmpl)
			}
		})
	}

	// 4. Invalid positionSide wire byte in v5 returns error without panicking.
	bad := allocMessage(TemplateFill, SchemaIDApp, 5, 137)
	bad[HeaderLength+136] = 99
	if _, err := DecodeOE(bad); err == nil {
		t.Fatalf("expected error for invalid positionSide byte 99")
	}
}

func newSelfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{der},
			PrivateKey:  key,
		}},
		MinVersion: tls.VersionTLS12,
	}
}

func TestSBEDialTimeoutBoundsTLSAndLogon(t *testing.T) {
	const timeout = 150 * time.Millisecond

	t.Run("dial_md_silent_tcp", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen tcp: %v", err)
		}
		done := make(chan struct{})
		t.Cleanup(func() {
			close(done)
			_ = ln.Close()
		})
		go func() {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			<-done
		}()

		start := time.Now()
		_, _, err = DialMD(context.Background(), MdDialOptions{
			Endpoint:  ln.Addr().String(),
			Token:     "tok",
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		assertTimeoutError(t, err)
		if elapsed > time.Second {
			t.Fatalf("DialMD took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})

	t.Run("dial_md_silent_tls_logon", func(t *testing.T) {
		rawLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen tcp: %v", err)
		}
		tlsLn := tls.NewListener(rawLn, newSelfSignedTLSConfig(t))
		done := make(chan struct{})
		t.Cleanup(func() {
			close(done)
			_ = tlsLn.Close()
		})
		go func() {
			conn, aerr := tlsLn.Accept()
			if aerr != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			if tc, ok := conn.(*tls.Conn); ok {
				if herr := tc.Handshake(); herr != nil {
					return
				}
			}
			// Stay silent after TLS handshake; never reply to MdLogon.
			<-done
		}()

		start := time.Now()
		_, _, err = DialMD(context.Background(), MdDialOptions{
			Endpoint:  rawLn.Addr().String(),
			Token:     "tok",
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		assertTimeoutError(t, err)
		if elapsed > time.Second {
			t.Fatalf("DialMD took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})

	t.Run("dial_oe_silent_tcp", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen tcp: %v", err)
		}
		done := make(chan struct{})
		t.Cleanup(func() {
			close(done)
			_ = ln.Close()
		})
		go func() {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			<-done
		}()

		start := time.Now()
		_, _, err = DialOE(context.Background(), OeDialOptions{
			Endpoint:  ln.Addr().String(),
			Account:   7,
			Token:     "tok",
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		assertTimeoutError(t, err)
		if elapsed > time.Second {
			t.Fatalf("DialOE took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})

	t.Run("dial_oe_silent_tls_negotiate", func(t *testing.T) {
		rawLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen tcp: %v", err)
		}
		tlsLn := tls.NewListener(rawLn, newSelfSignedTLSConfig(t))
		done := make(chan struct{})
		t.Cleanup(func() {
			close(done)
			_ = tlsLn.Close()
		})
		go func() {
			conn, aerr := tlsLn.Accept()
			if aerr != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			if tc, ok := conn.(*tls.Conn); ok {
				if herr := tc.Handshake(); herr != nil {
					return
				}
			}
			// Stay silent after TLS handshake; never reply to FIXP Negotiate.
			<-done
		}()

		start := time.Now()
		_, _, err = DialOE(context.Background(), OeDialOptions{
			Endpoint:  rawLn.Addr().String(),
			Account:   7,
			Token:     "tok",
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		assertTimeoutError(t, err)
		if elapsed > time.Second {
			t.Fatalf("DialOE took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})

	t.Run("dial_oe_silent_tls_establish", func(t *testing.T) {
		rawLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen tcp: %v", err)
		}
		tlsLn := tls.NewListener(rawLn, newSelfSignedTLSConfig(t))
		done := make(chan struct{})
		t.Cleanup(func() {
			close(done)
			_ = tlsLn.Close()
		})
		go func() {
			conn, aerr := tlsLn.Accept()
			if aerr != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			p, rerr := ReadSOFH(conn)
			if rerr != nil {
				return
			}
			negMsg, derr := DecodeFIXP(p)
			if derr != nil {
				return
			}
			neg, ok := negMsg.(*FIXPNegotiate)
			if !ok {
				return
			}
			resp, err := (&FIXPNegotiationResponse{
				SessionID:        neg.SessionID,
				RequestTimestamp: neg.Timestamp,
				ServerFlow:       FIXPFlowIdempotent,
			}).Encode()
			if err != nil {
				return
			}
			frame, err := EncodeSOFH(resp)
			if err != nil {
				return
			}
			if _, err := conn.Write(frame); err != nil {
				return
			}
			// Stay silent after NegotiationResponse; never reply to FIXP Establish.
			<-done
		}()

		start := time.Now()
		_, _, err = DialOE(context.Background(), OeDialOptions{
			Endpoint:  rawLn.Addr().String(),
			Account:   7,
			Token:     "tok",
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		assertTimeoutError(t, err)
		if elapsed > time.Second {
			t.Fatalf("DialOE took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})
}
