// SPDX-License-Identifier: MIT

package fix

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/quantstratum/xynthex-go/types"
)

func TestFIXEncodeDecodeAndChecksum(t *testing.T) {
	ts := time.Date(2026, 12, 15, 10, 20, 30, 123000000, time.UTC)
	frame, err := Encode(MsgLogon, 1, "ACC42", "XYNTHEX", ts, []Field{
		{Tag: TagEncryptMethod, Value: "0"},
		{Tag: TagHeartBtInt, Value: "30"},
		{Tag: TagResetSeqNumFlag, Value: "Y"},
		{Tag: TagUsername, Value: "42"},
		{Tag: TagPassword, Value: "secret-token"},
		{Tag: TagCancelOnDisconnect, Value: "Y"},
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	raw, err := Decode(frame)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if raw.MsgType() != MsgLogon {
		t.Fatalf("MsgType = %q, want A", raw.MsgType())
	}
	if raw.GetString(TagSenderCompID) != "ACC42" || raw.GetString(TagTargetCompID) != "XYNTHEX" {
		t.Fatalf("unexpected comp ids: %q -> %q", raw.GetString(TagSenderCompID), raw.GetString(TagTargetCompID))
	}
	if raw.GetString(TagSendingTime) != "20261215-10:20:30.123" {
		t.Fatalf("unexpected SendingTime: %q", raw.GetString(TagSendingTime))
	}

	// Corrupt checksum byte and verify rejection.
	bad := append([]byte(nil), frame...)
	bad[len(bad)-2] = '9'
	if bad[len(bad)-2] == frame[len(frame)-2] {
		bad[len(bad)-2] = '0'
	}
	if _, err := Decode(bad); !errors.Is(err, ErrBadChecksum) {
		t.Fatalf("expected ErrBadChecksum, got %v", err)
	}
}

func TestFIXClientLoopback(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	}()

	errCh := make(chan error, 1)
	go func() {
		defer close(errCh)
		sr := bufio.NewReader(serverConn)

		// 1. Read Logon
		f, err := ReadFrame(sr)
		if err != nil {
			errCh <- err
			return
		}
		raw, err := Decode(f)
		if err != nil || raw.MsgType() != MsgLogon || raw.GetString(TagUsername) != "7" || raw.GetString(TagPassword) != "tok" {
			errCh <- errors.New("unexpected logon")
			return
		}
		reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
			{Tag: TagEncryptMethod, Value: "0"},
			{Tag: TagHeartBtInt, Value: "30"},
			{Tag: TagResetSeqNumFlag, Value: "Y"},
			{Tag: TagCashDecimals, Value: "6"},
			{Tag: TagXYZQuantum, Value: "0.001"},
		})
		if err != nil {
			errCh <- err
			return
		}
		if _, err := serverConn.Write(reply); err != nil {
			errCh <- err
			return
		}

		// 2. Read NewOrderSingle
		f, err = ReadFrame(sr)
		if err != nil {
			errCh <- err
			return
		}
		raw, err = Decode(f)
		if err != nil || raw.MsgType() != MsgNewOrderSingle || raw.GetString(TagClOrdID) != "1001" {
			errCh <- errors.New("unexpected new order single")
			return
		}
		er, err := Encode(MsgExecutionReport, 2, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
			{Tag: TagOrderID, Value: "500"},
			{Tag: TagClOrdID, Value: "1001"},
			{Tag: TagExecID, Value: "1"},
			{Tag: TagExecType, Value: "0"},
			{Tag: TagOrdStatus, Value: "0"},
			{Tag: TagSymbol, Value: "XYZ-USDC"},
			{Tag: TagSide, Value: "1"},
			{Tag: TagOrderQty, Value: "10"},
			{Tag: TagPrice, Value: "100.00"},
			{Tag: TagLeavesQty, Value: "10"},
			{Tag: TagCumQty, Value: "0"},
		})
		if err != nil {
			errCh <- err
			return
		}
		_, err = serverConn.Write(er)
		errCh <- err
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
	cod := true
	logon, err := client.Logon(ctx, LogonRequest{
		AccountID:          7,
		Token:              "tok",
		HeartBtInt:         30,
		CancelOnDisconnect: &cod,
	})
	if err != nil {
		t.Fatalf("Logon: %v", err)
	}
	if logon.CashDecimals != 6 || logon.XYZQuantum != "0.001" {
		t.Fatalf("unexpected logon ack: %+v", logon)
	}

	secID := uint32(1)
	if _, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
		ClOrdID:     1001,
		Symbol:      "XYZ-USDC",
		SecurityID:  &secID,
		Side:        types.SideBuy,
		OrderQty:    10,
		OrdType:     "2",
		Price:       "100.00",
		TimeInForce: types.TifGTC.FIXString(),
	}); err != nil {
		t.Fatalf("NewOrderSingle: %v", err)
	}

	msg, err := client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	er, ok := msg.(*ExecutionReportMessage)
	if !ok || er.OrderID != "500" || er.Price != "100.00" {
		t.Fatalf("unexpected execution report: %#v", msg)
	}

	if err := <-errCh; err != nil {
		t.Fatalf("server goroutine error: %v", err)
	}
}

func TestFIXLargeSecurityListFrame(t *testing.T) {
	const count = 2500
	fields := make([]Field, 0, 4+count*2)
	fields = append(fields,
		Field{Tag: TagSecurityReqID, Value: "SEC-BIG"},
		Field{Tag: TagSecurityResponseID, Value: "RESP-1"},
		Field{Tag: TagSecurityRequestResult, Value: "0"},
		Field{Tag: TagNoRelatedSym, Value: strconv.Itoa(count)},
	)
	for i := 0; i < count; i++ {
		fields = append(fields,
			Field{Tag: TagSymbol, Value: fmt.Sprintf("XYZ-20261231-%05d-C", i)},
			Field{Tag: TagSecurityID, Value: strconv.Itoa(i)},
		)
	}

	frame, err := Encode(MsgSecurityList, 3, "XYNTHEX", "ACC7", time.Now().UTC(), fields)
	if err != nil {
		t.Fatalf("Encode large SecurityList: %v", err)
	}
	if len(frame) <= 64*1024 {
		t.Fatalf("expected frame > 64 KiB, got %d bytes", len(frame))
	}

	readFrame, err := ReadFrame(bufio.NewReader(bytes.NewReader(frame)))
	if err != nil {
		t.Fatalf("ReadFrame large SecurityList: %v", err)
	}
	raw, err := Decode(readFrame)
	if err != nil {
		t.Fatalf("Decode large SecurityList: %v", err)
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage large SecurityList: %v", err)
	}
	sl, ok := msg.(*SecurityListMessage)
	if !ok {
		t.Fatalf("expected *SecurityListMessage, got %T", msg)
	}
	if sl.SecurityReqID != "SEC-BIG" || len(sl.Securities) != count {
		t.Fatalf("unexpected SecurityList: reqID=%q count=%d", sl.SecurityReqID, len(sl.Securities))
	}
}

func TestFIXV114ExecInstOcoAndMassCancel(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	}()

	errCh := make(chan error, 1)
	go func() {
		defer close(errCh)
		sr := bufio.NewReader(serverConn)

		// 1. Read NewOrderSingle with ExecInst="6 E" and OcoGroup=42
		f, err := ReadFrame(sr)
		if err != nil {
			errCh <- err
			return
		}
		raw, err := Decode(f)
		if err != nil {
			errCh <- err
			return
		}
		if raw.MsgType() != MsgNewOrderSingle || raw.GetString(TagExecInst) != "6 E" || raw.GetString(TagOcoGroup) != "42" {
			errCh <- fmt.Errorf("unexpected NewOrderSingle tags: type=%q execInst=%q oco=%q", raw.MsgType(), raw.GetString(TagExecInst), raw.GetString(TagOcoGroup))
			return
		}
		er, err := Encode(MsgExecutionReport, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
			{Tag: TagOrderID, Value: "700"},
			{Tag: TagClOrdID, Value: "2001"},
			{Tag: TagExecID, Value: "1"},
			{Tag: TagExecType, Value: "0"},
			{Tag: TagOrdStatus, Value: "0"},
			{Tag: TagExecInst, Value: "6 E"},
			{Tag: TagOcoGroup, Value: "42"},
		})
		if err != nil {
			errCh <- err
			return
		}
		if _, err := serverConn.Write(er); err != nil {
			errCh <- err
			return
		}

		// 2. Read OrderMassCancelRequest (q)
		f, err = ReadFrame(sr)
		if err != nil {
			errCh <- err
			return
		}
		raw, err = Decode(f)
		if err != nil {
			errCh <- err
			return
		}
		if raw.MsgType() != MsgOrderMassCancelRequest ||
			raw.GetString(TagClOrdID) != "3001" ||
			raw.GetString(TagMassCancelRequestType) != "1" ||
			raw.GetString(TagSecurityID) != "5" ||
			raw.GetString(TagSecurityIDSource) != "8" ||
			raw.GetString(TagSide) != "1" {
			errCh <- fmt.Errorf("unexpected MassCancelRequest: %+v", raw.Fields)
			return
		}
		rep, err := Encode(MsgOrderMassCancelReport, 2, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
			{Tag: TagClOrdID, Value: "3001"},
			{Tag: TagOrderID, Value: "NONE"},
			{Tag: TagMassCancelRequestType, Value: "1"},
			{Tag: TagMassCancelResponse, Value: "1"},
			{Tag: TagTotalAffectedOrders, Value: "4"},
			{Tag: TagSecurityID, Value: "5"},
			{Tag: TagSecurityIDSource, Value: "8"},
			{Tag: TagSide, Value: "1"},
			{Tag: TagTransactTime, Value: "20261216-06:00:00.000"},
			{Tag: TagAccountSeq, Value: "99"},
			{Tag: TagOwnerSession, Value: "12"},
			{Tag: TagAccountReportReqID, Value: "R1"},
		})
		if err != nil {
			errCh <- err
			return
		}
		_, err = serverConn.Write(rep)
		errCh <- err
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
	secID := uint32(5)
	oco := uint64(42)
	src := types.TriggerSourceMark
	if _, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
		ClOrdID:       2001,
		SecurityID:    &secID,
		Side:          types.SideBuy,
		OrderQty:      10,
		OrdType:       "4",
		Price:         "100.00",
		StopPx:        "99.50",
		TimeInForce:   types.TifGTC.FIXString(),
		ExecInst:      "6 E",
		TriggerSource: &src,
		OcoGroup:      &oco,
	}); err != nil {
		t.Fatalf("NewOrderSingle: %v", err)
	}
	msg, err := client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage ER: %v", err)
	}
	er, ok := msg.(*ExecutionReportMessage)
	if !ok || er.ExecInst != "6 E" || er.OcoGroup != "42" {
		t.Fatalf("unexpected ER: %#v", msg)
	}

	buy := types.SideBuy
	if _, err := client.MassCancelRequest(ctx, OrderMassCancelRequest{
		ClOrdID:               3001,
		MassCancelRequestType: "1",
		SecurityID:            &secID,
		Side:                  &buy,
	}); err != nil {
		t.Fatalf("MassCancelRequest: %v", err)
	}
	msg, err = client.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("ReadMessage MassCancelReport: %v", err)
	}
	mcr, ok := msg.(*OrderMassCancelReportMessage)
	if !ok ||
		mcr.ClOrdID != "3001" ||
		mcr.OrderID != "NONE" ||
		mcr.MassCancelRequestType != "1" ||
		mcr.MassCancelResponse != "1" ||
		mcr.TotalAffectedOrders != "4" ||
		mcr.SecurityID != "5" ||
		mcr.SecurityIDSource != "8" ||
		mcr.Side != "1" ||
		mcr.AccountSeq != "99" ||
		mcr.OwnerSession != "12" ||
		mcr.AccountReportReqID != "R1" {
		t.Fatalf("unexpected OrderMassCancelReportMessage: %#v", msg)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server goroutine error: %v", err)
	}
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

func TestFIXFirstSendAfterCloseReturnsError(t *testing.T) {
	t.Run("peer_eof", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}
			errCh <- serverConn.Close()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}

		if _, err := client.ReadMessage(ctx); !errors.Is(err, io.EOF) {
			t.Fatalf("expected EOF from ReadMessage after server close, got %v", err)
		}

		// The very first send after reading EOF must return an error without writing.
		_, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     1001,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		})
		if !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrConnectionClosed on first send after EOF, got %v", err)
		}

		if err := <-errCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})

	t.Run("server_logout", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}
			logoutFrame, err := Encode(MsgLogout, 2, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagText, Value: "run change"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(logoutFrame); err != nil {
				errCh <- err
				return
			}
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}

		msg, err := client.ReadMessage(ctx)
		if err != nil {
			t.Fatalf("ReadMessage logout: %v", err)
		}
		logout, ok := msg.(*LogoutMessage)
		if !ok || logout.Text != "run change" {
			t.Fatalf("expected *LogoutMessage(run change), got %#v", msg)
		}

		_, err = client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     1002,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		})
		if !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrConnectionClosed on first send after Logout, got %v", err)
		}
	})

	t.Run("read_timeout_does_not_close", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}
			// Wait for the client's order sent after a read deadline timeout.
			f, err = ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			raw, err := Decode(f)
			if err != nil || raw.MsgType() != MsgNewOrderSingle {
				errCh <- fmt.Errorf("expected NewOrderSingle, got err=%v", err)
				return
			}
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}

		shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		_, err := client.ReadMessage(shortCtx)
		shortCancel()
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected timeout error, got %v", err)
		}

		if _, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     1003,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		}); err != nil {
			t.Fatalf("NewOrderSingle after read timeout failed: %v", err)
		}

		if err := <-errCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestFIXSilentCutDetection(t *testing.T) {
	t.Run("silent_server_returns_heartbeat_timeout_and_fails_send", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		doneCh := make(chan struct{})
		defer close(doneCh)
		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}
		lastRx := time.Now()
		const limit = 150 * time.Millisecond
		client.SetLivenessTimeout(limit)

		_, err := client.ReadMessage(ctx)
		elapsed := time.Since(lastRx)
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("expected ErrHeartbeatTimeout from ReadMessage, got %v", err)
		}
		if elapsed < 120*time.Millisecond {
			t.Fatalf("ReadMessage timed out too early (%v); expected about %v from last received data", elapsed, limit)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("ReadMessage took too long to detect silent cut: %v", elapsed)
		}

		// Subsequent reads must also fail with ErrHeartbeatTimeout.
		if _, err := client.ReadMessage(ctx); !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on subsequent read, got %v", err)
		}

		_, err = client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     2001,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on send, got %v", err)
		}
	})

	t.Run("paused_reads_longer_than_limit_stay_alive", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}

			// Send 6 heartbeats every 40ms (240ms total) while the client pauses reads.
			for i := uint64(2); i <= 7; i++ {
				time.Sleep(40 * time.Millisecond)
				hb, err := Encode(MsgHeartbeat, i, "XYNTHEX", "ACC7", time.Now().UTC(), nil)
				if err != nil {
					errCh <- err
					return
				}
				if _, err := serverConn.Write(hb); err != nil {
					errCh <- err
					return
				}
			}

			// Expect client's order after resuming reads.
			f, err = ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			raw, err := Decode(f)
			if err != nil || raw.MsgType() != MsgNewOrderSingle {
				errCh <- fmt.Errorf("expected NewOrderSingle, got err=%v", err)
				return
			}
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}
		client.SetLivenessTimeout(120 * time.Millisecond)

		// Pause longer than the 120ms liveness limit while heartbeats accumulate in the socket.
		time.Sleep(220 * time.Millisecond)

		for i := 0; i < 6; i++ {
			msg, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage heartbeat %d after pause failed: %v", i+1, err)
			}
			if _, ok := msg.(*HeartbeatMessage); !ok {
				t.Fatalf("expected *HeartbeatMessage, got %T", msg)
			}
		}

		if _, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     2003,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		}); err != nil {
			t.Fatalf("NewOrderSingle after paused reads failed: %v", err)
		}

		if err := <-errCh; err != nil {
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
		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}
			// Keep TCP open without sending anything.
			<-doneCh
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}
		lastRx := time.Now()
		const limit = 120 * time.Millisecond
		const readTick = 40 * time.Millisecond
		client.SetLivenessTimeout(limit)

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

		_, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     2004,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		})
		if !errors.Is(err, ErrHeartbeatTimeout) || !errors.Is(err, ErrConnectionClosed) {
			t.Fatalf("expected ErrHeartbeatTimeout and ErrConnectionClosed on send, got %v", err)
		}
	})

	t.Run("quiet_healthy_server_sending_heartbeats_stays_open", func(t *testing.T) {
		clientConn, serverConn := dialLoopbackPair(t)
		defer func() {
			_ = clientConn.Close()
			_ = serverConn.Close()
		}()

		errCh := make(chan error, 1)
		go func() {
			defer close(errCh)
			sr := bufio.NewReader(serverConn)
			f, err := ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			if _, err := Decode(f); err != nil {
				errCh <- err
				return
			}
			reply, err := Encode(MsgLogon, 1, "XYNTHEX", "ACC7", time.Now().UTC(), []Field{
				{Tag: TagEncryptMethod, Value: "0"},
				{Tag: TagHeartBtInt, Value: "30"},
				{Tag: TagResetSeqNumFlag, Value: "Y"},
			})
			if err != nil {
				errCh <- err
				return
			}
			if _, err := serverConn.Write(reply); err != nil {
				errCh <- err
				return
			}

			// Send 5 heartbeats spaced 50ms apart (total 250ms > 150ms liveness limit).
			for i := uint64(2); i <= 6; i++ {
				time.Sleep(50 * time.Millisecond)
				hb, err := Encode(MsgHeartbeat, i, "XYNTHEX", "ACC7", time.Now().UTC(), nil)
				if err != nil {
					errCh <- err
					return
				}
				if _, err := serverConn.Write(hb); err != nil {
					errCh <- err
					return
				}
			}

			// Expect client's order after the quiet period.
			f, err = ReadFrame(sr)
			if err != nil {
				errCh <- err
				return
			}
			raw, err := Decode(f)
			if err != nil || raw.MsgType() != MsgNewOrderSingle {
				errCh <- fmt.Errorf("expected NewOrderSingle, got err=%v", err)
				return
			}
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		client := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		if _, err := client.Logon(ctx, LogonRequest{AccountID: 7, Token: "tok", HeartBtInt: 30}); err != nil {
			t.Fatalf("Logon: %v", err)
		}
		client.SetLivenessTimeout(150 * time.Millisecond)

		for i := 0; i < 5; i++ {
			msg, err := client.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("ReadMessage heartbeat %d failed: %v", i+1, err)
			}
			if _, ok := msg.(*HeartbeatMessage); !ok {
				t.Fatalf("expected *HeartbeatMessage, got %T", msg)
			}
		}

		if _, err := client.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     2002,
			Symbol:      "XYZ-USDC",
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "100.00",
			TimeInForce: types.TifGTC.FIXString(),
		}); err != nil {
			t.Fatalf("NewOrderSingle after heartbeats failed: %v", err)
		}

		if err := <-errCh; err != nil {
			t.Fatalf("server error: %v", err)
		}
	})
}

func TestFIXHedgeModePositionEffect77(t *testing.T) {
	// 1. Verify NewOrderSingle emits tag 77 for all 4 hedge combinations and omits it when empty.
	cases := []struct {
		name       string
		side       types.Side
		posSide    types.PositionSide
		wantTag77  string
		wantHasTag bool
	}{
		{"OneWayBuy", types.SideBuy, types.PositionSideNone, "", false},
		{"OneWaySell", types.SideSell, types.PositionSideNone, "", false},
		{"HedgeBuyLong", types.SideBuy, types.PositionSideLong, "O", true},
		{"HedgeBuyShort", types.SideBuy, types.PositionSideShort, "C", true},
		{"HedgeSellLong", types.SideSell, types.PositionSideLong, "C", true},
		{"HedgeSellShort", types.SideSell, types.PositionSideShort, "O", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer func() { _ = clientConn.Close() }()
			defer func() { _ = serverConn.Close() }()

			rawCh := make(chan *RawMessage, 1)
			errCh := make(chan error, 1)
			go func() {
				r := bufio.NewReader(serverConn)
				frame, err := ReadFrame(r)
				if err != nil {
					errCh <- err
					return
				}
				raw, err := Decode(frame)
				if err != nil {
					errCh <- err
					return
				}
				rawCh <- raw
				errCh <- nil
			}()

			c := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			secID := uint32(2)
			if _, err := c.NewOrderSingle(ctx, NewOrderSingleRequest{
				ClOrdID:      501,
				SecurityID:   &secID,
				Side:         tc.side,
				PositionSide: tc.posSide,
				OrderQty:     10,
				OrdType:      "2",
				Price:        "100.00",
				TimeInForce:  types.TifGTC.FIXString(),
			}); err != nil {
				t.Fatalf("NewOrderSingle: %v", err)
			}
			if err := <-errCh; err != nil {
				t.Fatalf("server read: %v", err)
			}
			raw := <-rawCh
			got, ok := raw.Get(TagPositionEffect)
			if ok != tc.wantHasTag || got != tc.wantTag77 {
				t.Fatalf("tag 77 = (%q, %v), want (%q, %v)", got, ok, tc.wantTag77, tc.wantHasTag)
			}
		})
	}

	// 2. Verify ExecutionReport (8) decodes tag 77 into PositionEffect and derived PositionSide.
	for _, tc := range cases {
		t.Run("ExecReport_"+tc.name, func(t *testing.T) {
			body := []Field{
				{Tag: TagOrderID, Value: "100"},
				{Tag: TagClOrdID, Value: "501"},
				{Tag: TagExecID, Value: "1.0"},
				{Tag: TagExecType, Value: "0"},
				{Tag: TagOrdStatus, Value: "0"},
				{Tag: TagSymbol, Value: "XYZ-PERP"},
				{Tag: TagSide, Value: tc.side.FIXString()},
			}
			if tc.wantHasTag {
				body = append(body, Field{Tag: TagPositionEffect, Value: tc.wantTag77})
			}
			body = append(body,
				Field{Tag: TagLeavesQty, Value: "10"},
				Field{Tag: TagCumQty, Value: "0"},
				Field{Tag: TagAvgPx, Value: "0"},
			)
			frame, err := Encode(MsgExecutionReport, 1, "XYNTHEX", "ACC7", time.Now().UTC(), body)
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			raw, err := Decode(frame)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			msg, err := ParseMessage(raw)
			if err != nil {
				t.Fatalf("ParseMessage: %v", err)
			}
			er, ok := msg.(*ExecutionReportMessage)
			if !ok {
				t.Fatalf("expected *ExecutionReportMessage, got %T", msg)
			}
			if er.PositionEffect != tc.wantTag77 || er.PositionSide != tc.posSide {
				t.Fatalf("PositionEffect=%q PositionSide=%q, want (%q, %q)", er.PositionEffect, er.PositionSide, tc.wantTag77, tc.posSide)
			}
		})
	}
}

func TestFIXIcebergMaxFloor111(t *testing.T) {
	t.Run("NewOrderSingleAndReplaceMaxFloor", func(t *testing.T) {
		clientConn, serverConn := net.Pipe()
		defer func() { _ = clientConn.Close() }()
		defer func() { _ = serverConn.Close() }()

		rawsCh := make(chan *RawMessage, 4)
		errCh := make(chan error, 1)
		go func() {
			r := bufio.NewReader(serverConn)
			for i := 0; i < 4; i++ {
				frame, err := ReadFrame(r)
				if err != nil {
					errCh <- err
					return
				}
				raw, err := Decode(frame)
				if err != nil {
					errCh <- err
					return
				}
				rawsCh <- raw
			}
			errCh <- nil
		}()

		c := NewClientFromConn(clientConn, DialOptions{AccountID: 7})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		secID := uint32(42)
		// 1. Plain NewOrderSingle omits tag 111.
		if _, err := c.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     1,
			SecurityID:  &secID,
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "30.01",
			TimeInForce: types.TifGTC.FIXString(),
		}); err != nil {
			t.Fatalf("NewOrderSingle plain: %v", err)
		}
		// 2. Iceberg NewOrderSingle emits 111=2.
		if _, err := c.NewOrderSingle(ctx, NewOrderSingleRequest{
			ClOrdID:     2,
			SecurityID:  &secID,
			Side:        types.SideBuy,
			OrderQty:    10,
			OrdType:     "2",
			Price:       "30.01",
			TimeInForce: types.TifGTC.FIXString(),
			MaxFloor:    2,
		}); err != nil {
			t.Fatalf("NewOrderSingle iceberg: %v", err)
		}
		// 3. ReplaceOrder without MaxFloor omits 111.
		if _, err := c.ReplaceOrder(ctx, OrderCancelReplaceRequest{
			ClOrdID:     3,
			OrigClOrdID: 2,
			SecurityID:  &secID,
			Side:        types.SideBuy,
			OrderQty:    8,
			Price:       "30.00",
		}); err != nil {
			t.Fatalf("ReplaceOrder plain: %v", err)
		}
		// 4. ReplaceOrder with MaxFloor restates 111=2.
		if _, err := c.ReplaceOrder(ctx, OrderCancelReplaceRequest{
			ClOrdID:     4,
			OrigClOrdID: 3,
			SecurityID:  &secID,
			Side:        types.SideBuy,
			OrderQty:    8,
			Price:       "30.00",
			MaxFloor:    2,
		}); err != nil {
			t.Fatalf("ReplaceOrder iceberg: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("server read: %v", err)
		}

		r1 := <-rawsCh
		if v, ok := r1.Get(TagMaxFloor); ok {
			t.Fatalf("plain NewOrderSingle should omit tag 111, got %q", v)
		}
		r2 := <-rawsCh
		if v, ok := r2.Get(TagMaxFloor); !ok || v != "2" {
			t.Fatalf("iceberg NewOrderSingle tag 111 = (%q, %v), want (\"2\", true)", v, ok)
		}
		r3 := <-rawsCh
		if v, ok := r3.Get(TagMaxFloor); ok {
			t.Fatalf("plain ReplaceOrder should omit tag 111, got %q", v)
		}
		r4 := <-rawsCh
		if v, ok := r4.Get(TagMaxFloor); !ok || v != "2" {
			t.Fatalf("iceberg ReplaceOrder tag 111 = (%q, %v), want (\"2\", true)", v, ok)
		}
	})

	t.Run("ExecutionReportDecodesMaxFloor", func(t *testing.T) {
		body := []Field{
			{Tag: TagOrderID, Value: "5001"},
			{Tag: TagClOrdID, Value: "13"},
			{Tag: TagExecID, Value: "1.0"},
			{Tag: TagExecType, Value: "0"},
			{Tag: TagOrdStatus, Value: "0"},
			{Tag: TagSymbol, Value: "XYZ-PERP"},
			{Tag: TagSide, Value: "1"},
			{Tag: TagOrderQty, Value: "10"},
			{Tag: TagMaxFloor, Value: "2"},
			{Tag: TagLeavesQty, Value: "10"},
			{Tag: TagCumQty, Value: "0"},
			{Tag: TagAvgPx, Value: "0"},
		}
		frame, err := Encode(MsgExecutionReport, 1, "XYNTHEX", "ACC7", time.Now().UTC(), body)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		er, ok := msg.(*ExecutionReportMessage)
		if !ok || er.MaxFloor != "2" {
			t.Fatalf("expected MaxFloor=2, got %#v", msg)
		}
	})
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

func TestFIXDialTimeoutBoundsTLSAndLogon(t *testing.T) {
	const timeout = 150 * time.Millisecond

	t.Run("silent_tcp_listener_bounds_dial", func(t *testing.T) {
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
		_, err = Dial(context.Background(), DialOptions{
			Endpoint:  ln.Addr().String(),
			AccountID: 7,
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		elapsed := time.Since(start)
		if err == nil {
			t.Fatalf("expected timeout error from Dial, got nil")
		}
		if !isTimeoutError(err) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected timeout error from Dial, got %v", err)
		}
		if elapsed > time.Second {
			t.Fatalf("Dial took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
	})

	t.Run("silent_tls_listener_bounds_logon", func(t *testing.T) {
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
			// Stay silent after TLS handshake; never reply to FIX Logon.
			<-done
		}()

		client, err := Dial(context.Background(), DialOptions{
			Endpoint:  rawLn.Addr().String(),
			AccountID: 7,
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   timeout,
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() { _ = client.Close() }()

		start := time.Now()
		_, err = client.Logon(context.Background(), LogonRequest{
			AccountID:  7,
			Token:      "tok",
			HeartBtInt: 30,
		})
		elapsed := time.Since(start)
		if err == nil {
			t.Fatalf("expected timeout error from Logon, got nil")
		}
		if !isTimeoutError(err) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected timeout error from Logon, got %v", err)
		}
		if elapsed > time.Second {
			t.Fatalf("Logon took %v, expected <= 1s (timeout=%v)", elapsed, timeout)
		}
		if !client.closed.Load() {
			t.Fatalf("expected client to be closed after Logon timeout")
		}
	})

	t.Run("shorter_ctx_deadline_takes_precedence", func(t *testing.T) {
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
			<-done
		}()

		client, err := Dial(context.Background(), DialOptions{
			Endpoint:  rawLn.Addr().String(),
			AccountID: 7,
			TLSConfig: &tls.Config{InsecureSkipVerify: true},
			Timeout:   5 * time.Second,
		})
		if err != nil {
			t.Fatalf("Dial failed: %v", err)
		}
		defer func() { _ = client.Close() }()

		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err = client.Logon(ctx, LogonRequest{
			AccountID:  7,
			Token:      "tok",
			HeartBtInt: 30,
		})
		elapsed := time.Since(start)
		if err == nil {
			t.Fatalf("expected timeout error from Logon, got nil")
		}
		if !isTimeoutError(err) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected timeout error from Logon, got %v", err)
		}
		if elapsed > time.Second {
			t.Fatalf("Logon took %v, expected <= 1s (ctx timeout=80ms)", elapsed)
		}
	})
}

func TestFIXLiquidationReportParsing(t *testing.T) {
	ts := time.Date(2027, 1, 2, 7, 0, 0, 0, time.UTC)

	t.Run("started_without_outcome", func(t *testing.T) {
		frame, err := Encode(MsgLiquidationReport, 10, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagAccount, Value: "7"},
			{Tag: TagAccountSeq, Value: "41"},
			{Tag: TagOwnerSession, Value: "0"},
			{Tag: TagLiquidationStatus, Value: "0"},
			{Tag: TagTransactTime, Value: "20270102-07:00:00.000"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		lr, ok := msg.(*LiquidationReportMessage)
		if !ok {
			t.Fatalf("expected *LiquidationReportMessage, got %T", msg)
		}
		if lr.AccountSeq != 41 {
			t.Fatalf("AccountSeq = %d, want 41", lr.AccountSeq)
		}
		if lr.LiquidationStatus != LiquidationStatusStarted {
			t.Fatalf("LiquidationStatus = %d, want %d", lr.LiquidationStatus, LiquidationStatusStarted)
		}
		if lr.LiquidationOutcome != "" {
			t.Fatalf("LiquidationOutcome = %q, want empty", lr.LiquidationOutcome)
		}
		if lr.TransactTime != "20270102-07:00:00.000" {
			t.Fatalf("TransactTime = %q, want 20270102-07:00:00.000", lr.TransactTime)
		}
		if lr.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})

	t.Run("going_on_with_open_outcome", func(t *testing.T) {
		frame, err := Encode(MsgLiquidationReport, 11, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagAccountSeq, Value: "42"},
			{Tag: TagLiquidationStatus, Value: "0"},
			{Tag: TagLiquidationOutcome, Value: "Open"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		lr, ok := msg.(*LiquidationReportMessage)
		if !ok {
			t.Fatalf("expected *LiquidationReportMessage, got %T", msg)
		}
		if lr.AccountSeq != 42 || lr.LiquidationStatus != LiquidationStatusStarted || lr.LiquidationOutcome != "Open" {
			t.Fatalf("unexpected LiquidationReportMessage: %+v", lr)
		}
		if lr.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})

	t.Run("ended_with_uncovered_outcome", func(t *testing.T) {
		frame, err := Encode(MsgLiquidationReport, 12, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagAccountSeq, Value: "43"},
			{Tag: TagLiquidationStatus, Value: "1"},
			{Tag: TagLiquidationOutcome, Value: "Uncovered"},
			{Tag: TagTransactTime, Value: "20270102-07:00:01.000"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		lr, ok := msg.(*LiquidationReportMessage)
		if !ok {
			t.Fatalf("expected *LiquidationReportMessage, got %T", msg)
		}
		if lr.AccountSeq != 43 || lr.LiquidationStatus != LiquidationStatusEnded || lr.LiquidationOutcome != "Uncovered" {
			t.Fatalf("unexpected LiquidationReportMessage: %+v", lr)
		}
		if lr.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})
}

func TestFIXAccountReportStatusParsing(t *testing.T) {
	ts := time.Date(2027, 1, 2, 7, 0, 0, 0, time.UTC)

	t.Run("end_marker", func(t *testing.T) {
		frame, err := Encode(MsgAccountReportStatus, 20, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagAccountReportReqID, Value: "REQ-9"},
			{Tag: TagAccountReportStatusType, Value: "1"},
			{Tag: TagAccountSeq, Value: "9"},
			{Tag: TagLatestAccountSeq, Value: "9"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		st, ok := msg.(*AccountReportStatusMessage)
		if !ok {
			t.Fatalf("expected *AccountReportStatusMessage, got %T", msg)
		}
		if st.AccountReportReqID != "REQ-9" {
			t.Fatalf("AccountReportReqID = %q, want REQ-9", st.AccountReportReqID)
		}
		if st.AccountReportStatusType != AccountReportStatusEnd {
			t.Fatalf("AccountReportStatusType = %d, want %d", st.AccountReportStatusType, AccountReportStatusEnd)
		}
		if st.AccountSeq != 9 {
			t.Fatalf("AccountSeq = %d, want 9", st.AccountSeq)
		}
		if st.LatestAccountSeq != 9 {
			t.Fatalf("LatestAccountSeq = %d, want 9", st.LatestAccountSeq)
		}
		if st.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})

	t.Run("gap_marker", func(t *testing.T) {
		frame, err := Encode(MsgAccountReportStatus, 21, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagAccountReportReqID, Value: "REQ-GAP"},
			{Tag: TagAccountReportStatusType, Value: "0"},
			{Tag: TagAccountSeq, Value: "5"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		st, ok := msg.(*AccountReportStatusMessage)
		if !ok {
			t.Fatalf("expected *AccountReportStatusMessage, got %T", msg)
		}
		if st.AccountReportReqID != "REQ-GAP" {
			t.Fatalf("AccountReportReqID = %q, want REQ-GAP", st.AccountReportReqID)
		}
		if st.AccountReportStatusType != AccountReportStatusGap {
			t.Fatalf("AccountReportStatusType = %d, want %d", st.AccountReportStatusType, AccountReportStatusGap)
		}
		if st.AccountSeq != 5 {
			t.Fatalf("AccountSeq = %d, want 5", st.AccountSeq)
		}
		if st.LatestAccountSeq != 0 {
			t.Fatalf("LatestAccountSeq = %d, want 0", st.LatestAccountSeq)
		}
		if st.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})
}

func TestFIXExecutionReportADLParsing(t *testing.T) {
	ts := time.Date(2027, 1, 2, 7, 0, 0, 0, time.UTC)

	t.Run("adl_at_mark_negative_position", func(t *testing.T) {
		frame, err := Encode(MsgExecutionReport, 30, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagOrderID, Value: "NONE"},
			{Tag: TagExecID, Value: "99.0"},
			{Tag: TagExecType, Value: "F"},
			{Tag: TagOrdStatus, Value: "2"},
			{Tag: TagSymbol, Value: "XYZ-PERP"},
			{Tag: TagSide, Value: "2"},
			{Tag: TagLastQty, Value: "10"},
			{Tag: TagLeavesQty, Value: "0"},
			{Tag: TagCumQty, Value: "0"},
			{Tag: TagAvgPx, Value: "0"},
			{Tag: TagAdlLots, Value: "10"},
			{Tag: TagAdlPosition, Value: "-5"},
			{Tag: TagAdlCash, Value: "-1234567"},
			{Tag: TagAdlAtMark, Value: "Y"},
			{Tag: TagOwnerSession, Value: "0"},
			{Tag: TagText, Value: "AutoDeleverage"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		er, ok := msg.(*ExecutionReportMessage)
		if !ok {
			t.Fatalf("expected *ExecutionReportMessage, got %T", msg)
		}
		if er.AdlLots == nil || *er.AdlLots != 10 {
			t.Fatalf("AdlLots = %v, want 10", er.AdlLots)
		}
		if er.AdlPosition == nil || *er.AdlPosition != -5 {
			t.Fatalf("AdlPosition = %v, want -5", er.AdlPosition)
		}
		if er.AdlCash != "-1234567" {
			t.Fatalf("AdlCash = %q, want -1234567", er.AdlCash)
		}
		if er.AdlAtMark == nil || !*er.AdlAtMark {
			t.Fatalf("AdlAtMark = %v, want true", er.AdlAtMark)
		}
		if er.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})

	t.Run("adl_not_at_mark_closed_to_zero", func(t *testing.T) {
		frame, err := Encode(MsgExecutionReport, 31, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagOrderID, Value: "NONE"},
			{Tag: TagExecID, Value: "100.0"},
			{Tag: TagExecType, Value: "F"},
			{Tag: TagOrdStatus, Value: "2"},
			{Tag: TagSymbol, Value: "XYZ-PERP"},
			{Tag: TagSide, Value: "1"},
			{Tag: TagLastQty, Value: "5"},
			{Tag: TagAdlLots, Value: "5"},
			{Tag: TagAdlPosition, Value: "0"},
			{Tag: TagAdlCash, Value: "500000"},
			{Tag: TagAdlAtMark, Value: "N"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		er, ok := msg.(*ExecutionReportMessage)
		if !ok {
			t.Fatalf("expected *ExecutionReportMessage, got %T", msg)
		}
		if er.AdlLots == nil || *er.AdlLots != 5 {
			t.Fatalf("AdlLots = %v, want 5", er.AdlLots)
		}
		if er.AdlPosition == nil || *er.AdlPosition != 0 {
			t.Fatalf("AdlPosition = %v, want 0", er.AdlPosition)
		}
		if er.AdlCash != "500000" {
			t.Fatalf("AdlCash = %q, want 500000", er.AdlCash)
		}
		if er.AdlAtMark == nil || *er.AdlAtMark {
			t.Fatalf("AdlAtMark = %v, want false", er.AdlAtMark)
		}
	})

	t.Run("ordinary_execution_report_has_no_adl_fields", func(t *testing.T) {
		frame, err := Encode(MsgExecutionReport, 32, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagOrderID, Value: "500"},
			{Tag: TagClOrdID, Value: "1001"},
			{Tag: TagExecID, Value: "1"},
			{Tag: TagExecType, Value: "F"},
			{Tag: TagOrdStatus, Value: "2"},
			{Tag: TagSymbol, Value: "XYZ-PERP"},
			{Tag: TagSide, Value: "1"},
			{Tag: TagLastQty, Value: "10"},
			{Tag: TagLastPx, Value: "100.00"},
			{Tag: TagLeavesQty, Value: "0"},
			{Tag: TagCumQty, Value: "10"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		msg, err := ParseMessage(raw)
		if err != nil {
			t.Fatalf("ParseMessage: %v", err)
		}
		er, ok := msg.(*ExecutionReportMessage)
		if !ok {
			t.Fatalf("expected *ExecutionReportMessage, got %T", msg)
		}
		if er.AdlLots != nil || er.AdlPosition != nil || er.AdlCash != "" || er.AdlAtMark != nil {
			t.Fatalf("expected no ADL fields on ordinary ExecutionReport, got lots=%v pos=%v cash=%q atMark=%v",
				er.AdlLots, er.AdlPosition, er.AdlCash, er.AdlAtMark)
		}
		if er.Raw() != raw {
			t.Fatalf("Raw() did not return original RawMessage")
		}
	})

	t.Run("invalid_adl_at_mark_returns_error", func(t *testing.T) {
		frame, err := Encode(MsgExecutionReport, 33, "XYNTHEX", "ACC7", ts, []Field{
			{Tag: TagOrderID, Value: "NONE"},
			{Tag: TagExecType, Value: "F"},
			{Tag: TagOrdStatus, Value: "2"},
			{Tag: TagAdlAtMark, Value: "X"},
		})
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		raw, err := Decode(frame)
		if err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if _, err := ParseMessage(raw); err == nil {
			t.Fatalf("expected error for invalid AdlAtMark value")
		}
	})
}
