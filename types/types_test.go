// SPDX-License-Identifier: MIT

package types

import (
	"encoding/json"
	"math"
	"testing"
)

func TestU64AndI64JSON(t *testing.T) {
	u := U64(18446744073709551615)
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("marshal u64: %v", err)
	}
	if string(b) != `"18446744073709551615"` {
		t.Fatalf("unexpected u64 json: %s", b)
	}
	var u2 U64
	if err := json.Unmarshal(b, &u2); err != nil {
		t.Fatalf("unmarshal u64: %v", err)
	}
	if u2 != u {
		t.Fatalf("u64 mismatch: got %d want %d", u2, u)
	}

	i := I64(-9223372036854775808)
	ib, err := json.Marshal(i)
	if err != nil {
		t.Fatalf("marshal i64: %v", err)
	}
	if string(ib) != `"-9223372036854775808"` {
		t.Fatalf("unexpected i64 json: %s", ib)
	}
	var i2 I64
	if err := json.Unmarshal(ib, &i2); err != nil {
		t.Fatalf("unmarshal i64: %v", err)
	}
	if i2 != i {
		t.Fatalf("i64 mismatch: got %d want %d", i2, i)
	}
}

func TestUint128RoundTrip(t *testing.T) {
	cases := []string{
		"0",
		"1",
		"18446744073709551615",
		"18446744073709551616",
		"340282366920938463463374607431768211455",
	}
	for _, tc := range cases {
		u, err := ParseUint128(tc)
		if err != nil {
			t.Fatalf("ParseUint128(%q): %v", tc, err)
		}
		if u.String() != tc {
			t.Fatalf("Uint128.String() = %q, want %q", u.String(), tc)
		}
		raw, err := json.Marshal(u)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", tc, err)
		}
		var dec Uint128
		if err := json.Unmarshal(raw, &dec); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", raw, err)
		}
		if dec != u {
			t.Fatalf("roundtrip mismatch: got %+v want %+v", dec, u)
		}
	}
	if _, err := ParseUint128("-1"); err == nil {
		t.Fatal("expected error for negative uint128")
	}
	if _, err := ParseUint128("340282366920938463463374607431768211456"); err == nil {
		t.Fatal("expected overflow error for uint128")
	}
}

func TestInt128RoundTrip(t *testing.T) {
	cases := []string{
		"0",
		"1",
		"-1",
		"9223372036854775807",
		"-9223372036854775808",
		"170141183460469231731687303715884105727",
		"-170141183460469231731687303715884105728",
	}
	for _, tc := range cases {
		v, err := ParseInt128(tc)
		if err != nil {
			t.Fatalf("ParseInt128(%q): %v", tc, err)
		}
		if v.String() != tc {
			t.Fatalf("Int128.String() = %q, want %q", v.String(), tc)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", tc, err)
		}
		var dec Int128
		if err := json.Unmarshal(raw, &dec); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", raw, err)
		}
		if dec != v {
			t.Fatalf("roundtrip mismatch: got %+v want %+v", dec, v)
		}
	}
	negOne := Int128FromInt64(-1)
	if negOne.Lo != math.MaxUint64 || negOne.Hi != -1 {
		t.Fatalf("unexpected two's complement for -1: %+v", negOne)
	}
}

func TestDec128RoundTrip(t *testing.T) {
	cases := []struct {
		in    string
		scale uint8
	}{
		{"0", 0},
		{"0.01", 2},
		{"0.001", 3},
		{"-123.4500", 4},
		{"100000.000001", 6},
	}
	for _, tc := range cases {
		d, err := ParseDec128(tc.in)
		if err != nil {
			t.Fatalf("ParseDec128(%q): %v", tc.in, err)
		}
		if d.Scale != tc.scale {
			t.Fatalf("Dec128(%q).Scale = %d, want %d", tc.in, d.Scale, tc.scale)
		}
		if d.String() != tc.in {
			t.Fatalf("Dec128(%q).String() = %q", tc.in, d.String())
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", tc.in, err)
		}
		var dec Dec128
		if err := json.Unmarshal(raw, &dec); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", raw, err)
		}
		if dec != d {
			t.Fatalf("Dec128 roundtrip mismatch: got %+v want %+v", dec, d)
		}
	}
}

func TestReasonCodes(t *testing.T) {
	if XynthexServerVersion != "1.2.83" {
		t.Fatalf("XynthexServerVersion = %q, want 1.2.83", XynthexServerVersion)
	}
	if WSCloseReasonTakenOver != "takenOver" {
		t.Fatalf("WSCloseReasonTakenOver = %q, want takenOver", WSCloseReasonTakenOver)
	}
	for code := ReasonCode(0); code <= ReasonInvalidDisplayQty; code++ {
		name := code.String()
		parsed, ok := ParseReasonCode(name)
		if !ok || parsed != code {
			t.Fatalf("reason code %d (%q) failed roundtrip: ok=%v parsed=%d", code, name, ok, parsed)
		}
	}
	if ReasonPostOnlyWouldCross.String() != "PostOnlyWouldCross" {
		t.Fatalf("unexpected ReasonPostOnlyWouldCross name: %q", ReasonPostOnlyWouldCross.String())
	}
	if ReasonReduceOnlyWouldIncrease.String() != "ReduceOnlyWouldIncrease" {
		t.Fatalf("unexpected ReasonReduceOnlyWouldIncrease name: %q", ReasonReduceOnlyWouldIncrease.String())
	}
	if ReasonUnknownPosition != 34 || ReasonUnknownPosition.String() != "UnknownPosition" {
		t.Fatalf("unexpected ReasonUnknownPosition: %d / %q", ReasonUnknownPosition, ReasonUnknownPosition.String())
	}
	if ReasonPositionSide != 35 || ReasonPositionSide.String() != "PositionSide" {
		t.Fatalf("unexpected ReasonPositionSide: %d / %q", ReasonPositionSide, ReasonPositionSide.String())
	}
	if ReasonInvalidDisplayQty != 36 || ReasonInvalidDisplayQty.String() != "InvalidDisplayQty" {
		t.Fatalf("unexpected ReasonInvalidDisplayQty: %d / %q", ReasonInvalidDisplayQty, ReasonInvalidDisplayQty.String())
	}
	if Uint128FromUint64(10).Cmp(Uint128FromUint64(20)) != -1 ||
		Uint128FromUint64(20).Cmp(Uint128FromUint64(10)) != 1 ||
		Uint128FromUint64(10).Cmp(Uint128FromUint64(10)) != 0 ||
		(Uint128{Hi: 1, Lo: 0}).Cmp(Uint128{Hi: 0, Lo: ^uint64(0)}) != 1 {
		t.Fatalf("Uint128.Cmp failed")
	}
	parsed, ok := ParseReasonCode("InvalidPrice:zero tick")
	if !ok || parsed != ReasonInvalidPrice {
		t.Fatalf("ParseReasonCode with detail failed: ok=%v parsed=%v", ok, parsed)
	}
	apiErr := &APIError{
		StatusCode: 404,
		Reason:     "UnknownPosition",
		Param:      "positionId",
		Detail:     "position not found",
	}
	rc, ok := apiErr.ReasonCode()
	if !ok || rc != ReasonUnknownPosition {
		t.Fatalf("APIError.ReasonCode failed: ok=%v rc=%v", ok, rc)
	}
	if got := apiErr.Error(); got != "xynthex api error (status 404): UnknownPosition (param=positionId): position not found" {
		t.Fatalf("unexpected APIError.Error(): %q", got)
	}
	subCode := 13
	refusedErr := &APIError{
		StatusCode: 422,
		Reason:     "BookRefused",
		Text:       "InsufficientLiquidity",
		SubCode:    &subCode,
	}
	if got := refusedErr.Error(); got != "xynthex api error (status 422): BookRefused (InsufficientLiquidity)" {
		t.Fatalf("unexpected refused APIError.Error(): %q", got)
	}
	retryAfter := 7
	rateLimitErr := &APIError{
		StatusCode: 429,
		Reason:     "RateLimited",
		RetryAfter: &retryAfter,
	}
	if got := rateLimitErr.Error(); got != "xynthex api error (status 429, retry after 7s): RateLimited" {
		t.Fatalf("unexpected rate-limited APIError.Error(): %q", got)
	}
}

func TestV114Enums(t *testing.T) {
	if CancelReasonReduceOnly != 10 {
		t.Fatalf("CancelReasonReduceOnly = %d, want 10", CancelReasonReduceOnly)
	}
	if CancelReasonReduceOnly.WSString() != "reduceOnly" {
		t.Fatalf("CancelReasonReduceOnly.WSString() = %q, want reduceOnly", CancelReasonReduceOnly.WSString())
	}
	if CancelReasonReduceOnly.FIXString() != "ReduceOnly" {
		t.Fatalf("CancelReasonReduceOnly.FIXString() = %q, want ReduceOnly", CancelReasonReduceOnly.FIXString())
	}
	if ExecInstPostOnly != 0x01 || ExecInstReduceOnly != 0x02 {
		t.Fatalf("unexpected ExecInst constants: postOnly=0x%02x reduceOnly=0x%02x", ExecInstPostOnly, ExecInstReduceOnly)
	}
	if MassCancelScopeAll != 0 || MassCancelScopeAll.FIXString() != "7" {
		t.Fatalf("unexpected MassCancelScopeAll: %d / %q", MassCancelScopeAll, MassCancelScopeAll.FIXString())
	}
	if MassCancelScopeInstrument != 1 || MassCancelScopeInstrument.FIXString() != "1" {
		t.Fatalf("unexpected MassCancelScopeInstrument: %d / %q", MassCancelScopeInstrument, MassCancelScopeInstrument.FIXString())
	}
	if MassCancelSideBuy.WSString() != "buy" || MassCancelSideSell.WSString() != "sell" || MassCancelSideBoth.WSString() != "" {
		t.Fatalf("unexpected MassCancelSide WSString values")
	}
	if MassCancelSideBuy.FIXString() != "1" || MassCancelSideSell.FIXString() != "2" || MassCancelSideBoth.FIXString() != "" {
		t.Fatalf("unexpected MassCancelSide FIXString values")
	}
	if MassCancelOutcomeApplied != 0 || MassCancelOutcomeRejected != 1 {
		t.Fatalf("unexpected MassCancelOutcome values")
	}
}

func TestV1212CancelReasons(t *testing.T) {
	if CancelReasonExpired != 11 {
		t.Fatalf("CancelReasonExpired = %d, want 11", CancelReasonExpired)
	}
	if CancelReasonExpired.WSString() != "expired" {
		t.Fatalf("CancelReasonExpired.WSString() = %q, want expired", CancelReasonExpired.WSString())
	}
	if CancelReasonExpired.FIXString() != "Expired" {
		t.Fatalf("CancelReasonExpired.FIXString() = %q, want Expired", CancelReasonExpired.FIXString())
	}
	if CancelReasonPriceBand != 12 {
		t.Fatalf("CancelReasonPriceBand = %d, want 12", CancelReasonPriceBand)
	}
	if CancelReasonPriceBand.WSString() != "priceBand" {
		t.Fatalf("CancelReasonPriceBand.WSString() = %q, want priceBand", CancelReasonPriceBand.WSString())
	}
	if CancelReasonPriceBand.FIXString() != "PriceBand" {
		t.Fatalf("CancelReasonPriceBand.FIXString() = %q, want PriceBand", CancelReasonPriceBand.FIXString())
	}
}

func TestHedgeModeTypes(t *testing.T) {
	if PositionModeOneWay != "oneWay" || PositionModeHedge != "hedge" {
		t.Fatalf("unexpected PositionMode constants: %q %q", PositionModeOneWay, PositionModeHedge)
	}
	if ExecInstLongLeg != 4 || ExecInstShortLeg != 8 {
		t.Fatalf("unexpected SBE leg ExecInst bits: long=%d short=%d", ExecInstLongLeg, ExecInstShortLeg)
	}
	if TriggerRejectPositionSide != 8 {
		t.Fatalf("TriggerRejectPositionSide = %d, want 8", TriggerRejectPositionSide)
	}

	// SBE uint8 round-trip.
	sbeCases := []struct {
		ps   PositionSide
		wire uint8
	}{
		{PositionSideNone, 0},
		{PositionSideLong, 1},
		{PositionSideShort, 2},
	}
	for _, tc := range sbeCases {
		if got := tc.ps.SBEUint8(); got != tc.wire {
			t.Fatalf("%q.SBEUint8() = %d, want %d", tc.ps, got, tc.wire)
		}
		gotPS, ok := PositionSideFromSBE(tc.wire)
		if !ok || gotPS != tc.ps {
			t.Fatalf("PositionSideFromSBE(%d) = (%q, %v), want (%q, true)", tc.wire, gotPS, ok, tc.ps)
		}
	}
	if _, ok := PositionSideFromSBE(3); ok {
		t.Fatalf("expected PositionSideFromSBE(3) to fail")
	}

	// SBE ExecInst leg bits.
	if PositionSideLong.SBEExecInstBit() != ExecInstLongLeg || PositionSideShort.SBEExecInstBit() != ExecInstShortLeg || PositionSideNone.SBEExecInstBit() != 0 {
		t.Fatalf("unexpected SBEExecInstBit values")
	}
	if ps, ok := PositionSideFromSBEExecInst(ExecInstPostOnly | ExecInstLongLeg); !ok || ps != PositionSideLong {
		t.Fatalf("PositionSideFromSBEExecInst(postOnly|long) = (%q, %v)", ps, ok)
	}
	if ps, ok := PositionSideFromSBEExecInst(ExecInstReduceOnly | ExecInstShortLeg); !ok || ps != PositionSideShort {
		t.Fatalf("PositionSideFromSBEExecInst(reduceOnly|short) = (%q, %v)", ps, ok)
	}
	if ps, ok := PositionSideFromSBEExecInst(ExecInstPostOnly); !ok || ps != PositionSideNone {
		t.Fatalf("PositionSideFromSBEExecInst(postOnly) = (%q, %v)", ps, ok)
	}
	if _, ok := PositionSideFromSBEExecInst(ExecInstLongLeg | ExecInstShortLeg); ok {
		t.Fatalf("expected PositionSideFromSBEExecInst(long|short) to fail")
	}

	// FIX PositionEffect (77) mapping.
	fixCases := []struct {
		side   Side
		ps     PositionSide
		effect string
	}{
		{SideBuy, PositionSideLong, "O"},
		{SideBuy, PositionSideShort, "C"},
		{SideSell, PositionSideLong, "C"},
		{SideSell, PositionSideShort, "O"},
		{SideBuy, PositionSideNone, ""},
		{SideSell, PositionSideNone, ""},
	}
	for _, tc := range fixCases {
		if got := tc.ps.FIXPositionEffect(tc.side); got != tc.effect {
			t.Fatalf("%q.FIXPositionEffect(%v) = %q, want %q", tc.ps, tc.side, got, tc.effect)
		}
		gotPS, ok := PositionSideFromFIXEffect(tc.side, tc.effect)
		if !ok || gotPS != tc.ps {
			t.Fatalf("PositionSideFromFIXEffect(%v, %q) = (%q, %v), want (%q, true)", tc.side, tc.effect, gotPS, ok, tc.ps)
		}
	}
	if _, ok := PositionSideFromFIXEffect(SideBuy, "R"); ok {
		t.Fatalf("expected PositionSideFromFIXEffect(buy, R) to fail")
	}

	// PositionModeRejectReason + APIError helper.
	for _, want := range []PositionModeRejectReason{
		PositionModeRejectOpenPosition,
		PositionModeRejectLiveOrder,
		PositionModeRejectOpenTrigger,
		PositionModeRejectUnknownAccount,
	} {
		apiErr := &APIError{StatusCode: 409, Reason: string(want)}
		got, ok := apiErr.PositionModeRejectReason()
		if !ok || got != want {
			t.Fatalf("APIError(%q).PositionModeRejectReason() = (%q, %v), want (%q, true)", want, got, ok, want)
		}
	}
	if got, ok := (&APIError{StatusCode: 409, Reason: "OpenPosition:detail"}).PositionModeRejectReason(); !ok || got != PositionModeRejectOpenPosition {
		t.Fatalf("expected detail-suffixed reason to parse, got (%q, %v)", got, ok)
	}
	if _, ok := (&APIError{StatusCode: 400, Reason: "Unsupported"}).PositionModeRejectReason(); ok {
		t.Fatalf("expected non-position-mode reason to return false")
	}
	var nilErr *APIError
	if _, ok := nilErr.PositionModeRejectReason(); ok {
		t.Fatalf("expected nil APIError.PositionModeRejectReason() to return false")
	}
}
