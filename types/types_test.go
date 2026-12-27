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
	if XynthexServerVersion != "1.2.62" {
		t.Fatalf("XynthexServerVersion = %q, want 1.2.62", XynthexServerVersion)
	}
	if WSCloseReasonTakenOver != "takenOver" {
		t.Fatalf("WSCloseReasonTakenOver = %q, want takenOver", WSCloseReasonTakenOver)
	}
	for code := ReasonCode(0); code <= ReasonUnknownPosition; code++ {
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
